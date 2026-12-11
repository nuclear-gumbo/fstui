// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package actions

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui"
)

// Message is a modal that only says something; esc or enter closes it.
type Message struct {
	title, text string
	closeLine   int // the line saying how it closes, which a click closes it on
}

// NewMessage returns a message modal.
func NewMessage(title, text string) *Message { return &Message{title: title, text: text} }

// Busy implements ui.Modal.
func (m *Message) Busy() bool { return false }

// Keys implements ui.Modal.
func (m *Message) Keys() []key.Binding { return []key.Binding{keyEscClose} }

var keyEscClose = key.NewBinding(key.WithKeys("esc", "enter"), key.WithHelp("esc", "close"))

// Dismissible implements ui.Dismissible.
func (m *Message) Dismissible() bool { return true }

// Update implements ui.Modal.
func (m *Message) Update(msg tea.Msg) (ui.Modal, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if key.Matches(msg, keyEscClose) {
			return nil, nil
		}
	case ui.ClickMsg:
		if msg.Y == m.closeLine {
			return nil, nil
		}
	}
	return m, nil
}

// Render implements ui.Modal.
func (m *Message) Render(d ui.Display, width, height int) string {
	w := min(width, MaxModalWidth/2+10)
	iw, _ := ui.Inner(w, height)
	lines := strings.Split(ansi.Wrap(m.text, iw, " "), "\n")
	lines = append(lines, "", d.Palette.Style(theme.Muted).Render("esc closes"))
	m.closeLine = len(lines) - 1
	return ui.Panel{Title: m.title, Focused: true}.Render(d, strings.Join(lines, "\n"), w, min(height, len(lines)+2))
}
