// SPDX-License-Identifier: GPL-3.0-or-later

package view

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/keys"
)

// Cursor is the selection in a flat list: j/k, g/G. I is the row
// selected; First the row drawn at the top by the last render, so a
// click can be mapped to a row.
type Cursor struct{ I, First int }

// ListKeys are the keys Move takes, for a screen's key help.
func ListKeys() []key.Binding {
	return []key.Binding{keys.As(keys.Down, "next"), keys.As(keys.Up, "previous"), keys.Get(keys.First), keys.Get(keys.Last)}
}

// Move handles a navigation key for a list of n rows and reports whether
// it was one.
func (c *Cursor) Move(msg tea.KeyPressMsg, n int) bool {
	switch {
	case key.Matches(msg, keys.As(keys.Down, "next")):
		c.I++
	case key.Matches(msg, keys.As(keys.Up, "previous")):
		c.I--
	case key.Matches(msg, keys.Get(keys.First)):
		c.I = 0
	case key.Matches(msg, keys.Get(keys.Last)):
		c.I = n - 1
	default:
		return false
	}
	c.Clamp(n)
	return true
}

// Clamp keeps the selection within n rows.
func (c *Cursor) Clamp(n int) { c.I = max(min(c.I, n-1), 0) }

// Window returns the rows to draw so the cursor stays visible.
func (c *Cursor) Window(n, rows int) (start, end int) {
	start = max(0, c.I-rows+1)
	c.First = start
	return start, min(start+rows, n)
}

// Mouse moves the selection for the wheel, or to a clicked row; top is
// the screen row of the list's first row. It reports whether msg was a
// mouse message.
func (c *Cursor) Mouse(msg tea.Msg, n, top int) bool {
	switch msg := msg.(type) {
	case ui.ScrollMsg:
		c.I += msg.Delta
	case ui.ClickMsg:
		if row := c.First + msg.Y - top; msg.Y >= top && row < n {
			c.I = row
		}
	default:
		return false
	}
	c.Clamp(n)
	return true
}

// LeftTrunc cuts s to w columns from the left, so the end of a path
// stays: "…/backup/daily".
func LeftTrunc(s string, w int) string {
	if ansi.StringWidth(s) <= w || w < 1 {
		return s
	}
	return "…" + ansi.TruncateLeft(s, ansi.StringWidth(s)-w+1, "")
}

// Pad fills s with spaces to w columns; Lpad does so on the left.
func Pad(s string, w int) string { return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s))) }

// Lpad fills s with spaces on the left to w columns.
func Lpad(s string, w int) string { return strings.Repeat(" ", max(0, w-lipgloss.Width(s))) + s }
