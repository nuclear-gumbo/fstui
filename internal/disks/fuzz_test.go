// SPDX-License-Identifier: GPL-3.0-or-later

package disks

import (
	"os"
	"path/filepath"
	"testing"
)

// lsblk's output names disks by model and serial, which a device reports
// itself; ParseLsblk must return whatever it is.
func FuzzParseLsblk(f *testing.F) {
	if b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "linux", "lsblk.json")); err == nil {
		f.Add(b)
	}
	f.Fuzz(func(_ *testing.T, b []byte) { _, _ = ParseLsblk(b) })
}
