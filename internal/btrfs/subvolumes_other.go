// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !(linux && (amd64 || arm64 || 386 || arm || riscv64 || loong64 || s390x))

package btrfs

import "errors"

// ListSubvolumes needs Linux's Btrfs ioctls in their generic encoding.
func ListSubvolumes(string, string) ([]Subvolume, error) {
	return nil, errors.New("listing Btrfs subvolumes is not supported on this system")
}
