// SPDX-License-Identifier: GPL-3.0-or-later

package userns

import (
	"os"
	"sync"
)

// userNS is read once: fstui's user namespace does not change while it
// runs.
var userNS = sync.OnceValue(func() namespace {
	uidMap, err := os.ReadFile("/proc/self/uid_map")
	if err != nil {
		return namespace{}
	}
	overflow, err := os.ReadFile("/proc/sys/fs/overflowuid")
	if err != nil {
		return namespace{}
	}
	return parseNamespace(string(uidMap), string(overflow))
})
