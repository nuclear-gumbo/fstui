// SPDX-License-Identifier: GPL-3.0-or-later

package check

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/events"
	"github.com/nuclear-gumbo/fstui/internal/problem"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// source is a backend with fixed measures and events.
type source struct {
	ms  []problem.Measure
	evs []events.Event
	err error
}

func (s *source) Measures(context.Context, time.Time, map[string]bool) ([]problem.Measure, error) {
	return s.ms, s.err
}

func (s *source) Events(context.Context) ([]events.Event, int, error) { return s.evs, len(s.evs), nil }

func run(t *testing.T, src Source, dir, boot string) Result {
	t.Helper()
	return Run{Source: src, Config: config.Default(), StateDir: dir, Keep: true, Boot: boot, Now: time.Now}.Once(context.Background())
}

func texts(ps []problem.Problem) string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Severity.String()+" "+p.Text)
	}
	return strings.Join(out, "\n")
}

// The rules use the views' thresholds: what the Pools view warns about,
// fstui check reports, at the same levels.
func TestRulesFollowTheThresholds(t *testing.T) {
	th := config.Default().Thresholds
	th.CapacityWarn, th.CapacityError, th.ScrubOverdueDays = 70, 85, 10
	byName := map[string]rule{}
	for _, r := range rules(th) {
		byName[r.Name] = r
	}
	if c := byName["capacity"]; c.Value != "70" || c.ErrorValue != "85" {
		t.Errorf("capacity %+v", c)
	}
	if s := byName["scrub-overdue"]; s.Value != "10" {
		t.Errorf("scrub-overdue %+v", s)
	}
	for _, name := range []string{"slow-reads", "low-free-space", "device-down"} {
		if _, on := byName[name]; on {
			t.Errorf("%s is on by default", name)
		}
	}
}

// A pool past the warning level is a warning, past the error level an
// error; a state other than ONLINE is named.
func TestProblems(t *testing.T) {
	src := &source{ms: []problem.Measure{
		{Subject: "tank", Numbers: map[string]float64{"capacity": 82}, States: map[string]string{"health": "ONLINE"}},
		{Subject: "full", Numbers: map[string]float64{"capacity": 95}},
		{Subject: "bad", States: map[string]string{"health": "DEGRADED"}, Details: map[string]string{"health": ": 1 device OFFLINE"}},
	}}
	res := run(t, src, t.TempDir(), "b1")
	got := texts(res.Problems)
	for _, want := range []string{"warning tank", "error full", "error bad is DEGRADED: 1 device OFFLINE"} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q:\n%s", want, got)
		}
	}
	if res.Worst() != problem.Error || res.Unread {
		t.Errorf("worst %v, unread %v", res.Worst(), res.Unread)
	}
	if res := run(t, &source{}, t.TempDir(), "b1"); len(res.Problems) != 0 || res.Worst() != problem.Info {
		t.Errorf("nothing wrong: %s", texts(res.Problems))
	}
}

// Pools that cannot be read are a problem of their own, and say so.
func TestUnread(t *testing.T) {
	res := run(t, &source{err: errors.New("zpool: not found\nmore")}, t.TempDir(), "b1")
	if !res.Unread || len(res.Problems) != 1 || !strings.Contains(res.Problems[0].Text, "could not read the pools: zpool: not found") {
		t.Errorf("unread %v: %s", res.Unread, texts(res.Problems))
	}
}

// Kernel events: none on the first run (the kernel's history), then the
// errors after the last one seen; after a reboot the IDs start again.
func TestKernelEvents(t *testing.T) {
	ev := func(id uint64, sev events.Severity) events.Event {
		return events.Event{ID: id, Severity: sev, Source: termtext.New("tank"), Summary: termtext.New("checksum error"), Class: termtext.New("ereport.fs.zfs.checksum")}
	}
	dir := filepath.Join(t.TempDir(), "state") // made private by the first run
	src := &source{evs: []events.Event{ev(1, events.Error)}}
	if res := run(t, src, dir, "b1"); len(res.Problems) != 0 || !strings.Contains(res.EventsNote, "first run") || res.StateErr != nil {
		t.Fatalf("first run: %s; %q; %v", texts(res.Problems), res.EventsNote, res.StateErr)
	}
	src.evs = append(src.evs, ev(2, events.Info), ev(3, events.Error))
	res := run(t, src, dir, "b1")
	if got := texts(res.Problems); len(res.Problems) != 1 || !strings.Contains(got, "tank: checksum error; ereport.fs.zfs.checksum") {
		t.Errorf("second run: %s", got)
	}
	if res := run(t, src, dir, "b1"); len(res.Problems) != 0 {
		t.Errorf("an event reported twice: %s", texts(res.Problems))
	}
	src.evs = []events.Event{ev(1, events.Error)}
	if res := run(t, src, dir, "b2"); len(res.Problems) != 1 {
		t.Errorf("after a reboot: %s", texts(res.Problems))
	}
}

// Every built-in rule's threshold reads in its metric's unit, and its
// text names only placeholders fstui fills.
func TestBuiltinRulesParse(t *testing.T) {
	for _, r := range builtin {
		if _, _, err := threshold(r.Metric, r.Value); err != nil {
			t.Errorf("%s: %v", r.Name, err)
		}
		filled := r.fill(r.Text, "tank", "1", "")
		if strings.Contains(filled, "{") || !slices.ContainsFunc(metrics, func(m metric) bool { return m.Name == r.Metric }) {
			t.Errorf("%s: %q", r.Name, filled)
		}
	}
}

// A last event ID beyond any the kernel holds, as a forged event can
// leave it, is dropped, so later events are reported again.
func TestEventsAfterAnImpossibleLast(t *testing.T) {
	ev := func(id uint64) events.Event {
		return events.Event{ID: id, Severity: events.Error, Source: termtext.New("tank"), Summary: termtext.New("checksum error"), Class: termtext.New("ereport.fs.zfs.checksum")}
	}
	dir := filepath.Join(t.TempDir(), "state")
	src := &source{evs: []events.Event{ev(1)}}
	run(t, src, dir, "b1")
	src.evs = append(src.evs, ev(0xffffffffffffff00))
	run(t, src, dir, "b1")
	src.evs = []events.Event{ev(1), ev(2)}
	if res := run(t, src, dir, "b1"); !strings.Contains(res.EventsNote, "starting from the newest") {
		t.Fatalf("recovery: %q", res.EventsNote)
	}
	src.evs = append(src.evs, ev(3))
	if res := run(t, src, dir, "b1"); len(res.Problems) != 1 {
		t.Errorf("after recovery: %s", texts(res.Problems))
	}
}

// From one run to the next: a problem is new once, again when its state
// changes (a pool going from nearly full to full), and cleared when it
// goes.
func TestNewAndCleared(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	src := &source{ms: []problem.Measure{{Subject: "tank", Numbers: map[string]float64{"capacity": 82}}}}
	if res := run(t, src, dir, "b1"); len(res.New()) != 1 || len(res.Cleared()) != 0 {
		t.Fatalf("first: new %s, cleared %v", texts(res.New()), res.Cleared())
	}
	if res := run(t, src, dir, "b1"); len(res.New()) != 0 {
		t.Errorf("unchanged: new %s", texts(res.New()))
	}
	src.ms[0].Numbers["capacity"] = 95
	if res := run(t, src, dir, "b1"); len(res.New()) != 1 || res.New()[0].Severity != problem.Error {
		t.Errorf("full now: new %s", texts(res.New()))
	}
	src.ms[0].Numbers["capacity"] = 40
	res := run(t, src, dir, "b1")
	if len(res.New()) != 0 || len(res.Cleared()) != 1 || !strings.Contains(res.Cleared()[0], "tank") {
		t.Errorf("cleared: new %s, cleared %v", texts(res.New()), res.Cleared())
	}
}

// A run without Keep (fstui check by hand) reads the state and leaves
// it, so the scheduled --new still reports what it has not seen.
func TestCheckByHandKeepsNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	src := &source{ms: []problem.Measure{{Subject: "tank", Numbers: map[string]float64{"capacity": 82}}}}
	byHand := Run{Source: src, Config: config.Default(), StateDir: dir, Boot: "b1", Now: time.Now}
	if res := byHand.Once(context.Background()); len(res.Problems) != 1 {
		t.Fatalf("by hand: %s", texts(res.Problems))
	}
	if res := run(t, src, dir, "b1"); len(res.New()) != 1 {
		t.Errorf("scheduled after one by hand: new %s", texts(res.New()))
	}
}
