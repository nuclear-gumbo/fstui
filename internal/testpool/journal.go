// SPDX-License-Identifier: GPL-3.0-or-later

package testpool

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// WaitJournal waits up to ten seconds for n journal lines tagged fstui
// since start that contain want. It skips the check, saying so, where
// there is no journalctl.
func WaitJournal(t *testing.T, start time.Time, want string, n int) {
	t.Helper()
	if _, err := exec.LookPath("journalctl"); err != nil {
		t.Log("no journalctl: the journal is not checked")
		return
	}
	since := "@" + strconv.FormatInt(start.Unix()-1, 10)
	var got int
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
		out, err := exec.CommandContext(t.Context(), "journalctl", "-q", "-o", "cat", "-t", "fstui", "--since", since).Output() //nolint:gosec // a fixed program and argv; since is a number
		if err != nil {
			t.Fatalf("journalctl: %v", err)
		}
		if got = strings.Count(string(out), want); got >= n {
			return
		}
	}
	t.Fatalf("the journal has %d of %d lines with %s", got, n, want)
}
