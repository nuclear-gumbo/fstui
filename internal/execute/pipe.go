// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package execute

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// ErrStopped is returned by Pipe when the caller stopped it: the sending
// side was ended, and the receiving side kept what it had received if
// it was told to (zfs receive -s).
var ErrStopped = errors.New("stopped before the end of the stream; what arrived is kept where the receiving pool allows it, and sending again resumes it")

// pipeBuffer is how much is copied at a time between the two sides.
const pipeBuffer = 1 << 20

// PipeReport is what Pipe did.
type PipeReport struct {
	Send, Receive StepResult
	// Bytes is how much was copied from send to receive.
	Bytes int64
	// NotRun is set when neither side was started.
	NotRun            bool
	DryRun, Simulated bool
	Stopped           bool
	Err               error
}

// Pipe runs send on from's host and receive on m's host, the output of
// send copied to the input of receive by fstui, so the two hosts need no
// access to each other and no shell is run. moved, if set, counts the
// bytes copied while it runs. A value on stop, or stop closed, ends the
// sending side (ErrStopped): the one way a started change is cut short,
// for a stream the receiving side can resume. Either side ending early
// ends the other. Both are audit steps of plan, numbered step and
// step+1, recorded before they start and after both have ended; nothing
// is retried.
func (m *Mutator) Pipe(plan PlanRef, step int, from *Mutator, send, receive Argv, moved *atomic.Int64, stop <-chan struct{}) PipeReport {
	mode := m.mode.Get()
	if mode == ReadOnly {
		return PipeReport{NotRun: true, Err: ErrReadOnly}
	}
	rep := PipeReport{DryRun: mode == DryRun, Simulated: m.simulate != nil}
	for _, a := range []Argv{send, receive} {
		if err := a.Check(); err != nil {
			rep.NotRun, rep.Err = true, err
			return rep
		}
	}
	sendEv := StepEvent{Host: from.host, Mode: mode, Plan: plan, Step: step, Phase: Attempt, Argv: send}
	recvEv := StepEvent{Host: m.host, Mode: mode, Plan: plan, Step: step + 1, Phase: Attempt, Argv: receive}
	for _, ev := range []StepEvent{sendEv, recvEv} {
		if err := m.audit.Record(ev); err != nil {
			rep.NotRun, rep.Err = true, fmt.Errorf("audit log: %w; nothing was run", err)
			return rep
		}
	}
	var sendErr, recvErr error
	switch {
	case mode == DryRun:
	case m.simulate != nil:
		rep.Send.Result, sendErr = from.simulateStep(send, nil)
		if sendErr == nil {
			rep.Bytes = int64(len(rep.Send.Stdout))
			rep.Receive.Result, recvErr = m.simulate(receive, rep.Send.Stdout)
		}
	default:
		sendErr, recvErr = m.pipe(&rep, from, send, receive, moved, stop)
	}
	rep.Send.Argv, rep.Receive.Argv = send, receive
	sendOut, recvOut := outcome(sendEv, rep.Send.Result), outcome(recvEv, rep.Receive.Result)
	sendOut.Stopped, recvOut.Stopped = rep.Stopped, rep.Stopped
	auditErr := errors.Join(m.audit.Record(sendOut), m.audit.Record(recvOut))
	switch {
	case rep.Stopped:
		rep.Err = ErrStopped
	case recvErr != nil:
		rep.Err = recvErr
	case sendErr != nil:
		rep.Err = sendErr
	case auditErr != nil:
		rep.Err = fmt.Errorf("audit log: %w", auditErr)
	}
	return rep
}

// simulateStep is the simulated sending side; a Mutator without a
// simulation produces no stream.
func (m *Mutator) simulateStep(a Argv, stdin []byte) (Result, error) {
	if m.simulate == nil {
		return Result{}, nil
	}
	return m.simulate(a, stdin)
}

func outcome(ev StepEvent, res Result) StepEvent {
	ev.Phase, ev.ExitCode, ev.Duration, ev.Stderr = Outcome, res.ExitCode, res.Duration, res.Stderr
	return ev
}

// side is one end of a pipe: its process and what it wrote to stderr.
type side struct {
	m      *Mutator
	a      Argv
	cmd    *exec.Cmd
	stderr *limitedBuffer
}

func (m *Mutator) side(a Argv) (*side, error) {
	run, err := m.command(a)
	if err != nil {
		return nil, err
	}
	path, ok := m.tools.Path(run.Tool)
	if !ok {
		return nil, fmt.Errorf("%s: %w", run.Tool, ErrNotResolved)
	}
	// A verified absolute path and an argv vector, no shell, as in
	// start. No context: the pipe ends through stop or either side.
	cmd := exec.Command(path, run.Args()...) //nolint:gosec,noctx // see above
	cmd.Env = envFor(run.Tool)
	cmd.Dir = "/"
	s := &side{m: m, a: a, cmd: cmd, stderr: &limitedBuffer{max: maxMutateOutput}}
	cmd.Stderr = s.stderr
	return s, nil
}

// wait ends the side's process and turns its exit into a result and an
// error, as start does for a step.
func (s *side) wait(started time.Time) (Result, error) {
	err := s.cmd.Wait()
	res := Result{Stderr: termtext.New(s.stderr.String()), Duration: time.Since(started)}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		res.ExitCode = exitErr.ExitCode()
		err = &CommandError{Argv: s.a, ExitCode: res.ExitCode, Stderr: res.Stderr}
	default:
		res.ExitCode = -1
		err = fmt.Errorf("%s: %w", s.a, err)
	}
	if s.m.remote != nil {
		err = s.m.remoteError(s.a, res, err)
	}
	return res, err
}

// pipe starts receive, then send, and copies between them.
func (m *Mutator) pipe(rep *PipeReport, from *Mutator, send, receive Argv, moved *atomic.Int64, stop <-chan struct{}) (sendErr, recvErr error) {
	snd, err := from.side(send)
	if err != nil {
		rep.Send.ExitCode, rep.NotRun = -1, true
		return err, nil
	}
	rcv, err := m.side(receive)
	if err != nil {
		rep.Receive.ExitCode, rep.NotRun = -1, true
		return nil, err
	}
	in, err := rcv.cmd.StdinPipe()
	if err != nil {
		rep.NotRun = true
		return nil, fmt.Errorf("%s: %w", receive, err)
	}
	out, err := snd.cmd.StdoutPipe()
	if err != nil {
		rep.NotRun = true
		return fmt.Errorf("%s: %w", send, err), nil
	}
	started := time.Now()
	if err := rcv.cmd.Start(); err != nil {
		rep.Receive.ExitCode, rep.NotRun = -1, true
		return nil, fmt.Errorf("starting %s: %w", receive, err)
	}
	if err := snd.cmd.Start(); err != nil {
		_ = in.Close()
		rep.Send.ExitCode = -1
		rep.Receive.Result, recvErr = rcv.wait(started)
		return fmt.Errorf("starting %s: %w", send, err), recvErr
	}

	var once sync.Once
	end := func() { once.Do(func() { _ = snd.cmd.Process.Signal(syscall.SIGTERM) }) }
	copied := make(chan struct{})
	var stopped atomic.Bool
	go func() {
		select {
		case <-stop:
			stopped.Store(true)
			end()
		case <-copied:
		}
	}()
	n, copyErr := io.CopyBuffer(counter{w: in, n: moved}, out, make([]byte, pipeBuffer))
	close(copied)
	if copyErr != nil {
		end() // the receiving side is gone: nothing reads the stream
	}
	_ = in.Close()
	rep.Bytes = n
	rep.Send.Result, sendErr = snd.wait(started)
	rep.Receive.Result, recvErr = rcv.wait(started)
	rep.Stopped = stopped.Load()
	return sendErr, recvErr
}

// counter adds what it writes to n.
type counter struct {
	w io.Writer
	n *atomic.Int64
}

func (c counter) Write(p []byte) (int, error) {
	k, err := c.w.Write(p)
	if c.n != nil {
		c.n.Add(int64(k))
	}
	return k, err //nolint:wrapcheck // io.Copy reports it
}
