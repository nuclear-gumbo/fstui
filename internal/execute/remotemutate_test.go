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
