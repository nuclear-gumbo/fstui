// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import "testing"

// The text parsers never panic, whatever another user or a kernel puts in
// front of them.
func FuzzParsers(f *testing.F) {
	f.Add("40 1 0:33 / /mnt rw shared:1 - btrfs /dev/sda rw,degraded,subvolid=5,subvol=/\n")
	f.Add("write_errs 0\nread_errs 0\nflush_errs 0\ncorruption_errs 0\ngeneration_errs 0\n")
	f.Add(`1 2 0:1 / /a\04 rw - btrfs \ rw,subvolid=x` + "\n")
	f.Fuzz(func(_ *testing.T, s string) {
		_, _ = ParseMountinfo(s)
		_, _ = ParseErrorStats(s)
		_ = unescape(s)
		_, _ = ParseScrubStatus(s, nil)
		_, _ = ReadFilesystems(DumpFS([]byte(s), map[string][]string{"11111111-2222-3333-4444-555555555555": {s, "sda"}}))
		_, _ = ParseBalanceStatus(s)
	})
}
