// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_integration

package testbtrfs

import (
	"os"
	"testing"
)

// The harness itself, as root: a two-device RAID1 is made, mounted and
// fully removed.
func TestIntegrationNewAndCleanup(t *testing.T) {
	var images []string
	var mount string
	t.Run("make", func(t *testing.T) {
		fs := New(t, "raid1", 2)
		fs.Subvolume("a")
		fs.Write("a/f", 1<<20)
		fs.Snapshot("a", "a-snap", true)
		if fs.UUID() == "" || len(fs.Devices) != 2 {
			t.Fatalf("%+v", fs)
		}
		if _, err := os.Stat("/sys/fs/btrfs/" + fs.UUID()); err != nil {
			t.Fatalf("not mounted: %v", err)
		}
		images, mount = fs.Images, fs.Mount
	})
	if mount == "" {
		t.Skip("not root")
	}
	for _, img := range images {
		if _, err := os.Stat(img); err == nil {
			t.Errorf("%s left behind", img)
		}
	}
	if mounted(mount) {
		t.Errorf("%s still mounted", mount)
	}
}
