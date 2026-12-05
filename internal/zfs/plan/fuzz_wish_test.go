// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package plan

import "testing"

// The ARC limits are typed in a form.
func FuzzParseWish(f *testing.F) {
	f.Add("8G", "1G")
	f.Add("", "")
	f.Add("50%", "x")
	f.Fuzz(func(_ *testing.T, maxS, minS string) { _, _ = parseWish(maxS, minS) })
}
