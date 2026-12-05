// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package execute

import (
	"errors"
	"strings"
	"testing"
)

type events []StepEvent

func (e *events) Record(ev StepEvent) error { *e = append(*e, ev); return nil }

// writeMode is a Switch in write mode.
func writeMode() *Switch {
	s := new(Switch)
	s.Set(Write)
	return s
}

// A step runs on the host with its standard input, is recorded under
// the argv fstui built (not ssh's), and a tool the probe did not check
// there is never run.
func TestRemoteMutate(t *testing.T) {
	r := fakeRemote(t, "pve1")
	r.host.Paths[ZFS] = "/usr/bin/cat" // a tool that shows its input
	var rec events
	m := NewRemoteMutator(r, writeMode(), &rec)
	a := Argv{Tool: ZFS, Stdin: true}
	rep := m.Mutate(PlanRef{ID: 1}, []Argv{a}, []byte("passphrase"))
	if rep.Err != nil || len(rep.Ran) != 1 || string(rep.Ran[0].Stdout) != "passphrase" {
		t.Fatalf("report %+v", rep)
	}
	if len(rec) != 2 || rec[0].Argv.Tool != ZFS {
		t.Errorf("audit %+v", rec)
	}
	if got := m.Unresolved([]Argv{{Tool: ZFS}, {Tool: Tee}}); len(got) != 1 || got[0] != Tee {
		t.Errorf("unresolved %v", got)
	}
}

// ssh failing before the command ran is "not run"; the connection
// ending while it ran is "unknown", and the plan stops either way.
func TestRemoteMutateFailures(t *testing.T) {
	for dest, want := range map[string]error{"down": ErrUnreachable, "drop": ErrOutcomeUnknown} {
		r := fakeRemote(t, dest)
		r.host.Paths = map[Tool]string{ZFS: "/usr/bin/printf", RemoteEnv: "/usr/bin/env"}
		var rec events
		steps := []Argv{{Tool: ZFS, Options: []string{"first"}}, {Tool: ZFS, Options: []string{"second"}}}
		rep := NewRemoteMutator(r, writeMode(), &rec).Mutate(PlanRef{ID: 1}, steps, nil)
		if !errors.Is(rep.Err, want) || rep.Failed == nil || len(rep.NotRun) != 1 {
			t.Errorf("%s: report %+v", dest, rep)
		}
		if msg := rep.Err.Error(); strings.Contains(msg, `\r`) || !strings.Contains(msg, dest) {
			t.Errorf("%s: message %q", dest, msg)
		}
	}
}

// Which of ssh's failures at exit 255 mean nothing ran: only those
// before the command started; anything else is unknown.
func TestSSHNotStarted(t *testing.T) {
	for stderr, want := range map[string]bool{
		"ssh: connect to host pve1 port 22: Connection refused\r\n":                                                              true,
		"No ED25519 host key is known for 10.0.0.1 and you have requested strict checking.\r\nHost key verification failed.\r\n": true,
		"@@@\r\n@    WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!     @\r\n":                                                 true,
		"root@pve1: Permission denied (publickey).\r\n":                                                                          true,
		"Connection to pve1 port 22 timed out\r\n":                                                                               true,
		"Connection to pve1 closed by remote host.\r\n":                                                                          false,
		"Timeout, server pve1 not responding.\r\n":                                                                               false,
		"mux_client_read_packet: read header failed: Broken pipe\r\n":                                                            false,
		"cannot create snapshot 'tank@a': permission denied\n":                                                                   false,
	} {
		if got := sshNotStarted(stderr); got != want {
			t.Errorf("%q: %v, want %v", stderr, got, want)
		}
	}
}

// flipper ends write mode once a step's outcome is recorded, as losing
// the host's lock does.
type flipper struct{ mode *Switch }

func (f flipper) Record(ev StepEvent) error {
	if ev.Phase == Outcome {
		f.mode.Set(ReadOnly)
	}
	return nil
}

// Write mode ending mid-plan stops it before the next step.
func TestMutateStopsWhenModeEnds(t *testing.T) {
	r := fakeRemote(t, "pve1")
	r.host.Paths[ZFS] = "/usr/bin/printf"
	mode := writeMode()
	steps := []Argv{{Tool: ZFS, Options: []string{"a"}}, {Tool: ZFS, Options: []string{"b"}}}
	rep := NewRemoteMutator(r, mode, flipper{mode}).Mutate(PlanRef{ID: 1}, steps, nil)
	if !errors.Is(rep.Err, ErrModeEnded) || len(rep.Ran) != 1 || len(rep.NotRun) != 1 {
		t.Errorf("report %+v", rep)
	}
}

// A step that printed output ran, even if its errors then read like
// ssh's "never connected": the outcome is unknown, not "not run".
func TestRemoteMutateOutputMeansStarted(t *testing.T) {
	r := fakeRemote(t, "liar")
	r.host.Paths = map[Tool]string{ZFS: "/usr/bin/printf", RemoteEnv: "/usr/bin/env"}
	var rec events
	rep := NewRemoteMutator(r, writeMode(), &rec).Mutate(PlanRef{ID: 1}, []Argv{{Tool: ZFS, Options: []string{"made"}}}, nil)
	if !errors.Is(rep.Err, ErrOutcomeUnknown) {
		t.Errorf("report %+v", rep)
	}
}
