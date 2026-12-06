#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Record what fstui reads of a receiving side before it plans a send: a
# target missing, received into, holding a snapshot of its own, changed
# since its last snapshot, and a full and an incremental receive cut off
# with -s (the resume token, what it resumes, and aborting it). Also the
# progress lines of a real send. On a throwaway pool on a sparse file;
# must run as root on a disposable host.
#
# Writes into the directory given as the only argument; copy the result
# into testdata/zfs/<version>/receive/ as the unprivileged user afterwards.
#
# Usage: capture-receive.sh <output-dir>

set -eu

if [ "$(id -u)" -ne 0 ]; then
	echo "capture-receive: must run as root (creates a pool)" >&2
	exit 1
fi
if [ $# -ne 1 ]; then
	echo "usage: $0 <output-dir>" >&2
	exit 2
fi
out=$1
mkdir -p "$out"

imgdir=/var/tmp/fstui-test
mntdir=$imgdir/mnt
pool=fstuitest_recv
img=$imgdir/$pool.img

# /var/tmp is writable by anyone: refuse a directory someone else created.
prepare_dir() {
	[ -e "$1" ] || mkdir -m 0750 "$1"
	if [ -L "$1" ] || [ ! -d "$1" ] || [ "$(stat -c %u "$1")" != 0 ] ||
		[ $((0$(stat -c %a "$1") & 022)) -ne 0 ]; then
		echo "capture-receive: $1 must be a directory owned by root and writable only by root; remove it" >&2
		exit 1
	fi
}
prepare_dir "$imgdir"
prepare_dir "$mntdir"

cleanup() {
	zpool destroy -f -- "$pool" 2>/dev/null || true
	rm -f -- "$img"
}
trap cleanup EXIT
cleanup

truncate -s 1G "$img"
zpool create -o cachefile=none -O mountpoint="$mntdir/$pool" -O compression=off -- "$pool" "$img"
src=$pool/src
dst=$pool/dst
zfs create -- "$src"
zfs create -o mountpoint=none -- "$dst"
for s in s1 s2 s3; do
	head -c 24M /dev/urandom > "$mntdir/$src/$s"
	sync
	zfs snapshot -- "$src@$s"
done
zfs bookmark -- "$src@s1" "$src#b1"

# What fstui reads of a dataset that is, or may become, a target.
target_cols=name,type,guid,createtxg,receive_resume_token,written,mountpoint,canmount
points_cols=name,type,guid,createtxg
rec() { # rec <name> <command...>: stdout, stderr and a failing status
	name=$1
	shift
	"$@" > "$out/$name.txt" 2> "$out/$name.err" || echo "exit $?" >> "$out/$name.err"
	[ -s "$out/$name.err" ] || rm -f -- "$out/$name.err"
	[ -s "$out/$name.txt" ] || rm -f -- "$out/$name.txt"
}
target() { # target <name> <dataset>
	rec "$1-target" zfs list -H -p -t filesystem,volume -o "$target_cols" -- "$2"
	rec "$1-points" zfs list -H -p -d 1 -t snapshot,bookmark -s createtxg -o "$points_cols" -- "$2"
}

rec source-points zfs list -H -p -d 1 -t snapshot,bookmark -s createtxg -o "$points_cols" -- "$src"
rec feature zpool get -H -p -o value feature@extensible_dataset -- "$pool"
rec available zfs get -H -p -o value available -- "$dst"
target missing "$dst/none"

# A full receive, then an incremental one: the plain cases.
zfs send -- "$src@s1" | zfs receive -u -s -- "$dst/a"
target full "$dst/a"
zfs send -i @s1 -- "$src@s2" | zfs receive -u -s -- "$dst/a"
target incr "$dst/a"

# The target took a snapshot of its own with no change in it: ZFS
# accepts the incremental stream and keeps that snapshot.
zfs send -- "$src@s1" | zfs receive -u -s -- "$dst/own"
zfs snapshot -- "$dst/own@mine"
target own "$dst/own"
rec own-written-since zfs get -H -p -o value written@s1 -- "$dst/own"
rec own-receive sh -c "zfs send -i @s1 -- '$src@s2' | zfs receive -u -s -- '$dst/own'"
target own-after "$dst/own"

# The target changed and then took a snapshot: written is 0 again, but
# written@s1 is not, and ZFS refuses the stream (its message says
# "since most recent snapshot"; the check is since the stream's source).
zfs send -- "$src@s1" | zfs receive -s -o mountpoint="$mntdir/$pool/diverged" -- "$dst/diverged"
head -c 2M /dev/urandom > "$mntdir/$pool/diverged/local"
sync
zfs snapshot -- "$dst/diverged@mine"
target diverged "$dst/diverged"
rec diverged-written-since zfs get -H -p -o value written@s1 -- "$dst/diverged"
rec diverged-receive sh -c "zfs send -i @s1 -- '$src@s2' | zfs receive -u -s -- '$dst/diverged'"

# The target changed since its last snapshot (mounted to write to it).
zfs send -- "$src@s1" | zfs receive -s -o mountpoint="$mntdir/$pool/changed" -- "$dst/changed"
head -c 4M /dev/urandom > "$mntdir/$pool/changed/new"
sync
target changed "$dst/changed"
rec changed-written-since zfs get -H -p -o value written@s1 -- "$dst/changed"
rec changed-receive sh -c "zfs send -i @s1 -- '$src@s2' | zfs receive -u -s -- '$dst/changed'"

# A full receive cut off after 4 MiB, with -s: resumable.
rec cut-full-receive sh -c "zfs send -- '$src@s3' | head -c 4194304 | zfs receive -u -s -- '$dst/cutfull'"
target cut-full "$dst/cutfull"
rec cut-full-list-all zfs list -H -p -r -t all -o name,type -- "$dst"
token=$(zfs get -H -o value receive_resume_token -- "$dst/cutfull")
rec cut-full-resumes zfs send -n -v -P -t "$token"
# An incremental receive cut off, into a target that has s1.
zfs send -- "$src@s1" | zfs receive -u -s -- "$dst/cutincr"
rec cut-incr-receive sh -c "zfs send -i @s1 -- '$src@s3' | head -c 4194304 | zfs receive -u -s -- '$dst/cutincr'"
target cut-incr "$dst/cutincr"
rec cut-incr-hidden zfs list -H -p -t all -o name,type -- "$dst/cutincr/%recv"
token=$(zfs get -H -o value receive_resume_token -- "$dst/cutincr")
rec cut-incr-resumes zfs send -n -v -P -t "$token"
# A new incremental receive while the partial one is kept is refused.
rec cut-incr-again sh -c "zfs send -i @s1 -- '$src@s2' | zfs receive -u -s -- '$dst/cutincr'"
# Resuming finishes it; then a partial one aborted.
rec cut-incr-resume sh -c "zfs send -t '$token' | zfs receive -u -s -- '$dst/cutincr'"
target cut-incr-resumed "$dst/cutincr"
rec cut-full-abort zfs receive -A -- "$dst/cutfull"
target cut-full-aborted "$dst/cutfull"

# A cut-off receive without -s leaves nothing to resume.
rec cut-nos-receive sh -c "zfs send -- '$src@s3' | head -c 4194304 | zfs receive -u -- '$dst/cutnos'"
target cut-nos "$dst/cutnos"

# Progress lines of a real send, one a second, with -v -P.
rec send-progress sh -c "zfs send -v -P -- '$src@s3' | (sleep 3; cat > /dev/null)"
rec send-progress-incr sh -c "zfs send -v -P -i @s1 -- '$src@s3' | (sleep 2; cat > /dev/null)"

zfs version > "$out/zfs-version.txt"
