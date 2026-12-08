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

var ne = binary.NativeEndian // ioctl structs are in the host's order

func ioctl(fd int, req uintptr, buf []byte) error {
	_, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, uintptr(unsafe.Pointer(&buf[0]))) //nolint:gosec // buf is sized to the request's struct
	if e != 0 {
		return e
	}
	return nil
}

func cString(b []byte) []byte {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return slices.Clone(b)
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
