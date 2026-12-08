// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// Reader reads the Btrfs filesystems of one machine. Its sources are
// fields so another host's (over SSH) or recorded ones can stand in.
type Reader struct {
	// Sys is /sys/fs/btrfs; Load, if set, reads it afresh for each read
	// instead (another host's, DumpFS).
	Sys  fs.FS
	Load func(ctx context.Context) (fs.FS, error)
	// Mountinfo returns /proc/self/mountinfo.
	Mountinfo func() ([]byte, error)
	// Resolve follows a mount source to its device node
	// (/dev/disk/by-uuid/... to /dev/sda2); nil takes it as it is.
	Resolve func(string) (string, error)
	// List lists a mounted filesystem's subvolumes (ListSubvolumes);
	// nil where they cannot be read.
	List func(uuid, mount, subvol string) ([]Subvolume, error)
	// Devices reads devices' sizes through a mount (DeviceInfo); nil
	// where they cannot be read.
	Devices func(uuid, mount string, ids []uint64) (map[uint64]DevInfo, error)
}

// NewReader reads this machine's filesystems.
func NewReader() *Reader {
	return &Reader{
		Sys:       os.DirFS("/sys/fs/btrfs"),
		Mountinfo: func() ([]byte, error) { return os.ReadFile("/proc/self/mountinfo") },
		Resolve:   filepath.EvalSymlinks,
		List:      ListSubvolumes,
		Devices:   DeviceInfo,
	}
}

// HostReader reads another host's filesystems from its sysfs, through
// grep (every file under /sys/fs/btrfs but qgroups, which may be many)
// and ls (the device links), and its mount table through cat (mountinfo):
// the filesystems, devices, errors, space and mounts, without subvolumes
// or device sizes, which need ioctls there.
func HostReader(grep func(ctx context.Context) ([]byte, error), ls func(dir string) ([]string, error), mountinfo func() ([]byte, error)) *Reader {
	return &Reader{
		Mountinfo: mountinfo,
		Load: func(ctx context.Context) (fs.FS, error) {
			uuids, err := ls(SysRoot)
			if err != nil {
				return nil, fmt.Errorf("listing %s: %w", SysRoot, err)
			}
			dump, err := grep(ctx)
			if err != nil {
				return nil, err
			}
			links := map[string][]string{}
			for _, u := range uuids {
				if isUUID(u) {
					if links[u], err = ls(SysRoot + "/" + u + "/devices"); err != nil {
						return nil, fmt.Errorf("listing the devices of %s: %w", u, err)
					}
				}
			}
			return DumpFS(dump, links), nil
		},
	}
}

// Supported reports whether the kernel has Btrfs: /sys/fs/btrfs exists
// once the module is loaded, with or without a filesystem mounted. A
// reader of another host (Load) answers false: its caller lists the
// directory there.
func (r *Reader) Supported() bool {
	if r.Sys == nil {
		return false
	}
	_, err := fs.Stat(r.Sys, ".")
	return err == nil
}

// Filesystems are the mounted filesystems, with their mounts.
func (r *Reader) Filesystems(ctx context.Context) ([]Filesystem, error) {
	sys := r.Sys
	if r.Load != nil {
		var err error
		if sys, err = r.Load(ctx); err != nil {
			return nil, err
		}
	}
	fss, err := ReadFilesystems(sys)
	if err != nil {
		return nil, err
	}
	data, err := r.Mountinfo()
	if err != nil {
		return nil, fmt.Errorf("reading the mount table: %w", err)
	}
	mounts, err := ParseMountinfo(string(data))
	if err != nil {
		return nil, err
	}
	AttachMounts(fss, mounts, r.Resolve)
	for i := range fss {
		r.addDeviceInfo(&fss[i])
	}
	return fss, nil
}

// addDeviceInfo adds the devices' sizes, read through one of f's
// mounts. Without them, f lacks "device sizes" (Missing): space that
// depends on them is unknown, not guessed.
func (r *Reader) addDeviceInfo(f *Filesystem) {
	if r.Devices == nil || len(f.Mounts) == 0 {
		f.Missing = append(f.Missing, "device sizes")
		return
	}
	ids := make([]uint64, len(f.Devices))
	for i, d := range f.Devices {
		ids[i] = d.ID
	}
	info, err := r.Devices(f.UUID, f.Mounts[0].Point.Raw(), ids)
	if err != nil {
		f.Missing = append(f.Missing, "device sizes")
		return
	}
	for i, d := range f.Devices {
		f.Devices[i].Info, f.Devices[i].HasInfo = info[d.ID]
	}
}

// ErrThisMachine is returned for what fstui reads only on the machine it
// runs on, through the kernel's ioctls: subvolumes, scrub and balance
// status, device sizes.
var ErrThisMachine = errors.New("read on the machine fstui runs on only, through the kernel; not over ssh")

// ErrNotMounted is returned for subvolumes of a filesystem fstui sees no
// mount of.
var ErrNotMounted = errors.New("not mounted")

// Subvolumes lists f's subvolumes through one of its mounts: the top
// level's if it is mounted (another user sees all that is below it),
// else the first.
func (r *Reader) Subvolumes(_ context.Context, f Filesystem) ([]Subvolume, error) {
	if r.List == nil {
		return nil, ErrThisMachine
	}
	if len(f.Mounts) == 0 {
		return nil, ErrNotMounted
	}
	i := slices.IndexFunc(f.Mounts, func(m Mount) bool { return m.SubvolumeID == fsTreeObjectID })
	m := f.Mounts[max(i, 0)]
	return r.List(f.UUID, m.Point.Raw(), m.Subvolume.Raw())
}
