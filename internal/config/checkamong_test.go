// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A rule that spans files is checked with the other files: a warning
// level from a drop-in must stay below the error level the edited file
// sets, and only what the edit got wrong is reported.
func TestCheckAmong(t *testing.T) {
	dir := t.TempDir()
	user := filepath.Join(dir, "config.yaml")
	dropIn := filepath.Join(dir, DropInDir, "thresholds.yaml")
	if err := os.MkdirAll(filepath.Dir(dropIn), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dropIn, []byte("thresholds: {capacity_warn: 85}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tr := trust{euid: uint32(os.Geteuid()), top: dir} // uids are non-negative
	files := []string{user, dropIn}
	if p := tr.checkAmong(files, user, []byte("thresholds: {capacity_error: 95}\n")); len(p) > 0 {
		t.Errorf("an error level above the drop-in's warning: %v", p)
	}
	if p := tr.checkAmong(files, user, []byte("thresholds: {capacity_error: 80}\n")); len(p) != 1 || !strings.Contains(p[0].Msg, "capacity_warn (85) must be below capacity_error (80)") {
		t.Errorf("an error level below the drop-in's warning: %v", p)
	}
}
