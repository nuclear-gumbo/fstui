// SPDX-License-Identifier: GPL-3.0-or-later

package execute

import (
	"path"
	"slices"
	"testing"
)

// The probe's output comes from another host. Whatever it is, ParseProbe
// returns, and a tool path it gives is one fstui asked about: a system
// directory and the tool's own name.
func FuzzParseProbe(f *testing.F) {
	f.Add(output("0", pveLs, "Welcome"))
	f.Add(output("1000", []string{"-rwxr-xr-x 1 0 0 1 Jan  1  2026 /usr/sbin/zfs -> /tmp/x"}))
	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := ParseProbe(b)
		if err != nil {
			return
		}
		for tool, at := range p.Paths {
			if path.Base(at) != string(tool) || !slices.Contains(systemDirs, path.Dir(at)) {
				t.Fatalf("%s at %s", tool, at)
			}
		}
	})
}
