// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package execute

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// pipeIn runs Pipe from and to fake tools, failing the test if it has
// not ended within a minute.
func pipeIn(t *testing.T, m *Mutator, send, receive Argv, moved *atomic.Int64, stop <-chan struct{}) PipeReport {
	t.Helper()
	return pipeBetween(t, m, m, send, receive, moved, stop)
}

// pipeBetween is pipeIn with the sending side on src.
func pipeBetween(t *testing.T, src, m *Mutator, send, receive Argv, moved *atomic.Int64, stop <-chan struct{}) PipeReport {
	t.Helper()
	from := func(*Mutator) *Mutator { return src }
	done := make(chan PipeReport, 1)
	go func() { done <- m.Pipe(PlanRef{ID: 7}, 1, from(m), send, receive, moved, stop) }()
	select {
	case rep := <-done:
		return rep
	case <-time.After(time.Minute):
		t.Fatal("Pipe did not end")
		return PipeReport{}
	}
}

func consumer(t *testing.T) (Argv, string) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "received")
	return Argv{Tool: fake, Options: []string{"consume", f}}, f
}

func received(t *testing.T, f string) int {
	t.Helper()
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatalf("the receiving side wrote nothing: %v", err)
	}
	n, _ := strconv.Atoi(string(b))
	return n
}

func TestPipeCopiesTheStream(t *testing.T) {
	rec := new(recorder)
	recv, f := consumer(t)
	var moved atomic.Int64
	rep := pipeIn(t, fakeMutator(t, Write, rec), Argv{Tool: fake, Options: []string{"produce", "4096"}}, recv, &moved, nil)
	if rep.Err != nil || rep.NotRun || rep.Stopped {
		t.Fatalf("report %+v", rep)
	}
	if rep.Bytes != 4096*16 || moved.Load() != 4096*16 || received(t, f) != 4096*16 {
		t.Errorf("copied %d, counted %d, received %d; want %d", rep.Bytes, moved.Load(), received(t, f), 4096*16)
	}
	if len(rec.events) != 4 || rec.events[0].Phase != Attempt || rec.events[1].Phase != Attempt ||
		rec.events[2].Phase != Outcome || rec.events[3].Phase != Outcome || rec.events[1].Step != 2 {
		t.Errorf("audit %+v", rec.events)
	}
}

// A receiving side that refuses at once ends the sending side, even one
// that would never stop on its own; the receiver's error is the one
// reported.
func TestPipeEndsWhenTheReceiverFails(t *testing.T) {
	rep := pipeIn(t, fakeMutator(t, Write, new(recorder)),
		Argv{Tool: fake, Options: []string{"produceforever"}}, Argv{Tool: fake, Options: []string{"consumefail"}}, nil, nil)
	var ce *CommandError
	if !errors.As(rep.Err, &ce) || ce.Argv.Options[0] != "consumefail" || rep.Stopped {
		t.Fatalf("err %v, report %+v", rep.Err, rep)
	}
	if rep.Send.ExitCode == 0 {
		t.Errorf("the sending side was not ended: %+v", rep.Send.Result)
	}
}

func TestPipeReportsTheSenderFailing(t *testing.T) {
	recv, f := consumer(t)
	rep := pipeIn(t, fakeMutator(t, Write, new(recorder)), Argv{Tool: fake, Options: []string{"producefail"}}, recv, nil, nil)
	var ce *CommandError
	if !errors.As(rep.Err, &ce) || ce.Argv.Options[0] != "producefail" || rep.Send.Stderr.Raw() != "snapshot gone\n" {
		t.Fatalf("err %v, report %+v", rep.Err, rep)
	}
	if received(t, f) != len("partial") {
		t.Errorf("received %d bytes", received(t, f))
	}
}

// Stopping ends the sending side; the receiving side sees the end of
// its input and finishes, and the report says it was stopped.
func TestPipeStops(t *testing.T) {
	rec := new(recorder)
	recv, f := consumer(t)
	stop := make(chan struct{})
	var moved atomic.Int64
	go func() {
		for moved.Load() < 1<<20 {
			time.Sleep(10 * time.Millisecond)
		}
		close(stop)
	}()
	rep := pipeIn(t, fakeMutator(t, Write, rec), Argv{Tool: fake, Options: []string{"produceforever"}}, recv, &moved, stop)
	if !errors.Is(rep.Err, ErrStopped) || !rep.Stopped || rep.Bytes < 1<<20 {
		t.Fatalf("err %v, report %+v", rep.Err, rep)
	}
	if got := received(t, f); int64(got) != rep.Bytes {
		t.Errorf("received %d of the %d bytes copied", got, rep.Bytes)
	}
	if len(rec.events) != 4 || !rec.events[2].Stopped || !rec.events[3].Stopped || rec.events[0].Stopped {
		t.Errorf("audit %+v", rec.events)
	}
}

func TestPipeRunsNothingReadOnlyOrDry(t *testing.T) {
	for _, mode := range []Mode{ReadOnly, DryRun} {
		rec := new(recorder)
		recv, f := consumer(t)
		rep := pipeIn(t, fakeMutator(t, mode, rec), Argv{Tool: fake, Options: []string{"produce", "1"}}, recv, nil, nil)
		if ran(f) {
			t.Errorf("%v: the receiving side ran", mode)
		}
		if mode == ReadOnly && (!errors.Is(rep.Err, ErrReadOnly) || len(rec.events) != 0) {
			t.Errorf("read-only: %+v, %d records", rep, len(rec.events))
		}
		if mode == DryRun && (rep.Err != nil || !rep.DryRun || len(rec.events) != 4) {
			t.Errorf("dry run: %+v, %d records", rep, len(rec.events))
		}
	}
}

// Neither side starts unless both attempts were recorded.
func TestPipeNeedsItsAttemptsRecorded(t *testing.T) {
	for failAt := 1; failAt <= 2; failAt++ {
		recv, f := consumer(t)
		rep := pipeIn(t, fakeMutator(t, Write, &recorder{failAt: failAt}), Argv{Tool: fake, Options: []string{"produce", "1"}}, recv, nil, nil)
		if !rep.NotRun || rep.Err == nil || ran(f) {
			t.Errorf("audit failing at %d: %+v", failAt, rep)
		}
	}
}

// An operand that would be read as an option, for a tool that takes
// no --, stops the pipe before either side starts.
func TestPipeRefusesADashOperandWithoutSeparator(t *testing.T) {
	recv, f := consumer(t)
	bad := Argv{Tool: fake, Options: []string{"produce", "1"}, Operands: []string{"-R"}, NoSeparator: true}
	rep := pipeIn(t, fakeMutator(t, Write, new(recorder)), bad, recv, nil, nil)
	if !rep.NotRun || !errors.Is(rep.Err, ErrOperandOption) || ran(f) {
		t.Errorf("report %+v", rep)
	}
}

// remoteFake is a Mutator on a fake host whose zfs is the fake tool.
func remoteFake(t *testing.T, dest string) *Mutator {
	t.Helper()
	r := fakeRemote(t, dest)
	path, _ := fakeRunner(t).tools.Path(fake)
	if r.host.Paths == nil {
		r.host.Paths = map[Tool]string{RemoteEnv: "/usr/bin/env"}
	}
	r.host.Paths[ZFS] = path
	return NewRemoteMutator(r, writeMode(), new(recorder))
}

// The stream goes from a host to this machine and from this machine to
// a host through ssh, and the audit names each side's host.
func TestPipeOverSSH(t *testing.T) {
	local := fakeMutator(t, Write, new(recorder))
	recv, f := consumer(t)
	rec := new(recorder)
	m := fakeMutator(t, Write, rec)
	rep := pipeBetween(t, remoteFake(t, "pve1"), m, Argv{Tool: ZFS, Options: []string{"produce", "64"}}, recv, nil, nil)
	if rep.Err != nil || received(t, f) != 64*16 {
		t.Fatalf("from pve1: %+v", rep)
	}
	if rec.events[0].Host != "pve1" || rec.events[1].Host != "" {
		t.Errorf("hosts %q, %q", rec.events[0].Host, rec.events[1].Host)
	}
	to := remoteFake(t, "pve2")
	f2 := filepath.Join(t.TempDir(), "received")
	rep = pipeBetween(t, local, to, Argv{Tool: fake, Options: []string{"produce", "64"}}, Argv{Tool: ZFS, Options: []string{"consume", f2}}, nil, nil)
	if rep.Err != nil || received(t, f2) != 64*16 {
		t.Fatalf("to pve2: %+v", rep)
	}
}

// A connection to the receiving host that ends while the stream runs
// leaves the outcome unknown, as for any change on a host.
func TestPipeLostConnection(t *testing.T) {
	f := filepath.Join(t.TempDir(), "received")
	rep := pipeBetween(t, fakeMutator(t, Write, new(recorder)), remoteFake(t, "drop"),
		Argv{Tool: fake, Options: []string{"produce", "64"}}, Argv{Tool: ZFS, Options: []string{"consume", f}}, nil, nil)
	if !errors.Is(rep.Err, ErrOutcomeUnknown) {
		t.Fatalf("err %v", rep.Err)
	}
}
