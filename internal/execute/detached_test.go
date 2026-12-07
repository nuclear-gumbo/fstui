// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package execute

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// A command that leaves a child writing to its output returns when the
// command itself exits, with what it printed; the child is not killed.
func TestRunDetached(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("needs sh")
	}
	marker := t.TempDir() + "/child-ran"
	cmd := exec.Command(sh, "-c", `(sleep 1; echo late; : > "$1") & echo started; echo oops >&2; exit 3`, "sh", marker) //nolint:noctx // the test's own script
	start := time.Now()
	res, err := runDetached(cmd)
	if took := time.Since(start); took > 900*time.Millisecond {
		t.Errorf("waited %v for the child", took)
	}
	if err == nil || !strings.Contains(res.Stderr.Raw(), "started") || !strings.Contains(res.Stderr.Raw(), "oops") {
		t.Errorf("%q, %v", res.Stderr.Raw(), err)
	}
	// The child carries on writing to its (removed) file, and finishes.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Error("the child did not finish")
}

// A background command still running after the grace period has
// started; one that fails at once is reported.
func TestRunBackground(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("needs sh")
	}
	marker := t.TempDir() + "/ran"
	long := exec.Command(sh, "-c", `echo working; sleep 1; : > "$1"`, "sh", marker) //nolint:noctx // the test's own script
	start := time.Now()
	res, err := runBackground(long, 300*time.Millisecond)
	if err != nil || time.Since(start) > 900*time.Millisecond || !strings.Contains(res.Stderr.Raw(), "working") {
		t.Errorf("%q, %v after %v", res.Stderr.Raw(), err, time.Since(start))
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Error("the command was not left to finish")
	}
	fail := exec.Command(sh, "-c", `echo "nothing paused" >&2; exit 2`) //nolint:noctx // as above
	res, err = runBackground(fail, 2*time.Second)
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 2 || !strings.Contains(res.Stderr.Raw(), "nothing paused") {
		t.Errorf("%q, %v", res.Stderr.Raw(), err)
	}
}
