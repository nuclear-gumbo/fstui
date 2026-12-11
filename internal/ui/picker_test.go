// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// A picker starts on the current value; the wheel and a click select,
// and enter or a second click chooses.
func TestPicker(t *testing.T) {
	type chosen struct{ v string }
	opts := []PickOption{{Label: "None"}, {Label: "~/.ssh/a", Value: "~/.ssh/a"}, {Label: "~/.ssh/b", Value: "~/.ssh/b"}}
	p := NewPicker("Key File", opts, "~/.ssh/b", func(o PickOption) tea.Msg { return chosen{o.Value} })
	if p.cursor != 2 {
		t.Fatalf("cursor %d, want the current value", p.cursor)
	}
	p.Render(asciiDisplay(false), 60, 10)
	p.Update(ScrollMsg{Delta: -1})
	if p.cursor != 1 {
		t.Errorf("wheel: cursor %d", p.cursor)
	}
	if m, cmd := p.Update(ClickMsg{Y: 0}); m == nil || cmd != nil || p.cursor != 0 {
		t.Fatalf("a click on another option: %v %v cursor %d", m, cmd, p.cursor)
	}
	m, cmd := p.Update(ClickMsg{Y: 0})
	if m != nil || cmd == nil || cmd() != (chosen{""}) {
		t.Fatalf("a second click: %v", m)
	}
	p = NewPicker("Key File", opts, "", func(o PickOption) tea.Msg { return chosen{o.Value} })
	p.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if m, cmd := p.Update(tea.KeyPressMsg{Code: tea.KeyEnter}); m != nil || cmd() != (chosen{"~/.ssh/a"}) {
		t.Fatal("enter did not choose")
	}
	if m, _ := p.Update(tea.KeyPressMsg{Code: tea.KeyEscape}); m != nil {
		t.Error("esc left the picker open")
	}
}
