// SPDX-License-Identifier: GPL-3.0-or-later

package userns

import "testing"

// Only a user namespace inside the host's lets the overflow uid own a
// directory above: on the host it is the user nobody.
func TestParseNamespace(t *testing.T) {
	for _, c := range []struct {
		name, uidMap, overflow string
		want                   namespace
	}{
		{"host", "         0          0 4294967295\n", "65534\n", namespace{inner: false, overflow: 65534}},
		{"container", "         0     100000      65536\n", "65534\n", namespace{inner: true, overflow: 65534}},
		{"build sandbox", "      1000       1000          1\n", "65534\n", namespace{inner: true, overflow: 65534}},
		{"two ranges", "0 0 1000\n1000 1000 4294966295\n", "65534\n", namespace{inner: true, overflow: 65534}},
		{"empty map", "", "65534\n", namespace{}},
		{"unreadable overflow", "0 100000 65536\n", "x", namespace{}},
	} {
		if got := parseNamespace(c.uidMap, c.overflow); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
