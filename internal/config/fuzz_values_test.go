// SPDX-License-Identifier: GPL-3.0-or-later

package config

import "testing"

// Durations are typed in the Config view and written in files.
func FuzzSettingValues(f *testing.F) {
	for _, s := range []string{"10G", "1.5 TiB", "90s", "1h30m", "-1", "999999999999999999999P"} {
		f.Add(s)
	}
	f.Fuzz(func(_ *testing.T, s string) {
		_, _ = parseDuration(s)
	})
}
