// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux && (amd64 || arm64 || 386 || arm || riscv64 || loong64 || s390x)

package btrfs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"slices"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// Request numbers, from include/uapi/linux/btrfs.h with the generic
// _IOC encoding (direction << 30 | size << 16 | 0x94 << 8 | number) of
// the architectures this file builds for.
const (
	iocTreeSearchV2     = 3<<30 | 112<<16 | 0x94<<8 | 17  // _IOWR, btrfs_ioctl_search_args_v2
	iocDevInfo          = 3<<30 | 4096<<16 | 0x94<<8 | 30 // _IOWR, btrfs_ioctl_dev_info_args
	iocInoLookup        = 3<<30 | 4096<<16 | 0x94<<8 | 18 // _IOWR, btrfs_ioctl_ino_lookup_args
	iocGetSubvolInfo    = 2<<30 | 504<<16 | 0x94<<8 | 60  // _IOR, btrfs_ioctl_get_subvol_info_args
	iocGetSubvolRootref = 3<<30 | 4096<<16 | 0x94<<8 | 61 // _IOWR, btrfs_ioctl_get_subvol_rootref_args
	iocInoLookupUser    = 3<<30 | 4096<<16 | 0x94<<8 | 62 // _IOWR, btrfs_ioctl_ino_lookup_user_args
)

const (
	rootTreeObjectID  = 1                     // BTRFS_ROOT_TREE_OBJECTID
	firstFreeObjectID = 256                   // BTRFS_FIRST_FREE_OBJECTID
	lastFreeObjectID  = ^uint64(0) - 255      // BTRFS_LAST_FREE_OBJECTID (-256)
	rootItemKey       = 132                   // BTRFS_ROOT_ITEM_KEY
	rootBackrefKey    = 144                   // BTRFS_ROOT_BACKREF_KEY
	searchKeySize     = 104                   // struct btrfs_ioctl_search_key
	searchHeaderSize  = 32                    // struct btrfs_ioctl_search_header
	searchBufferSize  = 256 << 10             // results per tree search
	inoLookupPathMax  = 4080                  // BTRFS_INO_LOOKUP_PATH_MAX
	volNameMax        = 255                   // BTRFS_VOL_NAME_MAX
	inoLookupUserPath = 4080 - volNameMax - 1 // BTRFS_INO_LOOKUP_USER_PATH_MAX
	maxRootrefBuffer  = 255                   // BTRFS_MAX_ROOTREF_BUFFER_NUM
)

var ne = binary.NativeEndian // ioctl structs are in the host's order

func ioctl(fd int, req uintptr, buf []byte) error {
	_, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, uintptr(unsafe.Pointer(&buf[0]))) //nolint:gosec // buf is sized to the request's struct
	if e != 0 {
		return e
	}
	return nil
}

// ListSubvolumes lists the subvolumes and snapshots of the filesystem
// mounted at mount (a path from the mount table), the top level left
// out. subvol is the subvolume mounted there ("/" for the top level).
// As root every subvolume is read from the tree of tree roots; for
// another user, those reachable from mount (ErrPartial if some were not).
func ListSubvolumes(mount, subvol string) ([]Subvolume, error) {
	f, err := os.Open(mount) //nolint:gosec // a mount point from /proc/self/mountinfo
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", mount, err)
	}
	defer f.Close() //nolint:errcheck // read only
	fd := int(f.Fd())
	subs, err := listPrivileged(fd)
	if errors.Is(err, unix.EPERM) {
		return listUnprivileged(fd, subvol)
	}
	return subs, err
}

// rootRef is where a subvolume is: in which subvolume, under which
// directory there, by which name (struct btrfs_root_ref and its key).
type rootRef struct {
	parent, dirid uint64
	name          []byte
}

// listPrivileged reads every root item and root back-reference of the
// tree of tree roots (root only), then builds each path from its parent's.
func listPrivileged(fd int) ([]Subvolume, error) {
	items, refs, err := readRootTree(fd)
	if err != nil {
		return nil, err
	}
	paths := pathBuilder{fd: fd, refs: refs, paths: map[uint64][]byte{fsTreeObjectID: nil}}
	var out []Subvolume
	for id, item := range items {
		p, ok, err := paths.of(id, 0)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		s := Subvolume{ID: id, ParentID: refs[id].parent, Path: termtext.New(string(p)), Name: termtext.New(string(refs[id].name))}
		if err := decodeRootItem(&s, item); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b Subvolume) int { return bytes.Compare([]byte(a.Path.Raw()), []byte(b.Path.Raw())) })
	return out, nil
}

// readRootTree collects the subvolumes' root items and back-references.
func readRootTree(fd int) (map[uint64][]byte, map[uint64]rootRef, error) {
	items, refs := map[uint64][]byte{}, map[uint64]rootRef{}
	err := treeSearch(fd, rootTreeObjectID, firstFreeObjectID, lastFreeObjectID, rootItemKey, rootBackrefKey,
		func(objectid, offset uint64, typ uint32, data []byte) error {
			switch typ {
			case rootItemKey:
				items[objectid] = slices.Clone(data)
			case rootBackrefKey:
				if len(data) < 18 {
					return fmt.Errorf("root back-reference of %d: %d bytes", objectid, len(data))
				}
				n := int(binary.LittleEndian.Uint16(data[16:18]))
				if len(data) < 18+n {
					return fmt.Errorf("root back-reference of %d: name past the item", objectid)
				}
				refs[objectid] = rootRef{parent: offset, dirid: binary.LittleEndian.Uint64(data[0:8]), name: slices.Clone(data[18 : 18+n])}
			}
			return nil
		})
	return items, refs, err
}

// pathBuilder builds subvolume paths from their back-references,
// remembering each.
type pathBuilder struct {
	fd    int
	refs  map[uint64]rootRef
	paths map[uint64][]byte
}

// of is the path of subvolume id; false for one being deleted, which has
// no place in the tree any more.
func (b *pathBuilder) of(id uint64, depth int) ([]byte, bool, error) {
	if p, ok := b.paths[id]; ok {
		return p, true, nil
	}
	r, ok := b.refs[id]
	if !ok || depth > 4096 {
		return nil, false, nil
	}
	parent, ok, err := b.of(r.parent, depth+1)
	if err != nil || !ok {
		return nil, ok, err
	}
	dir, err := inoLookup(b.fd, r.parent, r.dirid)
	if errors.Is(err, unix.ENOENT) {
		return nil, false, nil // its directory is gone: being deleted
	}
	if err != nil {
		return nil, false, err
	}
	p := slices.Concat(parent, slashed(parent), dir, r.name)
	b.paths[id] = p
	return p, true, nil
}

// slashed is "/" between a parent path and what follows, nothing at the
// top level.
func slashed(parent []byte) []byte {
	if len(parent) == 0 {
		return nil
	}
	return []byte{'/'}
}

// treeSearch calls fn for every item of tree with an objectid and type in
// the ranges given, in key order, resuming each search after the last key
// returned.
func treeSearch(fd int, tree, minObj, maxObj uint64, minType, maxType uint32, fn func(objectid, offset uint64, typ uint32, data []byte) error) error {
	buf := make([]byte, searchKeySize+8+searchBufferSize)
	obj, typ, off := minObj, minType, uint64(0)
	for {
		clear(buf[:searchKeySize+8])
		ne.PutUint64(buf[0:], tree)
		ne.PutUint64(buf[8:], obj)
		ne.PutUint64(buf[16:], maxObj)
		ne.PutUint64(buf[24:], off)
		ne.PutUint64(buf[32:], ^uint64(0))
		ne.PutUint64(buf[40:], 0)
		ne.PutUint64(buf[48:], ^uint64(0))
		ne.PutUint32(buf[56:], typ)
		ne.PutUint32(buf[60:], maxType)
		ne.PutUint32(buf[64:], 4096)
		ne.PutUint64(buf[searchKeySize:], searchBufferSize)
		if err := ioctl(fd, iocTreeSearchV2, buf); err != nil {
			return fmt.Errorf("searching the tree of tree roots: %w", err)
		}
		n := ne.Uint32(buf[64:])
		if n == 0 {
			return nil
		}
		items := buf[searchKeySize+8:]
		pos := 0
		var lastObj, lastOff uint64
		var lastType uint32
		for range n {
			if pos+searchHeaderSize > len(items) {
				return errors.New("tree search: item header past the buffer")
			}
			h := items[pos : pos+searchHeaderSize]
			lastObj, lastOff, lastType = ne.Uint64(h[8:]), ne.Uint64(h[16:]), ne.Uint32(h[24:])
			l := int(ne.Uint32(h[28:]))
			pos += searchHeaderSize
			if pos+l > len(items) {
				return errors.New("tree search: item past the buffer")
			}
			if err := fn(lastObj, lastOff, lastType, items[pos:pos+l]); err != nil {
				return err
			}
			pos += l
		}
		// The next search starts just after the last key returned.
		switch {
		case lastOff < ^uint64(0):
			obj, typ, off = lastObj, lastType, lastOff+1
		case lastType < maxType:
			obj, typ, off = lastObj, lastType+1, 0
		case lastObj < maxObj:
			obj, typ, off = lastObj+1, minType, 0
		default:
			return nil
		}
	}
}

// inoLookup is the path of directory dirid inside subvolume tree,
// relative to its root ("a/b/" or "" for the root itself).
func inoLookup(fd int, tree, dirid uint64) ([]byte, error) {
	buf := make([]byte, 16+inoLookupPathMax)
	ne.PutUint64(buf[0:], tree)
	ne.PutUint64(buf[8:], dirid)
	if err := ioctl(fd, iocInoLookup, buf); err != nil {
		return nil, err
	}
	return cString(buf[16:]), nil
}

func cString(b []byte) []byte {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return slices.Clone(b)
}

// listUnprivileged walks down from the mount, as libbtrfsutil does for a
// user who is not root: the subvolumes directly in each one
// (GET_SUBVOL_ROOTREF), their names and paths (INO_LOOKUP_USER), then
// their own details (GET_SUBVOL_INFO).
func listUnprivileged(fd int, subvol string) ([]Subvolume, error) {
	w := &userWalk{}
	if err := w.walk(fd, []byte(trimSlashes(subvol)), 0); err != nil {
		return nil, err
	}
	slices.SortFunc(w.out, func(a, b Subvolume) int { return bytes.Compare([]byte(a.Path.Raw()), []byte(b.Path.Raw())) })
	if w.partial {
		return w.out, ErrPartial
	}
	return w.out, nil
}

// userWalk collects what a user can reach, noting what it could not.
type userWalk struct {
	out     []Subvolume
	partial bool
}

func (w *userWalk) walk(dirfd int, prefix []byte, depth int) error {
	if depth > 4096 {
		return errors.New("subvolumes nested too deep")
	}
	refs, err := rootrefs(dirfd)
	if err != nil {
		return err
	}
	for _, r := range refs {
		if err := w.child(dirfd, prefix, r, depth); err != nil {
			return err
		}
	}
	return nil
}

// child reads one subvolume found in dirfd's, and walks into it.
func (w *userWalk) child(dirfd int, prefix []byte, r [2]uint64, depth int) error {
	name, path, err := inoLookupUser(dirfd, r[0], r[1])
	if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) || errors.Is(err, unix.ENOENT) {
		w.partial = true
		return nil
	}
	if err != nil {
		return err
	}
	rel := slices.Concat(path, name)
	// The path is opened below dirfd without following any symbolic
	// link (a directory on it could be swapped for one since the lookup),
	// and must lead to the subvolume the kernel named.
	child, err := unix.Openat2(dirfd, string(rel), &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	})
	if err != nil {
		w.partial = true
		return nil
	}
	defer unix.Close(child) //nolint:errcheck // read only
	s, err := subvolInfo(child)
	if err != nil {
		return err
	}
	if s.ID != r[0] {
		w.partial = true // moved since the lookup
		return nil
	}
	full := slices.Concat(prefix, slashed(prefix), rel)
	s.Path, s.Name = termtext.New(string(full)), termtext.New(string(name))
	w.out = append(w.out, s)
	return w.walk(child, full, depth+1)
}

func trimSlashes(s string) string {
	for len(s) > 0 && s[0] == '/' {
		s = s[1:]
	}
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

// rootrefs lists (treeid, dirid) of the subvolumes directly inside the
// subvolume fd is in, as many calls as the kernel needs (EOVERFLOW).
func rootrefs(fd int) ([][2]uint64, error) {
	var out [][2]uint64
	buf := make([]byte, 4096)
	minTree := uint64(0)
	for {
		clear(buf)
		ne.PutUint64(buf[0:], minTree)
		err := ioctl(fd, iocGetSubvolRootref, buf)
		if err != nil && !errors.Is(err, unix.EOVERFLOW) {
			return nil, fmt.Errorf("listing subvolumes: %w", err)
		}
		n := int(buf[8+maxRootrefBuffer*16])
		for i := range min(n, maxRootrefBuffer) {
			e := buf[8+i*16:]
			out = append(out, [2]uint64{ne.Uint64(e[0:]), ne.Uint64(e[8:])})
		}
		if err == nil {
			return out, nil
		}
		minTree = ne.Uint64(buf[0:])
	}
}

// inoLookupUser is the name of subvolume tree and the path from fd's
// directory to the directory dirid holding it.
func inoLookupUser(fd int, tree, dirid uint64) (name, path []byte, err error) {
	buf := make([]byte, 16+volNameMax+1+inoLookupUserPath)
	ne.PutUint64(buf[0:], dirid)
	ne.PutUint64(buf[8:], tree)
	if err := ioctl(fd, iocInoLookupUser, buf); err != nil {
		return nil, nil, err
	}
	return cString(buf[16 : 16+volNameMax+1]), cString(buf[16+volNameMax+1:]), nil
}

// subvolInfo reads the subvolume fd is the root of (GET_SUBVOL_INFO).
// Offsets in struct btrfs_ioctl_get_subvol_info_args: treeid 0, name 8
// (256 bytes), parent_id 264, dirid 272, generation 280, flags 288, the
// UUIDs 296, 312 and 328, transids from 344, and timespecs of 16 bytes
// (u64 seconds, u32 nanoseconds, padded) from 376.
func subvolInfo(fd int) (Subvolume, error) {
	buf := make([]byte, 504)
	if err := ioctl(fd, iocGetSubvolInfo, buf); err != nil {
		return Subvolume{}, fmt.Errorf("reading a subvolume: %w", err)
	}
	return Subvolume{
		ID: ne.Uint64(buf[0:]), ParentID: ne.Uint64(buf[264:]), Generation: ne.Uint64(buf[280:]),
		ReadOnly: ne.Uint64(buf[288:])&rootSubvolRDOnly != 0,
		UUID:     uuidString(buf[296:312]), ParentUUID: uuidString(buf[312:328]), ReceivedUUID: uuidString(buf[328:344]),
		CreatedGen: ne.Uint64(buf[352:]),
		Created:    timespec(ne.Uint64(buf[392:]), ne.Uint32(buf[400:])),
	}, nil
}

// DeviceInfo reads the size, allocated bytes and node of each device ids
// names, of the filesystem mounted at mount (BTRFS_IOC_DEV_INFO, which
// asks for no privilege: any user who can open the mount). Layout of
// struct btrfs_ioctl_dev_info_args (4096 bytes): devid 0, uuid 8,
// bytes_used 24, total_bytes 32, fsid 40, path 3072 (1024 bytes).
func DeviceInfo(mount string, ids []uint64) (map[uint64]DevInfo, error) {
	f, err := os.Open(mount) //nolint:gosec // a mount point from /proc/self/mountinfo
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", mount, err)
	}
	defer f.Close() //nolint:errcheck // read only
	out := make(map[uint64]DevInfo, len(ids))
	buf := make([]byte, 4096)
	for _, id := range ids {
		clear(buf)
		ne.PutUint64(buf[0:], id)
		err := ioctl(int(f.Fd()), iocDevInfo, buf)
		if errors.Is(err, unix.ENODEV) {
			continue // removed since sysfs was read
		}
		if err != nil {
			return nil, fmt.Errorf("reading device %d: %w", id, err)
		}
		out[id] = DevInfo{Allocated: ne.Uint64(buf[24:]), Size: ne.Uint64(buf[32:]), Path: string(cString(buf[3072:]))}
	}
	return out, nil
}
