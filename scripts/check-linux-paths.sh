#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Code that reads Linux-only interfaces (/proc, /sys) goes in *_linux.go
# files, so that porting to FreeBSD adds *_freebsd.go files beside them
# instead of changing their callers. Fails on any such path elsewhere.
set -eu

found=$(grep -rnE '"/(proc|sys)(/|")' --include='*.go' cmd internal |
	grep -vE '^[^:]*(_linux|_test)\.go:' |
	# Btrfs exists only on Linux: its package and its wiring.
	grep -vE '^(internal/btrfs/|cmd/fstui/module_btrfs[^/]*\.go:)' |
	# Test filesystems on loop devices, for integration tests on Linux.
	grep -vE '^internal/testfs/' |
	# Files read on another host over ssh: the host's system is not
	# yet told apart (roadmap 0.15), so Linux is assumed there.
	grep -vE '^internal/execute/remotefiles\.go:' ||
	true)
if [ -n "$found" ]; then
	echo "Linux-only paths outside *_linux.go:" >&2
	echo "$found" >&2
	exit 1
fi
