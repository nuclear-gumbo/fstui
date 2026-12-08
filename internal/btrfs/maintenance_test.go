// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"testing"
	"time"
)

// Every state recorded with btrfs-progs 6.14 (scripts/capture-btrfs.sh).
func TestParseScrubStatus(t *testing.T) {
	for scenario, want := range map[string]ScrubState{
		"raid1": ScrubNone, "scrub-starting": ScrubNone, "scrub-running": ScrubRunning,
		"scrub-cancelled": ScrubAborted, "scrub-finished": ScrubFinished,
	} {
		s, err := ParseScrubStatus(recording(t, scenario, "scrub-status.txt"), time.Local)
		if err != nil || s.State != want {
			t.Errorf("%s: %+v, %v", scenario, s, err)
			continue
		}
		if want != ScrubNone && (s.Started.IsZero() || s.Started.Year() != 2026 || s.DataBytes == 0 || s.Errors() != 0) {
			t.Errorf("%s: %+v", scenario, s)
		}
	}
	run, _ := ParseScrubStatus(recording(t, "scrub-running", "scrub-status.txt"), time.Local)
	if run.Duration != 10*time.Second {
		t.Errorf("duration %v", run.Duration)
	}
	for _, bad := range []string{"", "UUID: x\nStatus: exploded\n", "UUID: x\n\tcsum_errors: lots\n", "UUID: x\nDuration: 1:2\n"} {
		if _, err := ParseScrubStatus(bad, time.Local); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	e, _ := ParseScrubStatus("UUID: x\n\tcorrected_errors: 2\n", time.Local)
	if e.Errors() != 2 {
		t.Errorf("corrected errors are errors found: %+v", e)
	}
}

func TestParseBalanceStatus(t *testing.T) {
	run, err := ParseBalanceStatus(recording(t, "balance-running", "balance-status.txt"))
	if err != nil || !run.Running || run.Paused || run.Total != 5 || run.Left != 60 {
		t.Errorf("running: %+v, %v", run, err)
	}
	p, err := ParseBalanceStatus(recording(t, "balance-paused", "balance-status.txt"))
	if err != nil || !p.Paused || p.Done != 3 || p.Left != 40 {
		t.Errorf("paused: %+v, %v", p, err)
	}
	none, err := ParseBalanceStatus(recording(t, "raid1", "balance-status.txt"))
	if err != nil || none.Running || none.Paused {
		t.Errorf("none: %+v, %v", none, err)
	}
	// A mount point is any path: it cannot fake the state.
	odd, err := ParseBalanceStatus("Balance on '/mnt/x' is paused' is running\n")
	if err != nil || !odd.Running {
		t.Errorf("%+v, %v", odd, err)
	}
	if _, err := ParseBalanceStatus("something else\n"); err == nil {
		t.Error("accepted")
	}
}
