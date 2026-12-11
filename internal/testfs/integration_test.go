// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_integration

package testfs

import (
	"os"
	"strings"
	"testing"
)

// The harness itself, as root: a two-device RAID1 is made, mounted and
// fully removed.
func TestIntegrationNewAndCleanup(t *testing.T) {
	var images []string
	var mount string
	t.Run("make", func(t *testing.T) {
		fs := Btrfs(t, "raid1", 2)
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

// ext4 and XFS are made, mounted and removed; the damage helpers do what
// they say: an error recorded, a filesystem that stopped writing.
func TestIntegrationExt4AndXFS(t *testing.T) {
	e := Ext4(t, "-e", "remount-ro")
	if err := os.WriteFile(e.Path("f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.Sync()
	errs := func() string {
		b, err := os.ReadFile("/sys/fs/ext4/" + e.Node() + "/errors_count")
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	if errs() != "0" {
		t.Fatalf("errors %s at the start", errs())
	}
	e.Ext4BreakFile("f", "errors=remount-ro")
	if errs() == "0" {
		t.Error("no error recorded")
	}
	if err := os.WriteFile(e.Path("g"), []byte("x"), 0o600); err == nil {
		t.Error("ext4 still writes after an error under remount-ro")
	}
	x := XFS(t)
	x.XFSShutdown()
	if _, err := os.ReadDir(x.Mount); err == nil {
		t.Error("a shut down XFS still lists its root")
	}
}
