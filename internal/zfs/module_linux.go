// SPDX-License-Identifier: GPL-3.0-or-later

package zfs

// The kernel module's files. A port reads the same through sysctl.
const (
	// moduleDir exists while the zfs kernel module is loaded.
	moduleDir = "/sys/module/zfs"
	// ARCStatsPath is the ARC's statistics. Anyone can read it, so the
	// ARC view works without root.
	ARCStatsPath = "/proc/spl/kstat/zfs/arcstats"
	// KstatDir holds the other kstats. Every user can read them.
	KstatDir = "/proc/spl/kstat/zfs"
	// ParamDir holds the module parameters the ARC limit changes read
	// and write, and ModprobeConf keeps them across reboots.
	ParamDir     = "/sys/module/zfs/parameters"
	ModprobeConf = "/etc/modprobe.d/zfs.conf"
)
