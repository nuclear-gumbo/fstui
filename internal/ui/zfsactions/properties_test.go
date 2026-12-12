// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package zfsactions

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/actions"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/name"
	"github.com/nuclear-gumbo/fstui/internal/zfs/plan"
)

// propReader answers the reads the properties window and the property
// plans make; anything else is not expected (the embedded nil panics).
type propReader struct {
	plan.Reader
	props map[string]zfs.Property
}

func (r propReader) DatasetProperties(_ context.Context, ds name.Dataset) (zfs.Dataset, error) {
	return zfs.Dataset{Name: ds.String(), Properties: r.props}, nil
}

func (r propReader) Get(_ context.Context, names, props []string) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	for _, n := range names {
		out[n] = map[string]string{}
		for _, p := range props {
			out[n][p] = r.props[p].Text.Raw()
		}
	}
	return out, nil
}

func (r propReader) Identify(_ context.Context, names []string) (map[string]zfs.Identity, error) {
	out := map[string]zfs.Identity{}
	for _, n := range names {
		out[n] = zfs.Identity{GUID: "1", CreateTXG: "1"}
	}
	return out, nil
}

func local(v string) zfs.Property {
	return zfs.Property{Text: termtext.New(v), Source: zfs.Source{Kind: zfs.SourceLocal}}
}

// propsWindow opens the window over a dataset with a few properties and
// returns it read, with the plan the confirmation was given, if any.
func propsWindow(t *testing.T, perms map[string]bool) (*Properties, **mutate.Plan) {
	t.Helper()
	r := propReader{props: map[string]zfs.Property{
		"atime":       local("on"),
		"compression": {Text: termtext.New("lz4"), Source: zfs.Source{Kind: zfs.SourceInherited}},
		"quota":       local("536870912000"),
		"backup:keep": local("yes"),
	}}
	var got *mutate.Plan
	confirm := func(p *mutate.Plan, _ actions.Rebuild) ui.Modal { got = p; return nil }
	w, cmd := NewProperties(plan.Builder{R: r}, "tank/a", confirm, perms)
	w.Update(cmd())
	return w, &got
}

func renderProps(w *Properties) string {
	d := ui.Display{Palette: theme.Resolve(theme.Theme{}, true, colorprofile.ASCII, nil)}
	return ansi.Strip(w.Render(d, 100, 30))
}

func pressProp(w *Properties, k string) tea.Cmd {
	msg := tea.KeyPressMsg{Code: rune(k[0]), Text: k}
	if k == "enter" {
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	}
	_, cmd := w.Update(msg)
	return cmd
}

// The window lists the properties with their values in readable units
// and where each comes from, user properties last.
func TestPropertiesList(t *testing.T) {
	w, _ := propsWindow(t, nil)
	out := renderProps(w)
	for _, want := range []string{"atime", "set here", "compression", "lz4", "from", "quota", "500 GiB", "backup:keep", "yes"} {
		if !strings.Contains(out, want) {
			t.Errorf("Missing %q in\n%s", want, out)
		}
	}
	if strings.Index(out, "backup:keep") < strings.Index(out, "quota") {
		t.Error("user properties are not last")
	}
}

// A property with fixed values opens a list; choosing one plans it.
func TestPropertiesChoice(t *testing.T) {
	w, got := propsWindow(t, nil)
	pressProp(w, "enter") // atime, the first row
	if w.choice == nil || !strings.Contains(renderProps(w), "(now)") {
		t.Fatalf("no list of values:\n%s", renderProps(w))
	}
	pressProp(w, "j") // on -> off
	cmd := pressProp(w, "enter")
	w.Update(cmd())
	if *got == nil || (*got).Steps[0].String() != "zfs set -- atime=off tank/a" {
		t.Fatalf("plan %+v", *got)
	}
}

// A size opens a form filled with the value as it is typed; i on an
// inherited value says there is nothing to inherit.
func TestPropertiesFormAndInherit(t *testing.T) {
	w, _ := propsWindow(t, nil)
	pressProp(w, "j") // compression
	pressProp(w, "i")
	if !strings.Contains(w.note, "not set on tank/a; nothing to inherit") {
		t.Errorf("note %q", w.note)
	}
	pressProp(w, "j") // quota
	m, _ := w.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	f, ok := m.(*actions.Form)
	if !ok || !strings.Contains(render(f), "500G") {
		t.Fatalf("form %T:\n%s", m, render(m))
	}
}

// Without the delegated permission, a property says so instead of
// opening.
func TestPropertiesNeedPermission(t *testing.T) {
	w, _ := propsWindow(t, map[string]bool{"quota": true})
	pressProp(w, "enter") // atime
	if w.choice != nil || !strings.Contains(w.note, "needs root or delegated atime") {
		t.Errorf("choice %v, note %q", w.choice, w.note)
	}
}

// noRun is a Runner that never runs: the tests close the window.
type noRun struct{}

func (noRun) CurrentMode() execute.Mode      { return execute.Write }
func (noRun) Confirmable(*mutate.Plan) error { return nil }
func (noRun) Run(context.Context, *mutate.Plan) (execute.Report, error) {
	return execute.Report{}, nil
}

// Closing the confirmation or the form returns to the window, read anew
// and on the same property.
func TestPropertiesComeBack(t *testing.T) {
	w, _ := propsWindow(t, nil)
	w.confirm = func(p *mutate.Plan, rb actions.Rebuild) ui.Modal { return actions.NewConfirm(p, noRun{}, rb, time.Now) }
	pressProp(w, "enter") // atime: the list of values
	pressProp(w, "j")
	m, _ := w.Update(cmd2msg(pressProp(w, "enter")))
	c, ok := m.(*actions.Confirm)
	if !ok {
		t.Fatalf("not a confirmation: %T", m)
	}
	back, read := c.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	if back != w || read == nil {
		t.Fatalf("closing the confirmation went to %T", back)
	}
	for _, msg := range runAll(read) {
		w.Update(msg)
	}
	if w.loading || w.rows[w.cursor].name != "atime" {
		t.Errorf("after coming back: loading %v, on %s", w.loading, w.rows[w.cursor].name)
	}
	pressProp(w, "j")
	pressProp(w, "j") // quota: a form
	f, _ := w.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if back, _ := f.Update(tea.KeyPressMsg{Code: tea.KeyEscape}); back != w {
		t.Errorf("esc in the form went to %T", back)
	}
}

// cmd2msg runs a command for its message.
func cmd2msg(cmd tea.Cmd) tea.Msg { return cmd() }

// runAll runs cmd and the commands of any batch, for their messages.
func runAll(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch m := cmd().(type) {
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range m {
			out = append(out, runAll(c)...)
		}
		return out
	case nil:
		return nil
	default:
		return []tea.Msg{m}
	}
}
