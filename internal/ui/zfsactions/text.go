// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package zfsactions

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

func fit(s string, w int) string { return ansi.Truncate(s, w, "…") }

// safe makes untrusted text (names, values, command output) fit to show.
func safe(s string) string { return termtext.New(s).Display() }

// wrapStyled wraps s to width w, styling each line.
func wrapStyled(st lipgloss.Style, s string, w int) []string {
	var out []string
	for _, l := range strings.Split(ansi.Wrap(s, max(w, 1), " ;,"), "\n") {
		out = append(out, st.Render(l))
	}
	return out
}
