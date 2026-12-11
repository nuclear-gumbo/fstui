#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Build fstui with each supported combination of omit tags and
# check that each binary reports exactly the modules it was built with.
# Add a line per new module or meaningful combination.

set -eu

bin=$(mktemp)
trap 'rm -f "$bin"' EXIT
fail=0

# expect <tags> <modules line> <exit without flags> <text expected on stderr>
expect() {
	tags=$1
	want=$2
	want_exit=$3
	want_err=$4
	go build -tags "$tags" -o "$bin" ./cmd/fstui
	got=$("$bin" --version | sed -n 's/^modules: //p')
	if [ "$got" != "$want" ]; then
		echo "FAIL: tags '$tags': modules '$got', want '$want'"
		fail=1
	fi
	set +e
	err=$("$bin" 2>&1 >/dev/null)
	code=$?
	set -e
	if [ "$code" -ne "$want_exit" ]; then
		echo "FAIL: tags '$tags': exit $code, want $want_exit"
		fail=1
	fi
	case $err in
	*"$want_err"*) ;;
	*)
		echo "FAIL: tags '$tags': stderr '$err' lacks '$want_err'"
		fail=1
		;;
	esac
}

expect "" "zfs, btrfs, write, remote" 2 "needs a terminal"
expect "fstui_noremote" "zfs, btrfs, write" 2 "needs a terminal"
expect "fstui_nowrite" "zfs, btrfs, remote" 2 "needs a terminal"
expect "fstui_nowrite fstui_noremote" "zfs, btrfs" 2 "needs a terminal"
expect "fstui_nozfs" "btrfs, write, remote" 2 "needs a terminal"
expect "fstui_nobtrfs" "zfs, write, remote" 2 "needs a terminal"
expect "fstui_nozfs fstui_nowrite" "btrfs, remote" 2 "needs a terminal"
expect "fstui_nozfs fstui_nobtrfs" "write, remote" 2 "includes no storage backends"
expect "fstui_nozfs fstui_nobtrfs fstui_nowrite" "remote" 2 "includes no storage backends"
expect "fstui_demo" "demo, btrfs, write, remote" 2 "needs a terminal"
expect "fstui_demo fstui_noremote" "demo, btrfs, write" 2 "needs a terminal"
expect "fstui_demo fstui_nowrite" "demo, btrfs, remote" 2 "needs a terminal"

# Without the write module the binary contains no code that changes
# storage: none of these packages may be linked in. The demo
# includes the write module but simulates every change
# (cmd/fstui/module_demo_write_test.go).
# no_write_code <tags>
no_write_code() {
	deps=$(go list -deps -tags "$1" ./cmd/fstui)
	for pkg in internal/mutate internal/audit internal/zfs/plan internal/btrfs/plan internal/ui/actions internal/ui/zfsactions internal/ui/btrfsactions; do
		case $deps in
		*"/fstui/$pkg
"* | *"/fstui/$pkg")
			echo "FAIL: tags '$1': links $pkg"
			fail=1
			;;
		esac
	done
	go build -tags "$1" -o "$bin" ./cmd/fstui
	if go tool nm "$bin" | grep -q 'execute\.(\*Mutator)'; then
		echo "FAIL: tags '$1': binary contains execute.Mutator"
		fail=1
	fi
}
no_write_code fstui_nowrite
no_write_code "fstui_demo fstui_nowrite"

# Without the remote module the binary cannot reach another host: no
# Proxmox VE code, and no probe, which every host must pass before
# anything runs there (the write module's code for remote steps stays,
# but it runs only the tools a probe found).
# no_remote_code <tags>
no_remote_code() {
	deps=$(go list -deps -tags "$1" ./cmd/fstui)
	case $deps in
	*"/fstui/internal/pve
"* | *"/fstui/internal/pve")
		echo "FAIL: tags '$1': links internal/pve"
		fail=1
		;;
	esac
	go build -tags "$1" -o "$bin" ./cmd/fstui
	if go tool nm "$bin" | grep -q 'execute\.(\*Remote)\.Probe'; then
		echo "FAIL: tags '$1': binary contains the host probe"
		fail=1
	fi
}
no_remote_code fstui_noremote
no_remote_code "fstui_demo fstui_noremote"

# --version adds one line per module saying what it found on this host:
# the OpenZFS versions, or why there are none (most CI hosts have no ZFS).
# expect_describe <tags> <module> <yes|no>
expect_describe() {
	go build -tags "$1" -o "$bin" ./cmd/fstui
	line=$("$bin" --version | sed -n "s/^$2: //p")
	got=no
	[ -n "$line" ] && got=yes
	if [ "$got" != "$3" ]; then
		echo "FAIL: tags '$1': $2 line '$line', want one: $3"
		fail=1
	fi
}
expect_describe "" zfs yes
expect_describe fstui_nozfs zfs no
expect_describe "" btrfs yes
expect_describe fstui_nobtrfs btrfs no
expect_describe fstui_demo demo yes
expect_describe fstui_demo zfs no

# ZFS and Btrfs are independent: neither backend's packages import the
# other's, and a build without one links none of its packages, the
# change menus included. A forbidden package forbids those below it too.
# no_link <tags or "-"> <package> <forbidden package...>
no_link() {
	tags=$1
	pkg=$2
	shift 2
	[ "$tags" = - ] && tags=
	deps=$(go list -deps -tags "$tags" "$pkg")
	for bad in "$@"; do
		if echo "$deps" | grep -qE "/fstui/$bad(/|\$)"; then
			echo "FAIL: '$pkg' (tags '$tags') links $bad"
			fail=1
		fi
	done
}
no_link - ./internal/btrfs/... internal/zfs internal/ui/zfsview internal/ui/zfsactions
no_link - ./internal/ui/btrfsview internal/zfs internal/ui/zfsview internal/ui/zfsactions
no_link - ./internal/ui/btrfsactions internal/zfs internal/ui/zfsview internal/ui/zfsactions
no_link - ./internal/zfs/... internal/btrfs internal/ui/btrfsview internal/ui/btrfsactions
no_link - ./internal/ui/zfsview internal/btrfs internal/ui/btrfsview internal/ui/btrfsactions
no_link - ./internal/ui/zfsactions internal/btrfs internal/ui/btrfsview internal/ui/btrfsactions
no_link fstui_nobtrfs ./cmd/fstui internal/btrfs internal/ui/btrfsview internal/ui/btrfsactions
no_link fstui_nozfs ./cmd/fstui internal/zfs internal/ui/zfsview internal/ui/zfsactions

[ "$fail" -eq 0 ] && echo "build variants: all pass"
exit "$fail"
