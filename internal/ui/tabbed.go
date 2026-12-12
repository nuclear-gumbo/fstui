// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/nuclear-gumbo/fstui/internal/ui/keys"
)

// ShowTabMsg selects the tab named Tab in whichever tabbed view has it:
// how the dashboard opens I/O in the Performance view.
type ShowTabMsg struct{ Tab string }

// Tabbed is one view made of several screens, one per tab. Each screen
// keeps reading while its tab is hidden; only the shown one is told it
// is shown (Activator, Deactivator), and it takes the keys and clicks.
type Tabbed struct {
	number int // the view number it claims; 0 claims none
	name   string
	tabs   []Screen
	active int
	shown  bool
	width  int
}

// NewTabbed returns the view name with a tab for each screen, in order,
// titled with the screen's name.
func NewTabbed(name string, tabs ...Screen) *Tabbed {
	return &Tabbed{name: name, tabs: tabs}
}

// Numbered returns t claiming view number n (Numbered).
func (t *Tabbed) Numbered(n int) *Tabbed {
	t.number = n
	return t
}

// Number implements Numbered.
func (t *Tabbed) Number() int { return t.number }

// Framed implements Framed: the tabs sit on the panel's top edge.
func (t *Tabbed) Framed() bool { return true }

// Name implements Screen.
func (t *Tabbed) Name() string { return t.name }

// Init implements Screen: every tab starts reading.
func (t *Tabbed) Init() tea.Cmd {
	cmds := make([]tea.Cmd, len(t.tabs))
	for i, s := range t.tabs {
		cmds[i] = s.Init()
	}
	return tea.Batch(cmds...)
}

// Keys implements Screen: the shown tab's, then switching tabs.
func (t *Tabbed) Keys() []key.Binding {
	return append(t.tabs[t.active].Keys(), keys.As(keys.Right, "next tab"), keys.As(keys.Left, "previous tab"))
}

// Nested implements Screen.
func (t *Tabbed) Nested() bool { return t.tabs[t.active].Nested() }

// Status implements Screen.
func (t *Tabbed) Status() Status { return t.tabs[t.active].Status() }

// Activate implements Activator.
func (t *Tabbed) Activate() tea.Cmd {
	t.shown = true
	if a, ok := t.tabs[t.active].(Activator); ok {
		return a.Activate()
	}
	return nil
}

// Deactivate implements Deactivator.
func (t *Tabbed) Deactivate() tea.Cmd {
	t.shown = false
	if a, ok := t.tabs[t.active].(Deactivator); ok {
		return a.Deactivate()
	}
	return nil
}

// show makes tab i the shown one.
func (t *Tabbed) show(i int) tea.Cmd {
	if i == t.active || i < 0 || i >= len(t.tabs) {
		return nil
	}
	var cmds []tea.Cmd
	if a, ok := t.tabs[t.active].(Deactivator); ok && t.shown {
		cmds = append(cmds, a.Deactivate())
	}
	t.active = i
	if a, ok := t.tabs[t.active].(Activator); ok && t.shown {
		cmds = append(cmds, a.Activate())
	}
	return tea.Batch(cmds...)
}

// Update implements Screen.
func (t *Tabbed) Update(msg tea.Msg) (Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case ShowTabMsg:
		for i, s := range t.tabs {
			if s.Name() == msg.Tab {
				return t, t.show(i)
			}
		}
		return t, nil
	case tea.KeyPressMsg:
		if !t.tabs[t.active].Nested() {
			switch {
			case key.Matches(msg, keys.Get(keys.Right)):
				return t, t.show((t.active + 1) % len(t.tabs))
			case key.Matches(msg, keys.Get(keys.Left)):
				return t, t.show((t.active + len(t.tabs) - 1) % len(t.tabs))
			}
		}
		return t, t.update(t.active, msg)
	case ClickMsg:
		if msg.Y == 0 {
			return t, t.show(t.panel().TabAt(t.width, msg.X))
		}
		return t, t.update(t.active, ClickMsg{X: msg.X - 1, Y: msg.Y - 1})
	case ScrollMsg:
		return t, t.update(t.active, msg)
	}
	cmds := make([]tea.Cmd, len(t.tabs))
	for i := range t.tabs {
		cmds[i] = t.update(i, msg)
	}
	return t, tea.Batch(cmds...)
}

func (t *Tabbed) update(i int, msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	t.tabs[i], cmd = t.tabs[i].Update(msg)
	return cmd
}

func (t *Tabbed) panel() Panel {
	names := make([]string, len(t.tabs))
	for i, s := range t.tabs {
		names[i] = s.Name()
	}
	return Panel{Title: t.name, Tabs: names, Active: t.active, Focused: true}
}

// Render implements Screen: the shown tab inside a panel with the tabs
// on its top edge.
func (t *Tabbed) Render(d Display, width, height int) string {
	t.width = width
	iw, ih := Inner(width, height)
	return t.panel().Render(d, t.tabs[t.active].Render(d, iw, ih), width, height)
}

// Selection implements Selector for the shown tab.
func (t *Tabbed) Selection() (Target, bool) {
	if s, ok := t.tabs[t.active].(Selector); ok {
		return s.Selection()
	}
	return Target{}, false
}

// Selects implements Selects: whether the shown tab has a selection.
func (t *Tabbed) Selects() bool {
	if s, ok := t.tabs[t.active].(Selects); ok {
		return s.Selects()
	}
	_, ok := t.tabs[t.active].(Selector)
	return ok
}

// NoChangeReason implements Reasoner for the shown tab.
func (t *Tabbed) NoChangeReason() string {
	if r, ok := t.tabs[t.active].(Reasoner); ok {
		return r.NoChangeReason()
	}
	return ""
}

// Typing implements Typing for the shown tab.
func (t *Tabbed) Typing() bool {
	ty, ok := t.tabs[t.active].(Typing)
	return ok && ty.Typing()
}

// Claims implements Claimer for the shown tab.
func (t *Tabbed) Claims(msg tea.KeyPressMsg) bool {
	c, ok := t.tabs[t.active].(Claimer)
	return ok && c.Claims(msg)
}
