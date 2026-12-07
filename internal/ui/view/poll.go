// SPDX-License-Identifier: GPL-3.0-or-later

// Package view holds what the backends' views share: a poller that keeps
// a reading fresh, and the cursor of a flat list. It knows no backend.
package view

import (
	"context"
	"errors"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/execute"

	tea "charm.land/bubbletea/v2"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// maxBackoff caps the retry delay after failures at this many intervals.
const maxBackoff = 10

// A listing (slow set) may take limits.list_timeout to read: zfs list
// takes about half a second per thousand snapshots. After a read of d, the
// next waits at least limits.slow_read_factor × d, so fstui keeps zfs busy
// a fraction of the time at most.

// Poller keeps one source fresh: at most one read in flight,
// the next one scheduled only when it completes, the interval doubled per
// consecutive failure up to maxBackoff, and the last good data kept while
// reads fail. T must be a type no other poller uses: results reach every
// screen and are told apart by their type.
type Poller[T any] struct {
	Read     func(context.Context) (T, error)
	Interval time.Duration
	Now      func() time.Time
	// Accept, if set, drops results that are not for this poller's
	// subject: a read started for a dataset the user has since left. Read
	// functions used with it name their subject in T even when they fail.
	Accept func(T) bool
	// Slow marks a listing whose read time grows with the number of
	// datasets or snapshots; it gets longReads instead of the default.
	Slow bool
	// Limits are limits.list_timeout and slow_read_factor, read when they
	// are used so a saved change applies; nil uses the defaults.
	Limits *config.Limits

	Data     T
	Loaded   time.Time // zero until a read succeeds
	LastErr  termtext.Text
	failures int
	inFlight bool
	took     time.Duration // the last read's duration
	timer    int           // numbers the scheduled poll, so refresh supersedes it
}

type (
	polled[T any] struct {
		data T
		err  error
		at   time.Time
		took time.Duration
	}
	// Due is the message a poller sends itself when its next read is
	// due; a screen may drop it to read only on Refresh.
	Due[T any] struct{ timer int }
)

// Start begins a read unless one is in flight.
func (p *Poller[T]) Start() tea.Cmd {
	if p.inFlight {
		return nil
	}
	p.inFlight = true
	read, now, slow, limit := p.Read, p.Now, p.Slow, p.lim().ListTimeout
	return func() tea.Msg {
		ctx, cancel := context.Background(), context.CancelFunc(func() {})
		if slow {
			ctx, cancel = context.WithTimeout(ctx, limit)
		}
		defer cancel()
		start := time.Now()
		data, err := read(ctx)
		return polled[T]{data: data, err: err, at: now(), took: time.Since(start)}
	}
}

// Refresh reads now; the pending timer no longer fires. A read in flight is not interrupted.
func (p *Poller[T]) Refresh() tea.Cmd {
	p.timer++
	return p.Start()
}

// Handle consumes this poller's messages. updated reports new data or a
// new error, so the screen can adjust its selection.
func (p *Poller[T]) Handle(msg tea.Msg) (cmd tea.Cmd, updated bool) {
	switch msg := msg.(type) {
	case polled[T]:
		if p.Accept != nil && !p.Accept(msg.data) {
			return nil, false
		}
		p.inFlight, p.took = false, msg.took
		if msg.err != nil {
			p.failures++
			p.LastErr = ErrText(msg.err)
		} else {
			p.failures, p.LastErr = 0, termtext.Text{}
			p.Data, p.Loaded = msg.data, msg.at
		}
		p.timer++
		timer := p.timer
		return tea.Tick(p.delay(), func(time.Time) tea.Msg { return Due[T]{timer: timer} }), true
	case Due[T]:
		if msg.timer == p.timer {
			return p.Start(), false
		}
		return nil, false
	}
	return nil, false
}

// Polled is the message a read of a Poller[T] sends when it ends, for
// tests that feed a screen results.
func Polled[T any](data T, err error, at time.Time) tea.Msg {
	return polled[T]{data: data, err: err, at: at}
}

// DueMsg is the message of the read scheduled last, for tests.
func (p *Poller[T]) DueMsg() tea.Msg { return Due[T]{timer: p.timer} }

// Delay is how long the poller waits before its next read.
func (p *Poller[T]) Delay() time.Duration { return p.delay() }

func (p *Poller[T]) delay() time.Duration {
	limit := maxBackoff * p.Interval
	d := p.Interval
	for i := 0; i < p.failures && d < limit; i++ {
		d *= 2
	}
	return max(min(d, limit), time.Duration(p.lim().SlowReadFactor)*p.took)
}

func (p *Poller[T]) lim() config.Limits {
	if p.Limits == nil {
		return config.Default().Limits
	}
	return *p.Limits
}

// ErrText keeps a command's stderr when the read failed with one; it says
// what went wrong in the tool's own words.
func ErrText(err error) termtext.Text {
	var ce *execute.CommandError
	if errors.As(err, &ce) && !ce.Stderr.IsEmpty() {
		return ce.Stderr
	}
	return termtext.New(err.Error())
}
