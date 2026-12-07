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
	// Sys is /sys/fs/btrfs.
	Sys fs.FS
	// Mountinfo returns /proc/self/mountinfo.
	Mountinfo func() ([]byte, error)
	// Resolve follows a mount source to its device node
	// (/dev/disk/by-uuid/... to /dev/sda2); nil takes it as it is.
	Resolve func(string) (string, error)
	// List lists a mounted filesystem's subvolumes (ListSubvolumes);
	// nil where they cannot be read.
	List func(mount, subvol string) ([]Subvolume, error)
}

// NewReader reads this machine's filesystems.
func NewReader() *Reader {
	return &Reader{
		Sys:       os.DirFS("/sys/fs/btrfs"),
		Mountinfo: func() ([]byte, error) { return os.ReadFile("/proc/self/mountinfo") },
		Resolve:   filepath.EvalSymlinks,
		List:      ListSubvolumes,
	}
}

// Supported reports whether the kernel has Btrfs: /sys/fs/btrfs exists
// once the module is loaded, with or without a filesystem mounted.
func (r *Reader) Supported() bool {
	_, err := fs.Stat(r.Sys, ".")
	return err == nil
}

// Filesystems are the mounted filesystems, with their mounts.
func (r *Reader) Filesystems(context.Context) ([]Filesystem, error) {
	fss, err := ReadFilesystems(r.Sys)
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
	return fss, nil
}

// ErrNotMounted is returned for subvolumes of a filesystem fstui sees no
// mount of.
var ErrNotMounted = errors.New("not mounted")

// Subvolumes lists f's subvolumes through one of its mounts: the top
// level's if it is mounted (another user sees all that is below it),
// else the first.
func (r *Reader) Subvolumes(_ context.Context, f Filesystem) ([]Subvolume, error) {
	if r.List == nil {
		return nil, errors.New("subvolumes are not read here")
	}
	if len(f.Mounts) == 0 {
		return nil, ErrNotMounted
	}
	i := slices.IndexFunc(f.Mounts, func(m Mount) bool { return m.SubvolumeID == fsTreeObjectID })
	m := f.Mounts[max(i, 0)]
	return r.List(m.Point.Raw(), m.Subvolume.Raw())
}
