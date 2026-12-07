#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Destroy leftover test pools and Btrfs test filesystems, and their sparse
# backing files. Only pools whose name starts with the test prefix, Btrfs
# filesystems mounted under the test directory's mnt, and loop devices
# backed by its images are touched; only image files and empty mount points
# inside that directory are deleted.

set -eu

prefix=fstuitest_
imgdir=/var/tmp/fstui-test

if [ "$(id -u)" -ne 0 ]; then
	echo "test-clean: must run as root (destroys pools)" >&2
	exit 1
fi

# A pool left by a run that was cancelled can stay busy for a few seconds
# while that run's processes are killed, so a destroy that fails is tried
# again for up to 30 seconds before the cleanup gives up.
destroy() {
	tries=0
	until zpool destroy -f "$1"; do
		tries=$((tries + 1))
		if [ "$tries" -ge 10 ]; then
			return 1
		fi
		sleep 3
	done
}

# Btrfs test filesystems (internal/testbtrfs): unmount, then detach their
# loop devices, before their images are deleted below.
if [ -r /proc/self/mounts ]; then
	awk -v dir="$imgdir/mnt/$prefix" '$3 == "btrfs" && index($2, dir) == 1 { print $2 }' /proc/self/mounts |
		while IFS= read -r mnt; do
			echo "unmounting $mnt"
			umount "$mnt" || umount -l "$mnt"
		done
fi
if command -v losetup >/dev/null 2>&1; then
	losetup -n -O NAME,BACK-FILE 2>/dev/null | while read -r dev file; do
		case $file in
		"$imgdir/$prefix"*)
			echo "detaching $dev ($file)"
			losetup -d "$dev"
			;;
		esac
	done
fi

# ZFS is optional: a machine with Btrfs only has no zpool.
command -v zpool >/dev/null 2>&1 && zpool list -H -o name | while IFS= read -r pool; do
	case $pool in
	"$prefix"?*)
		echo "destroying pool $pool"
		destroy "$pool"
		;;
	esac
done

# Only a directory root owns and nobody else can write is cleaned: the
# tests refuse any other, so its files are not test pools' (testpool.go).
if [ -d "$imgdir" ] && [ ! -L "$imgdir" ]; then
	if [ "$(stat -c %u "$imgdir")" = 0 ] && [ $((0$(stat -c %a "$imgdir") & 022)) -eq 0 ]; then
		find "$imgdir" -maxdepth 1 -type f -name "${prefix}*.img" -print -delete
		# Mount points left by pools and filesystems: only empty ones go.
		if [ -d "$imgdir/mnt" ] && [ ! -L "$imgdir/mnt" ]; then
			find "$imgdir/mnt" -mindepth 1 -maxdepth 1 -type d -name "${prefix}*" -empty -delete
		fi
	else
		echo "test-clean: $imgdir is not owned by root or is writable by others; not touching it" >&2
	fi
fi
