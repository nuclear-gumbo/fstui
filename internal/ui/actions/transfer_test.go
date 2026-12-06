// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package actions

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/ui"
)

// streamRunner copies a stream until its context is cancelled.
type streamRunner struct{ fakeRunner }

func (r *streamRunner) Run(ctx context.Context, p *mutate.Plan) (execute.Report, error) {
	p.Progress.Moved.Store(512 << 20)
	<-ctx.Done()
	return execute.Report{}, execute.ErrStopped
}

func transferConfirm() (*mutate.Plan, *clock) {
	p := testPlan(mutate.Transfer, "tank/b")
	p.Streams = []mutate.Stream{{
		Send:     execute.Argv{Tool: execute.ZFS, Options: []string{"send"}, Operands: []string{"tank/a@1"}},
		Receive:  execute.Argv{Tool: execute.ZFS, Options: []string{"receive", "-u", "-s"}, Operands: []string{"tank/b"}},
		Estimate: 2 << 30,
	}}
	p.Progress = new(mutate.Progress)
	return p, &clock{t: time.Unix(1700000000, 0)}
}

// While its streams run, the window shows how far they are and s stops
// them; the result says what was kept.
func TestConfirmStopsATransfer(t *testing.T) {
	p, clk := transferConfirm()
	run := &streamRunner{fakeRunner{mode: execute.Write}}
	m := ui.Modal(NewConfirm(p, run, nil, clk.now))
	clk.wait(graceQuiet)
	m, cmd := press(t, m, "y", "enter")
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) != 2 {
		t.Fatalf("starting gives %T", cmd())
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- batch[0]() }()
	for p.Progress.Moved.Load() == 0 { // the run has started copying
		time.Sleep(time.Millisecond)
	}
	clk.wait(4 * time.Second)
	if !strings.Contains(render(m), "zfs send -- tank/a@1 | zfs receive -u -s -- tank/b") {
		t.Errorf("the stream is not among the commands:\n%s", render(m))
	}
	if !m.Busy() || !strings.Contains(render(m), "Stream 1 of 1: 512 MiB of about 2.0 GiB") || !strings.Contains(render(m), "s stops it") {
		t.Fatalf("running:\n%s", render(m))
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if !strings.Contains(render(m), "Stopping") {
		t.Errorf("stopping:\n%s", render(m))
	}
	select {
	case msg := <-done:
		m, _ = m.Update(msg)
	case <-time.After(10 * time.Second):
		t.Fatal("s did not stop the run")
	}
	if m.Busy() || !strings.Contains(render(m), "Stopped. What arrived is kept") {
		t.Errorf("finished:\n%s", render(m))
	}
}

// Without streams nothing can be stopped: s does nothing while it runs.
func TestConfirmCannotStopAPlainChange(t *testing.T) {
	clk := &clock{t: time.Unix(1700000000, 0)}
	m := ui.Modal(NewConfirm(testPlan(mutate.Rollback, "tank/a@1"), &fakeRunner{mode: execute.Write}, nil, clk.now))
	clk.wait(graceQuiet)
	m, _ = press(t, m, "y", "enter", "s")
	if !strings.Contains(render(m), "cannot be stopped part way") || len(m.Keys()) != 0 && m.Keys()[0].Help().Key == "s" {
		t.Errorf("%s", render(m))
	}
}
