// SPDX-License-Identifier: GPL-3.0-or-later

package view

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui"
)

// Empty is what a view shows with nothing to list: what is absent, as a
// sentence, then, muted, what would make something appear or what to do
// (none when nothing would). Both wrap to width.
func Empty(d ui.Display, width int, absent, next string) string {
	out := ansi.Wrap(absent, max(width, 1), " ")
	if next != "" {
		muted := d.Palette.Style(theme.Muted)
		for _, l := range strings.Split(ansi.Wrap(next, max(width, 1), " "), "\n") {
			out += "\n" + muted.Render(l)
		}
	}
	return out
}
