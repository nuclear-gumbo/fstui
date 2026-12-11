// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui/keys"
)

// PickOption is one line of a Picker: what it shows, the value it
// stands for, and a muted note after it.
type PickOption struct {
	Label, Value, Note string
}

// Picker is a window that lists options to choose one from: enter, or a
// click on the selected one, chooses; done turns the choice into the
// message that carries it back.
type Picker struct {
	title  string
	opts   []PickOption
	cursor int
	done   func(PickOption) tea.Msg
	rows   []int // the option on each line drawn, -1 for none (for clicks)
}

// NewPicker returns a picker with the cursor on the option whose value
// is current, or on the first.
func NewPicker(title string, opts []PickOption, current string, done func(PickOption) tea.Msg) *Picker {
	p := &Picker{title: title, opts: opts, done: done}
	for i, o := range opts {
		if o.Value == current {
			p.cursor = i
		}
	}
	return p
}

// Busy implements Modal.
func (p *Picker) Busy() bool { return false }

// Dismissible implements Dismissible.
func (p *Picker) Dismissible() bool { return true }

// Keys implements Modal.
func (p *Picker) Keys() []key.Binding {
	return []key.Binding{keys.As(keys.Select, "choose"), keys.As(keys.Down, "next"), keys.As(keys.Up, "previous"), keys.As(keys.Back, "cancel")}
}

// Update implements Modal.
func (p *Picker) Update(msg tea.Msg) (Modal, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch {
		case msg.String() == "esc" || key.Matches(msg, keys.Get(keys.Back)):
			return nil, nil
		case key.Matches(msg, keys.Get(keys.Down)):
			p.cursor = min(p.cursor+1, len(p.opts)-1)
		case key.Matches(msg, keys.Get(keys.Up)):
			p.cursor = max(p.cursor-1, 0)
		case key.Matches(msg, keys.Get(keys.Select)):
			return p.choose()
		}
	case ScrollMsg:
		p.cursor = max(min(p.cursor+msg.Delta, len(p.opts)-1), 0)
	case ClickMsg:
		if msg.Y < len(p.rows) && p.rows[msg.Y] >= 0 {
			if i := p.rows[msg.Y]; i != p.cursor {
				p.cursor = i
				return p, nil
			}
			return p.choose()
		}
	}
	return p, nil
}

func (p *Picker) choose() (Modal, tea.Cmd) {
	o := p.opts[p.cursor]
	return nil, func() tea.Msg { return p.done(o) }
}

// Render implements Modal.
func (p *Picker) Render(d Display, width, height int) string {
	w := min(width, maxPickerWidth)
	iw, _ := Inner(w, height)
	muted, accent := d.Palette.Style(theme.Muted), d.Palette.Style(theme.Accent)
	var lines []string
	p.rows = p.rows[:0]
	for i, o := range p.opts {
		mark := "  "
		if i == p.cursor {
			mark = accent.Render(">") + " "
		}
		line := mark + termtext.New(o.Label).Display()
		if o.Note != "" {
			line += "  " + muted.Render(o.Note)
		}
		lines = append(lines, ansi.Truncate(line, iw, ellipsis))
		p.rows = append(p.rows, i)
	}
	return Panel{Title: p.title, Focused: true}.Render(d, strings.Join(lines, "\n"), w, min(height, len(lines)+2))
}

// maxPickerWidth keeps a short list from spreading across a wide screen.
const maxPickerWidth = 80
