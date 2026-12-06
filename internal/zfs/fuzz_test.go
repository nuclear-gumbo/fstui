// SPDX-License-Identifier: GPL-3.0-or-later

package zfs

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The parsers read output that names, property values and file names
// written by any user with delegated rights flow into, and they run in
// root sessions. Whatever the input, they must return, not panic.

// seed adds recorded output to a fuzz corpus.
func seed(f *testing.F, files ...string) {
	f.Helper()
	for _, name := range files {
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "zfs", "2.3.9", name)) // test data
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
}

func FuzzJSONParsers(f *testing.F) {
	seed(f, "healthy/zpool-list.json", "healthy/zpool-get-p.json", "healthy/zfs-list.json",
		"healthy/zfs-get-p.json", "healthy/zpool-status.json", "zfs-version.json", "roles/zpool-status.json")
	f.Fuzz(func(_ *testing.T, b []byte) {
		_, _ = ParsePoolList(b)
		_, _ = ParsePoolGet(b)
		_, _ = ParseDatasetList(b)
		_, _ = ParseDatasetGet(b)
		_, _ = ParsePoolStatus(b)
		_, _ = ParseActivity(b, "tank")
		_, _ = ParseVersion(b)
		_, _ = ParseScrubTimers(b)
		_, _ = ParseSnapshotList(b)
	})
}

func FuzzTextParsers(f *testing.F) {
	seed(f, "upgrade/compat-grub2", "healthy/zpool-history.txt", "zfs-version.txt", "events/induced-v.txt",
		"allow/nested.txt", "arcstats/l2arc.txt", "iostat/four-pools.txt", "import/zpool-import-missing.txt", "tune/interval/zpool-iostat-l.txt", "tune/1-seqwrite/txgs",
		"receive/cut-full-target.txt", "receive/source-points.txt", "receive/cut-incr-resumes.txt")
	f.Add([]byte("M\t/tank/a\\0040b\t/tank/c\n+\tF\t/x\\0033\n"))
	f.Add([]byte("destroy\ttank/a@1\nreclaim\t1024\n"))
	f.Fuzz(func(_ *testing.T, b []byte) {
		_, _ = ParseHistory(b)
		_, _ = ParseARCStats(b)
		_, _ = ParseDestroyDryRun(b)
		_, _, _ = ParseDiff(b)
		_, _ = ParseAllow(b)
		_, _, _ = ParseEvents(b, b)
		_, _ = ParseVersionText(b)
		_, _ = ParseSendEstimate(b)
		_, _ = ParseTarget(b)
		_, _ = ParseGUIDPoints(b)
		_, _ = ParseResume(b)
		_, _ = ParseImportable(b)
		_, _ = ParseKstat(b)
		_, _ = ParseTxgs(b)
		_ = ParseCompatibility(b)
		_, _ = DebianCronSchedule(b)
		p := IOStatParser{Sample: func(IOSample) {}}
		for _, l := range bytes.Split(b, []byte("\n")) {
			if p.Line(string(l)) != nil {
				break
			}
		}
	})
}

// Whatever a user puts in a property value or hold tag, logged raw in a
// history event, the events read are exactly the kernel's: the two real
// ones, with their own IDs.
func FuzzEventsForgeResistant(f *testing.F) {
	f.Add([]byte("x\n\nDec  1 2026 10:00:00.5\tereport.fs.zfs.checksum\n        eid = 0xffffffffffffff00\n        time = 0x1 0x0\n"))
	f.Add([]byte("\"\n        eid = 0x99\n(end x)\n"))
	real1 := "Dec  1 2026 10:00:00.111111111\tsysevent.fs.zfs.history_event"
	real2 := "Dec  1 2026 10:00:01.222222222\tereport.fs.zfs.checksum"
	short := []byte(real1 + "\n" + real2 + "\n")
	f.Fuzz(func(t *testing.T, v []byte) {
		if bytes.Contains(v, []byte(real1)) || bytes.Contains(v, []byte(real2)) {
			t.Skip() // the kernel's time to the nanosecond is not known to the user
		}
		verbose := real1 + "\n        history_internal_str = \"" + string(v) + "\"\n" +
			"        time = 0x692d6680 0x69f6bc7\n        eid = 0x21\n\n" +
			real2 + "\n        pool = \"tank\"\n        time = 0x692d6681 0xd3ed78e\n        eid = 0x22\n\n"
		evs, _, err := ParseEvents([]byte(verbose), short)
		if err != nil || len(evs) != 2 || evs[0].ID != 0x21 || evs[1].ID != 0x22 || evs[1].Class.Raw() != "ereport.fs.zfs.checksum" {
			t.Fatalf("%d events, %v: %+v", len(evs), err, evs)
		}
	})
}
