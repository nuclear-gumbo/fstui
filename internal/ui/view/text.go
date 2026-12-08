// SPDX-License-Identifier: GPL-3.0-or-later

package view

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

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
