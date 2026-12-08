// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !(linux && (amd64 || arm64 || 386 || arm || riscv64 || loong64 || s390x))

package btrfs

import "errors"

// DeviceInfo needs Linux's Btrfs ioctls in their generic encoding.
func DeviceInfo(string, string, []uint64) (map[uint64]DevInfo, error) {
	return nil, errors.New("reading Btrfs devices is not supported on this system")
}

// CheckMount needs Linux's Btrfs ioctls in their generic encoding.
func CheckMount(string, string) error {
	return errors.New("checking a Btrfs mount is not supported on this system")
}

// ListSubvolumes needs Linux's Btrfs ioctls in their generic encoding.
func ListSubvolumes(string, string, string) ([]Subvolume, error) {
	return nil, errors.New("listing Btrfs subvolumes is not supported on this system")
}
