// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ScrubState is what btrfs scrub status says of the last scrub: none
// recorded (or one started a moment ago whose record is not written yet,
// "no stats available"), running, aborted (cancelled; it can be
// resumed), finished, or interrupted (stopped without a cancel: killed,
// unmounted, rebooted; it can be resumed).
type ScrubState int

// The scrub states.
const (
	ScrubNone ScrubState = iota
	ScrubRunning
	ScrubAborted
	ScrubFinished
	ScrubInterrupted
)

func (s ScrubState) String() string {
	return [...]string{"none", "running", "aborted", "finished", "interrupted"}[s]
}

// ScrubStatus is btrfs scrub status -R of a filesystem, as btrfs-progs
// keeps it (cmds/scrub.c, _print_scrub_ss), read with LC_ALL=C.
type ScrubStatus struct {
	State    ScrubState
	Started  time.Time // or resumed, when Resumed
	Resumed  bool
	Duration time.Duration
	// The counters of struct btrfs_scrub_progress, summed over devices.
	DataBytes, TreeBytes                 uint64
	ReadErrors, CsumErrors, VerifyErrors uint64
	SuperErrors, MallocErrors            uint64
	Corrected, Uncorrectable, Unverified uint64
}

// Errors is the errors the scrub found: read, csum, verify and super
// errors, as btrfs-progs counts them (print_scrub_summary). Those it
// corrected and could not correct are among them; should the counters
// disagree, the larger count is taken.
func (s ScrubStatus) Errors() uint64 {
	return max(s.ReadErrors+s.CsumErrors+s.VerifyErrors+s.SuperErrors, s.Corrected+s.Uncorrectable)
}

// scrubTime is %c in the C locale, as btrfs-progs prints the start.
const scrubTime = "Mon Jan _2 15:04:05 2006"

// ParseScrubStatus reads btrfs scrub status -R. loc is the time zone
// btrfs ran in (it prints local time).
func ParseScrubStatus(out string, loc *time.Location) (ScrubStatus, error) {
	var s ScrubStatus
	if loc == nil {
		loc = time.UTC
	}
	counters := map[string]*uint64{
		"data_bytes_scrubbed": &s.DataBytes, "tree_bytes_scrubbed": &s.TreeBytes,
		"read_errors": &s.ReadErrors, "csum_errors": &s.CsumErrors, "verify_errors": &s.VerifyErrors,
		"super_errors": &s.SuperErrors, "malloc_errors": &s.MallocErrors,
		"corrected_errors": &s.Corrected, "uncorrectable_errors": &s.Uncorrectable, "unverified_errors": &s.Unverified,
	}
	seenUUID := false
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue // "no stats available"
		}
		v = strings.TrimSpace(v)
		if p, ok := counters[k]; ok {
			n, err := strconv.ParseUint(v, 10, 64)
			if err != nil {
				return ScrubStatus{}, fmt.Errorf("scrub status: %s %q", k, v)
			}
			*p = n
			continue
		}
		if err := s.field(k, v, loc); err != nil {
			return ScrubStatus{}, err
		}
		seenUUID = seenUUID || k == "UUID"
	}
	if !seenUUID {
		return ScrubStatus{}, fmt.Errorf("scrub status: no UUID line")
	}
	return s, nil
}

// field reads one of the summary lines.
func (s *ScrubStatus) field(k, v string, loc *time.Location) error {
	switch k {
	case "Scrub started", "Scrub resumed":
		t, err := time.ParseInLocation(scrubTime, v, loc)
		if err != nil {
			return fmt.Errorf("scrub status: %s %q", k, v)
		}
		s.Started, s.Resumed = t, k == "Scrub resumed"
	case "Status":
		states := map[string]ScrubState{"running": ScrubRunning, "aborted": ScrubAborted, "finished": ScrubFinished, "interrupted": ScrubInterrupted}
		st, ok := states[v]
		if !ok {
			return fmt.Errorf("scrub status: Status %q", v)
		}
		s.State = st
	case "Duration":
		d, err := parseDuration(v)
		if err != nil {
			return fmt.Errorf("scrub status: Duration %q", v)
		}
		s.Duration = d
	}
	return nil
}

// parseDuration reads H:MM:SS, hours unbounded.
func parseDuration(v string) (time.Duration, error) {
	f := strings.Split(v, ":")
	if len(f) != 3 {
		return 0, fmt.Errorf("not H:MM:SS")
	}
	var n [3]int64
	for i, p := range f {
		x, err := strconv.ParseInt(p, 10, 32)
		if err != nil || x < 0 {
			return 0, fmt.Errorf("%q", p)
		}
		n[i] = x
	}
	return time.Duration(n[0])*time.Hour + time.Duration(n[1])*time.Minute + time.Duration(n[2])*time.Second, nil
}

// BalanceStatus is btrfs balance status (cmds/balance.c).
type BalanceStatus struct {
	Running, Paused bool
	// Done of about Total chunks balanced, Considered looked at, Left the
	// percentage left.
	Done, Total, Considered uint64
	Left                    int
}

// ParseBalanceStatus reads btrfs balance status, whose exit status is 1
// while a balance runs or is paused (btrfs-balance(8)), not an error.
func ParseBalanceStatus(out string) (BalanceStatus, error) {
	var b BalanceStatus
	lines := strings.Split(strings.TrimSpace(out), "\n")
	first := lines[0]
	switch {
	case strings.HasPrefix(first, "No balance found on '"):
		return b, nil
	case strings.HasPrefix(first, "Balance on '") && strings.HasSuffix(first, "' is running"):
		b.Running = true
	case strings.HasPrefix(first, "Balance on '") && strings.HasSuffix(first, "' is paused"):
		b.Paused = true
	default:
		return BalanceStatus{}, fmt.Errorf("balance status: %q", first)
	}
	if len(lines) < 2 {
		return b, nil
	}
	var left int
	n, err := fmt.Sscanf(strings.Join(strings.Fields(lines[1]), " "), "%d out of about %d chunks balanced (%d considered), %d%% left",
		&b.Done, &b.Total, &b.Considered, &left)
	if err != nil || n != 4 {
		return BalanceStatus{}, fmt.Errorf("balance status: %q", lines[1])
	}
	b.Left = left
	return b, nil
}
