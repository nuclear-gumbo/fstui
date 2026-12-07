// SPDX-License-Identifier: GPL-3.0-or-later

package testbtrfs

import (
	"os"
	"strings"
	"testing"
)

// Anything but a loop device backed by one of this package's images is
// refused, whatever its name.
func TestGuardRefusesOtherDevices(t *testing.T) {
	for _, dev := range []string{"/dev/sda", "/dev/sda1", "/dev/loop", "/dev/loopx/../sda", "loop0", "/dev/mapper/root"} {
		if err := Guard(dev); err == nil {
			t.Errorf("%s accepted", dev)
		}
	}
	if _, err := os.Stat("/sys/block/loop0/loop/backing_file"); err == nil {
		if b, _ := os.ReadFile("/sys/block/loop0/loop/backing_file"); !strings.HasPrefix(string(b), Dir+"/"+Prefix) {
			if err := Guard("/dev/loop0"); err == nil {
				t.Error("a loop device backed by another file accepted")
			}
		}
	}
}

// The harness itself, as root: a two-device RAID1 is made, mounted and
// fully removed.
func TestNewAndCleanup(t *testing.T) {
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
