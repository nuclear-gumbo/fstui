// SPDX-License-Identifier: GPL-3.0-or-later

// Package userns tells whether a file's owner is outside the user
// namespace fstui runs in, for the checks that require a directory to
// belong to the user or root.
package userns

import (
	"strconv"
	"strings"
)

// Unmapped reports whether uid is the overflow uid of a user namespace
// fstui runs in (a container, a build sandbox): the kernel shows it for
// an owner outside the namespace, such as the host's root owning /. No
// user in the namespace has it, so none can replace what it owns. In
// the host's own namespace the overflow uid is a real user (nobody):
// Unmapped is false there.
func Unmapped(uid uint32) bool {
	ns := userNS()
	return ns.inner && uid == ns.overflow
}

// namespace is what unmapped needs to know of fstui's user namespace.
type namespace struct {
	inner    bool   // not the host's initial user namespace
	overflow uint32 // the uid shown for owners outside it
}

// parseNamespace reads /proc/self/uid_map and /proc/sys/fs/overflowuid.
// The initial namespace maps every uid to itself in one line,
// "0 0 4294967295"; any other map is a namespace inside it. Anything
// unreadable counts as the initial namespace, the stricter reading.
func parseNamespace(uidMap, overflow string) namespace {
	o, err := strconv.ParseUint(strings.TrimSpace(overflow), 10, 32)
	if err != nil {
		return namespace{}
	}
	lines := strings.Split(strings.TrimSpace(uidMap), "\n")
	if len(lines) == 0 || lines[0] == "" {
		return namespace{}
	}
	initial := len(lines) == 1 && strings.Join(strings.Fields(lines[0]), " ") == "0 0 4294967295"
	return namespace{inner: !initial, overflow: uint32(o)}
}
