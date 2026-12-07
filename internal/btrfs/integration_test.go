// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_integration

package btrfs_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/execute"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/testbtrfs"
)

// readLive reads the running system's Btrfs filesystems and mounts, and
// returns the one fs made.
func readLive(t *testing.T, fs *testbtrfs.FS) btrfs.Filesystem {
	t.Helper()
	fss, err := btrfs.ReadFilesystems(os.DirFS("/sys/fs/btrfs"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		t.Fatal(err)
	}
	mounts, err := btrfs.ParseMountinfo(string(info))
	if err != nil {
		t.Fatal(err)
	}
	btrfs.AttachMounts(fss, mounts, filepath.EvalSymlinks)
	i := slices.IndexFunc(fss, func(f btrfs.Filesystem) bool { return f.UUID == fs.UUID() })
	if i < 0 {
		t.Fatalf("%s not among %d filesystems", fs.UUID(), len(fss))
	}
	return fss[i]
}

// What sysfs and mountinfo say of a real RAID1, and an error counter that
// grows when one device's copy is damaged and scrub reads it.
func TestIntegrationSysfs(t *testing.T) {
	fs := testbtrfs.New(t, "raid1", 2)
	fs.Write("f", 64<<20)
	f := readLive(t, fs)
	if f.Label.Raw() != fs.Label || len(f.Devices) != 2 || len(f.Nodes) != 2 || len(f.Mounts) != 1 ||
		f.Mounts[0].Point.Raw() != fs.Mount || f.Mounts[0].SubvolumeID != 5 || f.Degraded() {
		t.Fatalf("%+v", f)
	}
	if f.Space.Data.Used < 64<<20 || f.Space.Data.DiskUsed != 2*f.Space.Data.Used || f.Space.Data.Profiles[0].Profile != "raid1" {
		t.Errorf("space %+v", f.Space.Data)
	}
	if len(f.Missing) != 0 {
		t.Errorf("6.12 lacks %v", f.Missing)
	}

	fs.CorruptData(1) // the second device's copy of the data
	_ = fs.Scrub()    // it finds, and repairs, errors
	f = readLive(t, fs)
	if f.Devices[1].Errors.Corruption == 0 && f.Devices[1].Errors.Read == 0 {
		t.Errorf("no error counted on the damaged device: %+v", f.Devices)
	}
	if f.Devices[0].Errors.Total() != 0 {
		t.Errorf("errors on the healthy device: %+v", f.Devices[0])
	}
	// What fstui check reads of that scrub, through btrfs scrub status.
	tools, err := execute.Resolve(execute.Btrfs)
	if err != nil {
		t.Fatal(err)
	}
	st, err := btrfs.StatusReader{Run: execute.NewRunner(tools), Root: true, Loc: time.Local}.Scrub(t.Context(), fs.Mount)
	if err != nil || st.State != btrfs.ScrubFinished || st.Errors() == 0 || st.Uncorrectable != 0 || st.Started.IsZero() {
		t.Fatalf("%+v, %v", st, err)
	}
	m := btrfs.Measure(f)
	btrfs.AddScrub(&m, st, time.Now())
	if m.Numbers[btrfs.MetricScrubErrors] == 0 || m.Details[btrfs.MetricScrubErrors] != ", all fixed" || m.Numbers[btrfs.MetricScrubAge] > 1 {
		t.Errorf("%+v", m)
	}
}
