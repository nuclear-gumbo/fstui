// SPDX-License-Identifier: GPL-3.0-or-later

package notify

import (
	"os"
	"testing"
)

// The tests' CA files are in temporary directories, which fstui's own
// checks rightly refuse (TestCAFileIsChecked checks that); they are read
// plainly here.
func TestMain(m *testing.M) {
	readCA = os.ReadFile
	os.Exit(m.Run())
}
