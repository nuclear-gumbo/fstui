// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package execute

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// Mode is whether fstui may change storage.
type Mode int32

// Modes. ReadOnly is the zero value, so a Switch nobody set is read-only.
const (
	ReadOnly Mode = iota
	Write
	DryRun // plans are built and audited, nothing runs
)

func (m Mode) String() string {
	switch m {
	case Write:
		return "write"
	case DryRun:
		return "dry-run"
	case ReadOnly:
		return "read-only"
	}
	return "unknown"
}

// Switch holds the session's mode. The UI changes it (the W key) and the
// Mutator reads it before every plan, so a view cannot run a change by
// passing a mode of its own.
type Switch struct{ v atomic.Int32 }

// Set changes the mode.
func (s *Switch) Set(m Mode) { s.v.Store(int32(m)) }

// Get returns the mode.
func (s *Switch) Get() Mode { return Mode(s.v.Load()) }

// ErrReadOnly is returned by Mutate in read-only mode.
var ErrReadOnly = errors.New("fstui is in read-only mode; nothing was run")

// Phase of an audit record.
type Phase string

// Phases.
const (
	Attempt Phase = "attempt"
	Outcome Phase = "result"
)

// PlanRef names the plan a step belongs to in the audit log.
type PlanRef struct {
	ID     uint64
	Op     string // e.g. "snapshot-create"
	SHA256 string // of the saved plan it was applied from; empty otherwise
}

// StepEvent is what the Recorder is told before and after each step.
type StepEvent struct {
	// Host is the ssh destination the step runs on; empty for this
	// machine.
	Host     string
	Mode     Mode
	Plan     PlanRef
	Step     int // from 1
	Phase    Phase
	Argv     Argv
	ExitCode int           // result only
	Duration time.Duration // result only
	Stderr   termtext.Text // result only
	// Stopped marks the result of a stream the user stopped (Pipe):
	// not a failure, and resumable where the receiving side kept it.
	Stopped bool
}

// Recorder keeps the audit trail. A step runs only after its attempt
// was recorded; an error from Record stops the plan.
type Recorder interface {
	Record(StepEvent) error
}

// StepResult is one step that ran (or, in dry-run mode, would have).
type StepResult struct {
	Argv Argv
	Result
}

// Report is what Mutate did: the steps that ran, the one that failed,
// and the steps that did not run because of it.
type Report struct {
	Ran    []StepResult
	Failed *StepResult // nil if no step failed
	NotRun []Argv
	Err    error // why the plan stopped; nil when every step succeeded
	DryRun bool  // nothing was started
	// Simulated: the steps were carried out by the demo's simulation.
	Simulated bool
}

// Mutator runs changes. It is separate from Runner so that code holding
// only a Runner cannot change storage.
type Mutator struct {
	tools *Tools
	mode  *Switch
	audit Recorder
	// simulate, if set, carries out a step instead of starting a
	// process: the demo build changes its recorded state with it.
	simulate func(Argv, []byte) (Result, error)
	// remote, if set, runs each step on that host through ssh.
	remote *Remote
	// host is the destination records name: remote's, or the demo's
	// node for a simulated change there.
	host string
}

// OnHost records simulated steps as run on dest: the demo's nodes, which
// stand for hosts reached over ssh.
func (m *Mutator) OnHost(dest string) *Mutator {
	m.host = dest
	return m
}

// NewRemoteMutator returns a Mutator that runs every step on r's host,
// after the same mode checks and audit records as a local one. r must
// have been probed: only the tools the probe checked there are run.
func NewRemoteMutator(r *Remote, mode *Switch, audit Recorder) *Mutator {
	return &Mutator{tools: r.run.tools, mode: mode, audit: audit, remote: r, host: r.host.Destination}
}

// ErrModeEnded is returned when the mode changed while a plan ran: on
// another host, write mode ends when the connection holding its lock
// does, and from then on another fstui may change that host.
var ErrModeEnded = errors.New("write mode ended while the plan ran, so nothing more was run")

// ErrOutcomeUnknown is returned for a step on another host whose ssh
// connection ended while it ran: the change may or may not have been
// made. Like every failure it stops the plan and is never retried.
var ErrOutcomeUnknown = errors.New("the connection ended while the change ran, so whether it was made is unknown; nothing was retried, and fstui reads the pools again")

// NewSimulatedMutator returns a Mutator that never starts a process: each
// step is handed to simulate, after the same mode checks and audit
// records as a real one. Only the demo build uses it.
func NewSimulatedMutator(mode *Switch, audit Recorder, simulate func(Argv, []byte) (Result, error)) *Mutator {
	return &Mutator{tools: &Tools{}, mode: mode, audit: audit, simulate: simulate}
}

// NewMutator returns a Mutator for tools resolved by Resolve, governed by
// mode and recording every step to audit.
func NewMutator(tools *Tools, mode *Switch, audit Recorder) *Mutator {
	return &Mutator{tools: tools, mode: mode, audit: audit}
}

// Unresolved lists the tools steps use that were not resolved at
// startup, each once: optional tools a system may lack or that failed
// their ownership check. A simulated mutator runs no tools and needs
// none.
func (m *Mutator) Unresolved(steps []Argv) []Tool {
	if m.simulate != nil {
		return nil
	}
	var out []Tool
	for _, a := range steps {
		_, ok := m.tools.Path(a.Tool)
		if m.remote != nil {
			_, ok = m.remote.host.Paths[a.Tool]
		}
		if !ok && !slices.Contains(out, a.Tool) {
			out = append(out, a.Tool)
		}
		if _, ok := m.tools.Path(Setpriv); a.As != nil && !ok && !slices.Contains(out, Setpriv) {
			out = append(out, Setpriv)
		}
	}
	return out
}

// maxMutateOutput bounds what is kept of a step's output.
const maxMutateOutput = 1 << 20

// Mutate runs the steps of plan in order. It takes no context: a change that
// has started is never cancelled or timed out, and nothing is retried. The
// first failure stops the plan. stdin, if any, is given only to steps
// marked Stdin; the caller zeroes it after return.
func (m *Mutator) Mutate(plan PlanRef, steps []Argv, stdin []byte) Report {
	return m.MutateFrom(plan, 1, steps, stdin)
}

// MutateFrom is Mutate with the steps numbered from first in the audit
// log: the steps after a plan's streams.
func (m *Mutator) MutateFrom(plan PlanRef, first int, steps []Argv, stdin []byte) Report {
	mode := m.mode.Get()
	if mode == ReadOnly {
		return Report{NotRun: steps, Err: ErrReadOnly}
	}
	rep := Report{DryRun: mode == DryRun, Simulated: m.simulate != nil}
	for i, a := range steps {
		if m.mode.Get() != mode {
			rep.NotRun, rep.Err = steps[i:], ErrModeEnded
			return rep
		}
		ev := StepEvent{Host: m.host, Mode: mode, Plan: plan, Step: first + i, Phase: Attempt, Argv: a}
		if err := m.audit.Record(ev); err != nil {
			rep.NotRun, rep.Err = steps[i:], fmt.Errorf("audit log: %w; nothing more was run", err)
			return rep
		}
		res, err := m.step(mode, a, stdin)
		ev.Phase, ev.ExitCode, ev.Duration, ev.Stderr = Outcome, res.ExitCode, res.Duration, res.Stderr
		auditErr := m.audit.Record(ev)
		sr := StepResult{Argv: a, Result: res}
		if err != nil {
			rep.Failed, rep.NotRun, rep.Err = &sr, steps[i+1:], err
			return rep
		}
		rep.Ran = append(rep.Ran, sr)
		if auditErr != nil {
			rep.NotRun, rep.Err = steps[i+1:], fmt.Errorf("audit log: %w; nothing more was run", auditErr)
			return rep
		}
	}
	return rep
}

func (m *Mutator) step(mode Mode, a Argv, stdin []byte) (Result, error) {
	if mode == DryRun {
		return Result{}, nil
	}
	if err := a.Check(); err != nil {
		return Result{ExitCode: -1}, err
	}
	switch {
	case a.Input != nil:
		stdin = a.Input
	case !a.Stdin:
		stdin = nil
	}
	if m.simulate != nil {
		return m.simulate(a, stdin)
	}
	run, err := m.command(a)
	if err != nil {
		return Result{ExitCode: -1}, err
	}
	res, err := m.start(a, run, stdin)
	if m.remote != nil {
		err = m.remoteError(a, res, err)
	}
	return res, err
}

// command is what runs a: the tool itself, or ssh running it on the
// remote host.
func (m *Mutator) command(a Argv) (Argv, error) {
	if m.remote != nil && (a.Detached || a.Background) {
		return Argv{}, fmt.Errorf("%s: a command that keeps running in the background runs only on this machine", a.Tool)
	}
	if m.remote != nil && a.As != nil {
		return Argv{}, fmt.Errorf("%s: a command run as another user runs only on this machine", a.Tool)
	}
	if m.remote != nil {
		return m.remote.host.Wrap(a)
	}
	if a.As != nil {
		path, ok := m.tools.Path(a.Tool)
		if !ok {
			return Argv{}, fmt.Errorf("%s: %w", a.Tool, ErrNotResolved)
		}
		inner := a
		inner.As = nil
		return Argv{Tool: Setpriv, Options: a.As.asOptions(), Operands: append([]string{path}, inner.Args()...)}, nil
	}
	return a, nil
}

// remoteError names the host in a failed step on it, and tells a step
// ssh never started (nothing was done) from one whose connection ended
// while it ran (unknown). ssh exits 255 for its own failures; zfs and
// zpool never do, so 255 without ssh saying it never started is taken
// as unknown, whatever else ssh printed. A step that printed anything on
// its output ran, whatever its errors say: they are the host's and could
// read like ssh's.
func (m *Mutator) remoteError(a Argv, res Result, err error) error {
	var ce *CommandError
	if !errors.As(err, &ce) {
		return err
	}
	ce.Argv, ce.Host = a, m.remote.host.Destination
	if ce.ExitCode == sshFailure && (len(res.Stdout) > 0 || !sshNotStarted(res.Stderr.Raw())) {
		return fmt.Errorf("%s on %s: %w (%s)", a, ce.Host, ErrOutcomeUnknown, oneLine(res.Stderr.Raw()))
	}
	return ce
}

// start runs run, which carries out a: a's own tool, or ssh.
func (m *Mutator) start(a, run Argv, stdin []byte) (Result, error) {
	path, ok := m.tools.Path(run.Tool)
	if !ok {
		return Result{ExitCode: -1}, fmt.Errorf("%s: %w", run.Tool, ErrNotResolved)
	}
	// As in Read: a verified absolute path and an argv vector, no shell.
	// No context: see Mutate.
	cmd := exec.Command(path, run.Args()...) //nolint:gosec,noctx // see above
	cmd.Env = envFor(run.Tool)
	cmd.Dir = "/"
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	start := time.Now()
	var res Result
	var err error
	switch {
	case run.Background:
		res, err = runBackground(cmd, backgroundGrace)
	case run.Detached:
		res, err = runDetached(cmd)
	default:
		stdout := &limitedBuffer{max: maxMutateOutput}
		stderr := &limitedBuffer{max: maxMutateOutput}
		cmd.Stdout, cmd.Stderr = stdout, stderr
		err = cmd.Run()
		res = Result{Stdout: stdout.Bytes(), Stderr: termtext.New(stderr.String())}
	}
	res.Duration = time.Since(start)
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return res, nil
	case errors.As(err, &exitErr):
		res.ExitCode = exitErr.ExitCode()
		if a.Done != "" && strings.Contains(res.Stderr.Raw(), a.Done) {
			return res, nil // made; the message stays in the result
		}
		return res, &CommandError{Argv: a, ExitCode: res.ExitCode, Stderr: res.Stderr}
	default:
		res.ExitCode = -1
		return res, fmt.Errorf("starting %s: %w", a, err)
	}
}

// sshNotStarted reports whether stderr says ssh never ran the command:
// it could not connect, find the name, trust the host's key or log in.
func sshNotStarted(stderr string) bool { return sshSaid(stderr, sshBeforeRun) }

// runDetached runs cmd with its output in a new file (Argv.Detached):
// Run returns when the command itself exits, whatever children it left
// writing. The file is removed once read; a child still writing keeps
// its open file until it ends. Output and errors are kept together, as
// stderr, so the error message the command printed is shown.
func runDetached(cmd *exec.Cmd) (Result, error) {
	f, err := os.CreateTemp("", "fstui-step-*")
	if err != nil {
		return Result{ExitCode: -1}, fmt.Errorf("a file for the output: %w", err)
	}
	defer os.Remove(f.Name()) //nolint:errcheck // a private temporary file; nothing to do if it stays
	defer f.Close()           //nolint:errcheck // read below
	cmd.Stdout, cmd.Stderr = f, f
	runErr := cmd.Run()
	out := make([]byte, maxMutateOutput)
	n, _ := f.ReadAt(out, 0)                                     // short or empty output reads as what there is
	return Result{Stderr: termtext.New(string(out[:n]))}, runErr //nolint:wrapcheck // the caller reads its *exec.ExitError
}

// backgroundGrace is how long a Background step must keep running to
// count as started: a refusal (nothing paused) comes at once.
const backgroundGrace = 2 * time.Second

// runBackground starts cmd in its own session with its output in a new
// file (Argv.Background) and waits grace for it to fail; still running
// then, it is left to finish, reaped when it does.
func runBackground(cmd *exec.Cmd, grace time.Duration) (Result, error) {
	f, err := os.CreateTemp("", "fstui-step-*")
	if err != nil {
		return Result{ExitCode: -1}, fmt.Errorf("a file for the output: %w", err)
	}
	defer os.Remove(f.Name()) //nolint:errcheck // a private temporary file; nothing to do if it stays
	defer f.Close()           //nolint:errcheck // read below
	cmd.Stdout, cmd.Stderr = f, f
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return Result{ExitCode: -1}, fmt.Errorf("starting %s: %w", cmd.Path, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var runErr error
	select {
	case runErr = <-done:
	case <-time.After(grace):
	}
	out := make([]byte, maxMutateOutput)
	n, _ := f.ReadAt(out, 0)                                     // short or empty output reads as what there is
	return Result{Stderr: termtext.New(string(out[:n]))}, runErr // the caller reads its *exec.ExitError
}
