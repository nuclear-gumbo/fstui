// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package actions

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/ui"
)

// clickOn clicks the first place m draws text, in the coordinates a modal
// gets clicks in (inside its frame); it fails the test if text is not
// drawn.
func clickOn(t *testing.T, m ui.Modal, text string) ui.Modal {
	t.Helper()
	m, _ = clickCmd(t, m, text)
	return m
}

func clickCmd(t *testing.T, m ui.Modal, text string) (ui.Modal, func() any) {
	t.Helper()
	for y, l := range strings.Split(render(m), "\n") {
		if i := strings.Index(l, text); i >= 0 {
			next, cmd := m.Update(ui.ClickMsg{X: ansi.StringWidth(l[:i]) - 1, Y: y - 1})
			if cmd == nil {
				return next, nil
			}
			return next, func() any { return cmd() }
		}
	}
	t.Fatalf("%q not drawn:\n%s", text, render(m))
	return m, nil
}

// In the medium tier a click on the verb moves the focus there and a
// second presses it: two steps, as with y and enter, and none in the
// grace period. Cancel cancels.
func TestMediumTierTakesTwoClicks(t *testing.T) {
	r, c := &fakeRunner{mode: execute.Write}, &clock{t: time.Unix(0, 0)}
	var m ui.Modal = NewConfirm(testPlan(mutate.Unmount, "tank/a"), r, nil, c.now)
	m = clickOn(t, m, " do ")
	m = clickOn(t, m, " do ")
	if r.runs != 0 {
		t.Fatal("ran from clicks in the grace period")
	}
	c.wait(2 * time.Second)
	m = clickOn(t, m, " do ")
	if r.runs != 0 || m == nil {
		t.Fatal("one click after the grace period ran it")
	}
	m, cmd := clickCmd(t, m, " do ")
	if cmd == nil {
		t.Fatal("the second click did not press the button")
	}
	m.Update(cmd())
	if r.runs != 1 {
		t.Fatalf("runs = %d", r.runs)
	}

	r2 := &fakeRunner{mode: execute.Write}
	m = NewConfirm(testPlan(mutate.Unmount, "tank/a"), r2, nil, c.now)
	c.wait(2 * time.Second)
	if m = clickOn(t, m, " Cancel "); m != nil || r2.runs != 0 {
		t.Fatalf("Cancel: modal %v, runs %d", m, r2.runs)
	}
}

// In the low tier a click on the verb proceeds, as y does.
func TestLowTierOneClick(t *testing.T) {
	r, c := &fakeRunner{mode: execute.Write}, &clock{t: time.Unix(0, 0)}
	var m ui.Modal = NewConfirm(testPlan(mutate.SnapshotCreate, "tank/a"), r, nil, c.now)
	c.wait(2 * time.Second)
	m, cmd := clickCmd(t, m, " do ")
	if cmd == nil {
		t.Fatal("the click did not proceed")
	}
	m.Update(cmd())
	if r.runs != 1 {
		t.Fatalf("runs = %d", r.runs)
	}
}

// The high tier asks for the name typed: no click runs it, and the hint
// closes it.
func TestHighTierIgnoresClicks(t *testing.T) {
	r, c := &fakeRunner{mode: execute.Write}, &clock{t: time.Unix(0, 0)}
	var m ui.Modal = NewConfirm(testPlan(mutate.DatasetDestroy, "tank/a"), r, nil, c.now)
	c.wait(2 * time.Second)
	lines := strings.Split(render(m), "\n")
	for y := range lines {
		for x := 0; x < 100; x += 3 {
			if text := lines[y]; strings.Contains(text, "esc cancels") {
				continue
			}
			m, _ = m.Update(ui.ClickMsg{X: x, Y: y - 1})
		}
	}
	if r.runs != 0 || m == nil {
		t.Fatalf("clicks: runs %d, modal %v", r.runs, m)
	}
	if m = clickOn(t, m, "esc cancels"); m != nil {
		t.Error("esc cancels did not close it")
	}
}

// A form's buttons: See What It Does builds the plan, Cancel closes; a
// click focuses a field and switches a switch it has focused.
func TestFormButtons(t *testing.T) {
	built := 0
	build := func(context.Context, map[string]string) (*mutate.Plan, error) {
		built++
		return testPlan(mutate.SnapshotCreate, "tank/a"), nil
	}
	fields := []Field{{Name: "name", Label: "Name", Default: "x"}, {Name: "r", Label: "Recursive", Default: "false", Switch: true}}
	f := NewForm("Create", fields, build, func(*mutate.Plan, Rebuild) ui.Modal { return nil })
	m := clickOn(t, f, "Recursive")
	m = clickOn(t, m, "Recursive")
	if !strings.Contains(render(m), "Recursive: [x]") {
		t.Fatalf("the switch was not switched:\n%s", render(m))
	}
	_, cmd := clickCmd(t, m, "See What It Does")
	if cmd == nil {
		t.Fatal("See What It Does did nothing")
	}
	cmd()
	if built != 1 {
		t.Fatalf("built %d", built)
	}
	if m = clickOn(t, NewForm("Create", fields, build, nil), " Cancel "); m != nil {
		t.Error("Cancel left the form open")
	}
}

// A menu: a click selects an offer, a second chooses it.
func TestMenuClicks(t *testing.T) {
	chose := ""
	offers := []Offer{
		{Key: "s", Name: "Create Snapshot", Build: func(context.Context, map[string]string) (*mutate.Plan, error) {
			chose = "s"
			return testPlan(mutate.SnapshotCreate, "tank/a"), nil
		}},
		{Key: "D", Name: "Destroy", Build: func(context.Context, map[string]string) (*mutate.Plan, error) {
			chose = "D"
			return testPlan(mutate.DatasetDestroy, "tank/a"), nil
		}},
	}
	m, _ := NewMenu("tank/a", offers, func(*mutate.Plan, Rebuild) ui.Modal { return nil }, nil)
	var modal ui.Modal = m
	modal = clickOn(t, modal, "Destroy")
	if chose != "" || modal == nil {
		t.Fatal("one click chose")
	}
	modal, cmd := clickCmd(t, modal, "Destroy")
	if cmd != nil {
		modal.Update(cmd())
	}
	if chose != "D" {
		t.Fatalf("chose %q", chose)
	}
	fresh, _ := NewMenu("tank/a", offers, nil, nil)
	if d, ok := ui.Modal(fresh).(ui.Dismissible); !ok || !d.Dismissible() {
		t.Error("a menu is not closed by a click outside")
	}
}
