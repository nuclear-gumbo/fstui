// SPDX-License-Identifier: GPL-3.0-or-later

package disks

// Where this machine's disks are: ByIDDir names them by what they are,
// SysBlock lists them with their partitions and holders.
const (
	ByIDDir  = "/dev/disk/by-id"
	SysBlock = "/sys/class/block"
)
