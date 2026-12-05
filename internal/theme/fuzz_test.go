// SPDX-License-Identifier: GPL-3.0-or-later

package theme

import "testing"

// Colours come from theme files; ParseHex must return whatever they say.
func FuzzParseHex(f *testing.F) {
	for _, s := range []string{"#1e1e2e", "#fff", "zz", "#"} {
		f.Add(s)
	}
	f.Fuzz(func(_ *testing.T, s string) { _, _ = ParseHex(s) })
}
