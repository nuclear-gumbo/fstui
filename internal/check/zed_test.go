// SPDX-License-Identifier: GPL-3.0-or-later

package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// trustZED stands in for the check of /proc/PID/exe, which a test's own
// /proc cannot have.
func trustZED(t *testing.T) {
	t.Helper()
	was := zedProgram
	zedProgram = func(string) bool { return true }
	t.Cleanup(func() { zedProgram = was })
}

func TestZEDDetection(t *testing.T) {
	trustZED(t)
	proc := t.TempDir()
	for pid, comm := range map[string]string{"12": "bash\n", "99": "zed\n"} {
		if err := os.MkdirAll(filepath.Join(proc, pid), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(proc, pid, "comm"), []byte(comm), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(proc, pid, "status"), []byte("Name:\tx\nUid:\t0\t0\t0\t0\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rc := filepath.Join(t.TempDir(), "zed.rc")
	if err := os.WriteFile(rc, []byte("ZED_EMAIL_ADDR=\"root\"\n#ZED_SLACK_WEBHOOK_URL=\"x\"\nZED_NTFY_TOPIC=\"zfs\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	z := DetectZED(proc, rc)
	if !z.Running || strings.Join(z.Channels, ",") != "ntfy" || !z.SendsEvents() {
		t.Errorf("%+v", z)
	}
	if z := DetectZED(t.TempDir(), rc); z.Running || z.SendsEvents() {
		t.Errorf("no zed process: %+v", z)
	}
}

// A program another user named zed is not ZED.
func TestZEDOfAnotherUser(t *testing.T) {
	trustZED(t)
	proc := t.TempDir()
	if err := os.MkdirAll(filepath.Join(proc, "99"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "99", "comm"), []byte("zed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "99", "status"), []byte("Name:\tzed\nUid:\t0\t1000\t1000\t1000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if DetectZED(proc, filepath.Join(t.TempDir(), "zed.rc")).Running {
		t.Error("another user's zed counted")
	}
}

// A program started through a link named zed is not ZED.
func TestZEDProgramIsChecked(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "exe")
	if err := os.Symlink("/usr/bin/passwd", exe); err != nil {
		t.Fatal(err)
	}
	if zedProgram(exe) {
		t.Error("passwd counted as zed")
	}
}
