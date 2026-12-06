// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package mutate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/nuclear-gumbo/fstui/internal/execute"
)

// ErrReadOnly is returned when a confirmation is asked for in read-only
// mode: the first of the two mode checks.
var ErrReadOnly = errors.New("fstui is read-only. To make this change, press esc, then W")

// StateChangedError is returned when the re-check finds the system no
// longer matches the preview; nothing has run.
type StateChangedError struct {
	Changes []string
	Since   string // "you looked" unless set, e.g. "the plan was saved"
}

func (e *StateChangedError) Error() string {
	since := e.Since
	if since == "" {
		since = "you looked"
	}
	return "Something changed since " + since + ", so nothing was done: " + strings.Join(e.Changes, "; ")
}

// Pipeline runs confirmed plans.
type Pipeline struct {
	Mode    *execute.Switch
	Mutator *execute.Mutator
	// Peers reaches the receiving host of a plan with ReceiveHost, for
	// as long as its streams run; nil in a build that reaches no hosts.
	Peers func(ctx context.Context, host string) (Peer, error)
}

// Peer is the receiving host of a transfer while it runs: changes there
// go through Mutator, under that host's lock until Release.
type Peer struct {
	Mutator *execute.Mutator
	Release func()
}

// CurrentMode returns the session's mode.
func (pl *Pipeline) CurrentMode() execute.Mode { return pl.Mode.Get() }

// Confirmable reports whether p may be put to the user for confirmation:
// not in read-only mode, and not blocked.
func (pl *Pipeline) Confirmable(p *Plan) error {
	// What makes the change impossible comes first: switching to write
	// mode would not help.
	if len(p.Blocked) > 0 {
		return fmt.Errorf("blocked: %s", strings.Join(p.Blocked, "; "))
	}
	if p.ReceiveHost != "" && pl.Peers == nil {
		return errors.New("blocked: this fstui does not reach other hosts")
	}
	switch pl.Mode.Get() {
	case execute.ReadOnly:
		return ErrReadOnly
	case execute.Write:
		// Checked before anything runs: a plan whose later step needs a
		// missing tool would otherwise stop halfway. A dry run runs
		// nothing and needs none.
		if missing := pl.Mutator.Unresolved(append(slices.Clone(p.Steps), p.after()...)); len(missing) > 0 {
			names := make([]string, len(missing))
			for i, t := range missing {
				names[i] = string(t)
			}
			return fmt.Errorf("blocked: needs %s, which fstui did not find in /usr/sbin, /usr/bin, /sbin or /bin owned by root", strings.Join(names, ", "))
		}
	case execute.DryRun:
	}
	return nil
}

// Run re-checks p and runs its steps. It returns a StateChangedError,
// with nothing run, if the state differs from p.Baseline. Stdin is
// zeroed before Run returns, whatever happened.
func (pl *Pipeline) Run(ctx context.Context, p *Plan) (execute.Report, error) {
	defer clear(p.Stdin)
	if err := pl.Confirmable(p); err != nil {
		return execute.Report{NotRun: p.Steps}, err
	}
	if p.Recheck != nil {
		now, err := p.Recheck(ctx)
		if err != nil {
			return execute.Report{NotRun: p.Steps}, fmt.Errorf("checking the state before running: %w; nothing was run", err)
		}
		if d := p.Baseline.Diff(now); len(d) > 0 {
			return execute.Report{NotRun: p.Steps}, &StateChangedError{Changes: d}
		}
	}
	ref := execute.PlanRef{ID: p.ID, Op: p.Op.String(), SHA256: p.SavedSHA256}
	rep := pl.Mutator.Mutate(ref, p.Steps, p.Stdin)
	if rep.Err != nil || len(p.Streams) == 0 {
		if rep.Err != nil {
			rep.NotRun = append(rep.NotRun, p.after()...)
		}
		return rep, rep.Err
	}
	return pl.streams(ctx, ref, p, rep)
}

// streams runs p's streams one after the other, then p.After. Cancelling
// ctx stops the stream running (execute.ErrStopped): the one change that
// can be cut short, since the receiving side keeps what it received.
func (pl *Pipeline) streams(ctx context.Context, ref execute.PlanRef, p *Plan, rep execute.Report) (execute.Report, error) {
	prog := p.Progress
	if prog == nil {
		prog = new(Progress)
	}
	recv := pl.Mutator
	if p.ReceiveHost != "" && pl.Mode.Get() != execute.DryRun {
		peer, err := pl.Peers(ctx, p.ReceiveHost)
		if err != nil {
			rep.NotRun = append(rep.NotRun, p.after()...)
			rep.Err = fmt.Errorf("%s: %w; the holds stay, nothing was sent", p.ReceiveHost, err)
			return rep, rep.Err
		}
		defer peer.Release()
		recv = peer.Mutator
	}
	step := len(p.Steps) + 1
	for i, s := range p.Streams {
		prog.Stream.Store(int32(i))
		prog.Moved.Store(0)
		pr := recv.Pipe(ref, step, pl.Mutator, s.Send, s.Receive, &prog.Moved, ctx.Done())
		step += 2
		prog.Done.Add(pr.Bytes)
		rep.DryRun = rep.DryRun || pr.DryRun
		if pr.NotRun {
			rep.NotRun = append(rep.NotRun, p.streamArgv(i)...)
			rep.NotRun = append(rep.NotRun, p.After...)
			rep.Err = pr.Err
			return rep, rep.Err
		}
		send, recv := pr.Send, pr.Receive
		if pr.Err != nil {
			rep.Ran = append(rep.Ran, send)
			rep.Failed = &recv
			rep.NotRun = append(rep.NotRun, p.streamArgv(i+1)...)
			rep.NotRun = append(rep.NotRun, p.After...)
			rep.Err = pr.Err
			return rep, rep.Err
		}
		rep.Ran = append(rep.Ran, send, recv)
	}
	after := pl.Mutator.MutateFrom(ref, step, p.After, nil)
	rep.Ran = append(rep.Ran, after.Ran...)
	rep.Failed, rep.NotRun, rep.Err = after.Failed, after.NotRun, after.Err
	return rep, rep.Err
}

// streamArgv lists the commands of the streams from i on.
func (p *Plan) streamArgv(i int) []execute.Argv {
	var out []execute.Argv
	for _, s := range p.Streams[min(i, len(p.Streams)):] {
		out = append(out, s.Send, s.Receive)
	}
	return out
}

// after is everything after Steps: the streams and After.
func (p *Plan) after() []execute.Argv { return append(p.streamArgv(0), p.After...) }
