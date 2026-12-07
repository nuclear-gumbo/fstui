// SPDX-License-Identifier: GPL-3.0-or-later

// Package btrfs reads Btrfs filesystems: from sysfs and the mount table,
// which every user may read, and from the btrfs tool and the kernel's
// ioctls where root's view is needed (docs/btrfs.md). It knows nothing of
// ZFS: either backend builds and runs without the other.
package btrfs

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// Filesystem is a mounted Btrfs filesystem as sysfs describes it
// (/sys/fs/btrfs/UUID, Documentation/ch-sysfs.rst of btrfs-progs).
type Filesystem struct {
	UUID       string
	Label      termtext.Text
	Generation uint64
	Checksum   string // "crc32c (crc32c-intel)"
	NodeSize   uint64
	SectorSize uint64
	Features   []string
	// Exclusive is the operation running that excludes the others:
	// "none", "balance", "balance paused", "device add", "device
	// delete", "device replace", "resize", "swapfile activate".
	Exclusive string
	Devices   []Device
	// Nodes are the block devices it is on, by kernel name ("sda2",
	// "dm-0"): sysfs does not say which device ID each one is.
	Nodes []string
	Space Space
	// Missing lists what this kernel's sysfs lacks (older kernels):
	// shown as unknown, never guessed.
	Missing []string
	Mounts  []Mount
}

// Device is one device of a filesystem, by its Btrfs device ID.
type Device struct {
	ID            uint64
	Missing       bool
	Writeable     bool
	ReplaceTarget bool
	// Errors are the device's error counters, kept on disk since the
	// filesystem was made or the counters reset (btrfs device stats).
	Errors        ErrorCounters
	HasErrors     bool   // the kernel has error_stats (5.14)
	ScrubSpeedMax uint64 // bytes a second, 0 none
	// Info is the size and node from the device itself, when it could
	// be read (a mount to ask through; sysfs does not have them).
	Info    DevInfo
	HasInfo bool
}

// DevInfo is what BTRFS_IOC_DEV_INFO says of a device: its size in the
// filesystem, the bytes allocated on it, and its node ("/dev/sda2"; ""
// when it is missing).
type DevInfo struct {
	Size, Allocated uint64
	Path            string
}

// Unallocated is the space on the devices not yet allocated to any
// block group, from the devices' own sizes; false when a device's size
// is not known.
func (f Filesystem) Unallocated() (uint64, bool) {
	var n uint64
	for _, d := range f.Devices {
		if !d.HasInfo {
			return 0, false
		}
		n += d.Info.Size - min(d.Info.Allocated, d.Info.Size)
	}
	return n, len(f.Devices) > 0
}

// Size is the devices' total size; false when one is not known.
func (f Filesystem) Size() (uint64, bool) {
	var n uint64
	for _, d := range f.Devices {
		if !d.HasInfo {
			return 0, false
		}
		n += d.Info.Size
	}
	return n, len(f.Devices) > 0
}

// ErrorCounters are a device's error counters.
type ErrorCounters struct {
	Write, Read, Flush, Corruption, Generation uint64
}

// Total is the sum of every counter.
func (e ErrorCounters) Total() uint64 {
	return e.Write + e.Read + e.Flush + e.Corruption + e.Generation
}

// Space is the allocation by block group type.
type Space struct {
	Data, Metadata, System Allocation
	GlobalReserve          uint64
	GlobalReserveUsed      uint64
}

// Allocation is one block group type's space: what is allocated to it and
// used, logically and on disk, and by profile.
type Allocation struct {
	Total, Used         uint64 // logical bytes
	DiskTotal, DiskUsed uint64 // raw bytes on the devices
	Profiles            []ProfileSpace
}

// ProfileSpace is the space of one profile ("raid1", "single", "dup").
type ProfileSpace struct {
	Profile     string
	Total, Used uint64
}

// ReadFilesystems reads every mounted Btrfs from sys, the contents of
// /sys/fs/btrfs, whose directories are named by UUID.
func ReadFilesystems(sys fs.FS) ([]Filesystem, error) {
	entries, err := fs.ReadDir(sys, ".")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil // no Btrfs mounted, or the module not loaded
		}
		return nil, fmt.Errorf("reading /sys/fs/btrfs: %w", err)
	}
	var out []Filesystem
	for _, e := range entries {
		if !e.IsDir() || !isUUID(e.Name()) {
			continue // "features": what the kernel supports
		}
		sub, err := fs.Sub(sys, e.Name())
		if err != nil {
			return nil, err //nolint:wrapcheck // a name from ReadDir
		}
		f, err := ReadFilesystem(sub, e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// ReadFilesystem reads one filesystem's sysfs directory.
func ReadFilesystem(dir fs.FS, uuid string) (Filesystem, error) {
	r := sysReader{dir: dir}
	f := Filesystem{UUID: uuid}
	f.Label = termtext.New(r.text("label"))
	f.Generation = r.number("generation")
	f.Checksum = r.text("checksum")
	f.NodeSize = r.number("nodesize")
	f.SectorSize = r.number("sectorsize")
	f.Exclusive = r.text("exclusive_operation")
	f.Features = r.names("features", false)
	f.Nodes = r.names("devices", true)
	for _, id := range r.names("devinfo", false) {
		d, err := r.device(id)
		if err != nil {
			return Filesystem{}, err
		}
		f.Devices = append(f.Devices, d)
	}
	slices.SortFunc(f.Devices, func(a, b Device) int { return cmp.Compare(a.ID, b.ID) })
	// The reserve is filled ahead (global_rsv_reserved); what is used of
	// it is what is no longer there, as btrfs filesystem df shows it
	// (BTRFS_IOC_SPACE_INFO, fs/btrfs/ioctl.c).
	rsvSize, rsvFilled := r.number("allocation/global_rsv_size"), r.number("allocation/global_rsv_reserved")
	f.Space = Space{
		Data: r.allocation("allocation/data"), Metadata: r.allocation("allocation/metadata"),
		System:            r.allocation("allocation/system"),
		GlobalReserve:     rsvSize,
		GlobalReserveUsed: rsvSize - min(rsvFilled, rsvSize),
	}
	f.Missing = r.missing
	if r.err != nil {
		return Filesystem{}, fmt.Errorf("/sys/fs/btrfs/%s: %w", uuid, r.err)
	}
	return f, nil
}

// sysReader reads files of one directory, keeping the first error and
// noting files the kernel does not have.
type sysReader struct {
	dir     fs.FS
	err     error
	missing []string
}

func (r *sysReader) read(name string) (string, bool) {
	b, err := fs.ReadFile(r.dir, name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		r.missing = append(r.missing, name)
		return "", false
	case err != nil:
		r.fail(err)
		return "", false
	}
	return strings.TrimRight(string(b), "\n"), true
}

func (r *sysReader) fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

func (r *sysReader) text(name string) string {
	s, _ := r.read(name)
	return s
}

func (r *sysReader) number(name string) uint64 {
	s, ok := r.read(name)
	if !ok {
		return 0
	}
	n, err := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
	if err != nil {
		r.fail(fmt.Errorf("%s: %q is not a number", name, s))
	}
	return n
}

func (r *sysReader) flag(name string) bool { return r.number(name) == 1 }

// names lists a directory's entries: directories, or with links any
// entry (devices/ holds symbolic links).
func (r *sysReader) names(dir string, links bool) []string {
	entries, err := fs.ReadDir(r.dir, dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			r.missing = append(r.missing, dir)
		} else {
			r.fail(err)
		}
		return nil
	}
	var out []string
	for _, e := range entries {
		if links || dir == "features" || e.IsDir() {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	return out
}

func (r *sysReader) device(id string) (Device, error) {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return Device{}, fmt.Errorf("devinfo/%s is not a device ID", id)
	}
	p := "devinfo/" + id + "/"
	d := Device{ID: n}
	d.Missing = r.flag(p + "missing")
	d.Writeable = r.flag(p + "writeable")
	d.ReplaceTarget = r.flag(p + "replace_target")
	d.ScrubSpeedMax = r.number(p + "scrub_speed_max")
	if s, ok := r.read(p + "error_stats"); ok {
		e, err := ParseErrorStats(s)
		if err != nil {
			return Device{}, fmt.Errorf("%serror_stats: %w", p, err)
		}
		d.Errors, d.HasErrors = e, true
	}
	return d, nil
}

func (r *sysReader) allocation(dir string) Allocation {
	a := Allocation{
		Total: r.number(dir + "/total_bytes"), Used: r.number(dir + "/bytes_used"),
		DiskTotal: r.number(dir + "/disk_total"), DiskUsed: r.number(dir + "/disk_used"),
	}
	for _, p := range r.names(dir, false) {
		a.Profiles = append(a.Profiles, ProfileSpace{
			Profile: p, Total: r.number(path.Join(dir, p, "total_bytes")), Used: r.number(path.Join(dir, p, "used_bytes")),
		})
	}
	return a
}

// ParseErrorStats reads error_stats: "write_errs N" and so on, a line each.
func ParseErrorStats(s string) (ErrorCounters, error) {
	var e ErrorCounters
	fields := map[string]*uint64{
		"write_errs": &e.Write, "read_errs": &e.Read, "flush_errs": &e.Flush,
		"corruption_errs": &e.Corruption, "generation_errs": &e.Generation,
	}
	seen := 0
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), " ")
		p, known := fields[k]
		if !ok || !known {
			continue // a counter a later kernel adds
		}
		n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return ErrorCounters{}, fmt.Errorf("%s: %q is not a number", k, v)
		}
		*p = n
		seen++
	}
	if seen != len(fields) {
		return ErrorCounters{}, fmt.Errorf("%d of the %d counters", seen, len(fields))
	}
	return e, nil
}

// isUUID reports whether s is a UUID as sysfs names a filesystem.
func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !strings.ContainsRune("0123456789abcdef", c) {
				return false
			}
		}
	}
	return true
}
