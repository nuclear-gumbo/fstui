#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Record what fstui reads of Btrfs, scenario by scenario: the filesystem's
# sysfs directory (each file's contents), its mountinfo line, the btrfs
# commands' output (text and JSON), and lsblk. On throwaway filesystems on
# sparse files through loop devices, labelled fstuitest_cap*; must run as
# root on a disposable host. Writes into the directory given; copy the
# result into testdata/btrfs/<btrfs-progs version>/ as the unprivileged
# user afterwards.
#
# Usage: capture-btrfs.sh <output-dir>

set -eu

if [ "$(id -u)" -ne 0 ]; then
	echo "capture-btrfs: must run as root (loop devices, mounts)" >&2
	exit 1
fi
if [ $# -ne 1 ]; then
	echo "usage: $0 <output-dir>" >&2
	exit 2
fi
out=$(realpath "$1")
mkdir -p "$out"

dir=/var/tmp/fstui-test
prepare_dir() {
	[ -e "$1" ] || mkdir -m 0750 "$1"
	if [ -L "$1" ] || [ ! -d "$1" ] || [ "$(stat -c %u "$1")" != 0 ] ||
		[ $((0$(stat -c %a "$1") & 022)) -ne 0 ]; then
		echo "capture-btrfs: $1 must be a directory owned by root and writable only by root; remove it" >&2
		exit 1
	fi
}
prepare_dir "$dir"
prepare_dir "$dir/mnt"

loops=""
mounts=""
cleanup() {
	for m in $mounts; do umount "$m" 2>/dev/null || umount -l "$m" 2>/dev/null || true; rmdir "$m" 2>/dev/null || true; done
	for l in $loops; do losetup -d "$l" 2>/dev/null || true; done
	rm -f "$dir"/fstuitest_cap*.img
}
trap cleanup EXIT

# make NAME N: N sparse 1 GiB files attached as loop devices; sets $devs.
make() {
	devs=""
	i=0
	while [ "$i" -lt "$2" ]; do
		img="$dir/fstuitest_cap$1-$i.img"
		truncate -s 1G "$img"
		l=$(losetup --find --show "$img")
		loops="$loops $l"
		devs="$devs $l"
		i=$((i + 1))
	done
}

# mountit NAME DEV [OPTIONS]: mount at $dir/mnt/fstuitest_capNAME; sets $m.
mountit() {
	m="$dir/mnt/fstuitest_cap$1"
	mkdir -p "$m"
	mounts="$mounts $m"
	if [ $# -ge 3 ]; then mount -o "$3" "$2" "$m"; else mount "$2" "$m"; fi
}

# rec SCENARIO NAME COMMAND...: stdout, stderr and a failing status.
rec() {
	s=$1
	n=$2
	shift 2
	mkdir -p "$out/$s"
	"$@" > "$out/$s/$n.txt" 2> "$out/$s/$n.err" || echo "exit $?" >> "$out/$s/$n.err"
	[ -s "$out/$s/$n.err" ] || rm -f "$out/$s/$n.err"
	[ -s "$out/$s/$n.txt" ] || rm -f "$out/$s/$n.txt"
}

# snapshot SCENARIO: everything fstui reads of the filesystem at $m.
snapshot() {
	s=$1
	mkdir -p "$out/$s"
	uuid=$(findmnt -n -o UUID "$m")
	# sysfs: each readable file's contents under sysfs/, and the device links.
	(cd "/sys/fs/btrfs/$uuid" && find . -type f -readable | sort | while IFS= read -r f; do
		mkdir -p "$out/$s/sysfs/$(dirname "$f")"
		cat "$f" > "$out/$s/sysfs/$f" 2>/dev/null || true
	done)
	for l in "/sys/fs/btrfs/$uuid/devices/"*; do
		echo "$(basename "$l") $(readlink "$l")"
	done > "$out/$s/sysfs-devices.txt"
	grep " $m " /proc/self/mountinfo | sed "s|$m|MNT|g" > "$out/$s/mountinfo.txt"
	echo "$uuid" > "$out/$s/uuid.txt"
	rec "$s" filesystem-show btrfs filesystem show --raw "$m"
	rec "$s" filesystem-usage btrfs filesystem usage -b "$m"
	rec "$s" filesystem-df btrfs --format json filesystem df "$m"
	rec "$s" device-stats btrfs --format json device stats "$m"
	rec "$s" device-usage btrfs device usage -b "$m"
	rec "$s" scrub-status btrfs scrub status -R "$m"
	rec "$s" balance-status btrfs balance status "$m"
	rec "$s" subvolume-list btrfs subvolume list -a -p -u -q -R -c -g -t "$m"
	sed -i "s|$m|MNT|g" "$out/$s"/*.txt "$out/$s"/*.err 2>/dev/null || true
}

# A two-device RAID1 with subvolumes, a read-only snapshot and data.
make raid1 2
# shellcheck disable=SC2086 # the device list
mkfs.btrfs -q -f -L fstuitest_capraid1 -d raid1 -m raid1 $devs
mountit raid1 "$(echo "$devs" | awk '{print $1}')"
btrfs -q subvolume create "$m/home" "$m/srv"
btrfs -q subvolume create "$m/home/user"
head -c 48M /dev/urandom > "$m/home/user/data"
sync
btrfs -q subvolume snapshot -r "$m/home" "$m/home-snap"
btrfs filesystem sync "$m"
snapshot raid1
rec raid1 subvolume-show btrfs subvolume show "$m/home-snap"
sed -i "s|$m|MNT|g" "$out/raid1/subvolume-show.txt"

# Scrub: running (speed limited through sysfs), cancelled, finished.
uuid=$(findmnt -n -o UUID "$m")
for d in /sys/fs/btrfs/"$uuid"/devinfo/*/; do echo $((1024 * 1024)) > "$d/scrub_speed_max"; done
btrfs scrub start "$m" > /dev/null
sleep 2
snapshot scrub-starting
sleep 10
snapshot scrub-running
btrfs scrub cancel "$m" > /dev/null
snapshot scrub-cancelled
for d in /sys/fs/btrfs/"$uuid"/devinfo/*/; do echo 0 > "$d/scrub_speed_max"; done
btrfs scrub start -B "$m" > /dev/null
snapshot scrub-finished

# Balance: running, then paused, then cancelled.
head -c 400M /dev/urandom > "$m/srv/big"
sync
btrfs balance start --bg -d "$m" > /dev/null
sleep 0.3
snapshot balance-running
btrfs balance pause "$m" > /dev/null || true
snapshot balance-paused
btrfs balance cancel "$m" > /dev/null || true

# Two data profiles: a conversion to single, cancelled part way.
btrfs balance start --bg -dconvert=single "$m" > /dev/null
sleep 0.5
btrfs balance cancel "$m" > /dev/null || true
snapshot two-profiles

# One device, as mkfs makes it by default (single data, DUP metadata).
make single 1
mkfs.btrfs -q -f -L fstuitest_capsingle "${devs# }"
mountit single "${devs# }"
snapshot single

# RAID5 data with RAID1 metadata (upstream's advice), and RAID5 metadata.
make raid5 3
# shellcheck disable=SC2086
mkfs.btrfs -q -f -L fstuitest_capraid5 -d raid5 -m raid1 $devs
mountit raid5 "$(echo "$devs" | awk '{print $1}')"
snapshot raid5
make raid5meta 3
# shellcheck disable=SC2086
mkfs.btrfs -q -f -L fstuitest_capraid5meta -d raid5 -m raid5 $devs
mountit raid5meta "$(echo "$devs" | awk '{print $1}')"
snapshot raid5meta

# Degraded: a RAID1 with one device detached, mounted -o degraded.
make degraded 2
# shellcheck disable=SC2086
mkfs.btrfs -q -f -L fstuitest_capdegraded -d raid1 -m raid1 $devs
first=$(echo "$devs" | awk '{print $1}')
second=$(echo "$devs" | awk '{print $2}')
losetup -d "$second"
btrfs device scan --forget > /dev/null 2>&1 || true
mountit degraded "$first" degraded
snapshot degraded

# Unmounted: what lsblk says of a Btrfs that is not mounted.
make unmounted 1
mkfs.btrfs -q -f -L fstuitest_capunmounted "${devs# }"
rec unmounted lsblk lsblk -J -b -o NAME,PATH,FSTYPE,LABEL,UUID,SIZE,MOUNTPOINTS "${devs# }"

btrfs --version > "$out/btrfs-version.txt"
uname -r > "$out/kernel.txt"

# Each scenario keeps only what it changes from raid1's recording; the
# unmounted one shares nothing with it.
sh "$(dirname "$0")/dedupe-recordings.sh" "$out" raid1 balance-paused balance-running degraded raid5 raid5meta \
	scrub-cancelled scrub-finished scrub-running scrub-starting single two-profiles
