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
