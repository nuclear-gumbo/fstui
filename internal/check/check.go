// SPDX-License-Identifier: GPL-3.0-or-later

// Package check is fstui check: one look at every pool and Btrfs
// filesystem, and the problems it finds, for cron mail, a systemd unit
// or a monitoring system to act on (docs/check.md). It changes nothing
// and sends nothing.
package check

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/events"
	"github.com/nuclear-gumbo/fstui/internal/problem"
)

// Source is a storage backend as fstui check sees it: the measures the
// rules compare, and the kernel's events. need names the metrics the
// rules use, so a costly one (I/O waits) is read only when asked.
type Source interface {
	Measures(ctx context.Context, now time.Time, need map[string]bool) ([]problem.Measure, error)
	Events(ctx context.Context) ([]events.Event, int, error)
}

// Run is one fstui check of one machine.
type Run struct {
	Source   Source
	Config   config.Config
	StateDir string // where the last kernel event seen is kept
	// Keep saves what this run found, for the next to compare with
	// (--new); without it the state is read and left as it was, so a
	// check run by hand hides nothing from a scheduled one.
	Keep bool
	Host string
	Boot string // the kernel's boot ID: event IDs start again after a reboot
	ZED  ZED
	Now  func() time.Time
}

// Result is what a run found.
type Result struct {
	Host     string
	Problems []problem.Problem // the kernel events after the rest
	// Unread is set when the pools or filesystems could not be read at all.
	Unread bool
	// EventsNote says why no kernel events were looked at, if so.
	EventsNote string
	// Was are the problems open at the last run, by key; kernel events
	// are never open, being told once.
	Was      map[string]Open
	StateErr error
}

// New are the problems not open at the last run, or open then in
// another state; kernel events are always new.
func (res Result) New() []problem.Problem {
	var out []problem.Problem
	for _, p := range res.Problems {
		if was, ok := res.Was[p.Key]; !ok || was.State != p.State || isEvent(p) {
			out = append(out, p)
		}
	}
	return out
}

// Cleared are the texts of the problems open at the last run and gone
// now, in key order.
func (res Result) Cleared() []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(res.Was)) {
		if !slices.ContainsFunc(res.Problems, func(p problem.Problem) bool { return p.Key == k }) {
			out = append(out, res.Was[k].Text)
		}
	}
	return out
}

// isEvent reports whether p is a kernel event, reported once.
func isEvent(p problem.Problem) bool { return strings.HasPrefix(p.Key, "event:") }

// Once looks at every pool and filesystem.
func (r Run) Once(ctx context.Context) Result {
	res := Result{Host: r.Host}
	state, err := LoadState(r.StateDir)
	res.StateErr = err
	rs := rules(r.Config.Thresholds)
	evs, lastEvent, note := r.newEvents(ctx, state)
	res.EventsNote = note
	ms, err := r.Source.Measures(ctx, r.Now(), needed(rs))
	if err != nil {
		res.Unread = true
		res.Problems = append(res.Problems, problem.Problem{
			Key: "check:read", State: "failed", Severity: problem.Error,
			Text: "fstui check could not read the pools: " + firstLine(err),
		})
	}
	res.Problems = append(res.Problems, evaluate(rs, ms, evs, r.Boot)...)
	res.Was = state.Open
	next := State{Version: stateVersion, Boot: r.Boot, LastEvent: lastEvent, Open: map[string]Open{}}
	for _, p := range res.Problems {
		if !isEvent(p) {
			next.Open[p.Key] = Open{State: p.State, Text: p.Text}
		}
	}
	if !r.Keep {
		return res
	}
	if err := next.Save(r.StateDir); err != nil {
		res.StateErr = errors.Join(res.StateErr, err)
	}
	return res
}

// Worst is the most severe problem found; problem.Info with none.
func (res Result) Worst() problem.Severity {
	worst := problem.Info
	for _, p := range res.Problems {
		worst = max(worst, p.Severity)
	}
	return worst
}

// newEvents are the kernel events at error severity after the last one
// seen. The first run, or the first after a reboot with no state,
// returns none: the kernel keeps older events, and reporting them would
// replay history.
func (r Run) newEvents(ctx context.Context, state State) (out []events.Event, last uint64, note string) {
	last = state.LastEvent
	if state.Boot != r.Boot {
		last = 0
	}
	evs, _, err := r.Source.Events(ctx)
	if err != nil {
		return nil, last, "kernel events could not be read: " + firstLine(err)
	}
	first := state.Boot == ""
	if ring := newestID(evs); len(evs) > 0 && last > ring {
		// Event IDs only grow within a boot and the kernel keeps the
		// newest events, so a last ID beyond them was never the kernel's:
		// start again from the newest, or no event would be reported
		// until the next boot.
		return nil, ring, "the last kernel event recorded was newer than any the kernel holds; starting again from the newest"
	}
	newest := last
	for _, e := range evs {
		if !first && e.ID > last && e.Severity >= events.Error {
			out = append(out, e)
		}
		newest = max(newest, e.ID)
	}
	switch {
	case first && r.Keep:
		return nil, newest, "first run: kernel events from before it are not reported"
	case first:
		return nil, newest, "kernel events are reported after fstui check --new has run once"
	}
	return out, newest, ""
}

func newestID(evs []events.Event) uint64 {
	var n uint64
	for _, e := range evs {
		n = max(n, e.ID)
	}
	return n
}

func firstLine(err error) string {
	l, _, _ := strings.Cut(strings.TrimSpace(err.Error()), "\n")
	return l
}
