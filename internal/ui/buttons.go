// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/theme"
)

// Buttons draws a row of buttons, the last one standing out as the one
// enter presses, for a form to take clicks on. It returns the row and,
// for each button, the columns it covers ([from, to)).
func Buttons(d Display, labels ...string) (string, [][2]int) {
	main := d.Palette.Style(theme.Accent).Bold(true).Reverse(true)
	plain := d.Palette.Style(theme.Muted).Reverse(true)
	var b strings.Builder
	spans := make([][2]int, len(labels))
	x := 0
	for i, l := range labels {
		if i > 0 {
			b.WriteString("  ")
			x += 2
		}
		text := " " + l + " "
		w := ansi.StringWidth(text)
		spans[i] = [2]int{x, x + w}
		if i == len(labels)-1 {
			b.WriteString(main.Render(text))
		} else {
			b.WriteString(plain.Render(text))
		}
		x += w
	}
	return b.String(), spans
}

// ButtonAt is the index of the button covering column x, or -1.
func ButtonAt(spans [][2]int, x int) int {
	for i, s := range spans {
		if x >= s[0] && x < s[1] {
			return i
		}
	}
	return -1
}
