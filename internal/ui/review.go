// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui/keys"
)

// savedMsg tells the Config view that config.yaml changed.
type savedMsg struct{}

// fileReview is a new config file, staged in a private temporary file,
// what changes in it and what is wrong with it, awaiting w. Every tab
// of the Config view that writes a file shows one.
type fileReview struct {
	file     string
	staged   string
	data     []byte
	diff     []string
	problems []config.Problem
	choices  reviewChoices
}

// reviewChoices are a review's buttons as drawn, and the key each stands
// for, so a click goes the way that key does.
type reviewChoices struct {
	line  int
	spans [][2]int
	keys  []string
}

// draw adds the buttons as the last line of text: Keep the Old File and
// Write, or Go Back when the change cannot be saved.
func (c *reviewChoices) draw(d Display, text string, canSave bool) string {
	labels, ks := []string{"Go Back"}, []string{"esc"}
	if canSave {
		labels, ks = []string{"Keep the Old File", "Write"}, []string{"esc", keys.Get(keys.Write).Keys()[0]}
	}
	row, spans := Buttons(d, labels...)
	text += "\n\n" + row
	c.line, c.spans, c.keys = lipgloss.Height(text)-1, spans, ks
	return text
}

// clickKey is the key a click at x, y stands for, if it is on a button.
func (c *reviewChoices) clickKey(x, y int) (tea.KeyPressMsg, bool) {
	if y != c.line {
		return tea.KeyPressMsg{}, false
	}
	i := ButtonAt(c.spans, x)
	if i < 0 {
		return tea.KeyPressMsg{}, false
	}
	if c.keys[i] == "esc" {
		return tea.KeyPressMsg{Code: tea.KeyEscape}, true
	}
	r := []rune(c.keys[i])[0]
	return tea.KeyPressMsg{Code: r, Text: c.keys[i]}, true
}

// newFileReview stages next for file, which holds cur now; userFile is
// the user's config.yaml, so next is checked with every file fstui loads.
func newFileReview(userFile, file string, cur, next []byte) (*fileReview, error) {
	staged, err := config.Stage(file, next)
	if err != nil {
		return nil, err // the message names the file
	}
	problems := config.CheckAmong(config.Files(userFile), file, next)
	return &fileReview{file: file, staged: staged, data: next, diff: config.Diff(cur, next), problems: problems}, nil
}

// key handles w and esc: done reports the review closed, and the command
// is set when the file was written, to tell the Config view.
func (r *fileReview) key(msg tea.KeyPressMsg, message *string) (cmd tea.Cmd, done bool) {
	switch {
	case key.Matches(msg, keys.Get(keys.Write)) && len(r.problems) == 0:
		if err := config.Promote(r.file, r.staged, r.data); err != nil {
			*message = err.Error()
			return nil, true
		}
		*message = "Saved " + r.file + "; the previous version is " + config.Backup(r.file) + "."
		if err := config.Unread(r.file); err != nil {
			*message = "Saved " + r.file + ", but fstui does not read it: " + err.Error() + ". Until then these settings have no effect."
		}
		return func() tea.Msg { return savedMsg{} }, true
	case key.Matches(msg, keys.Get(keys.Cancel)) || key.Matches(msg, keys.Get(keys.Back)):
		if err := config.Discard(r.staged); err != nil {
			*message = err.Error()
			return nil, true
		}
		*message = "Not saved; " + r.file + " is unchanged. Your edits stay until " + keyName(keys.Discard) + " or a save."
		return nil, true
	}
	return nil, false
}

// render draws the change, line by line, then what w does or why it
// cannot.
func (r *fileReview) render(d Display, width, height int) string {
	pal := d.Palette
	lines := []string{
		pal.Style(theme.Accent).Bold(true).Render(ansi.Wrap("Review the changes to "+r.file, width, "")),
		pal.Style(theme.Muted).Render(ansi.Wrap("temporary copy: "+r.staged, width, "")), "",
	}
	for _, l := range r.diff {
		switch {
		case strings.HasPrefix(l, "+ "):
			lines = append(lines, pal.Style(theme.OK).Render(l))
		case strings.HasPrefix(l, "- "):
			lines = append(lines, pal.Style(theme.Error).Render(l))
		default:
			lines = append(lines, pal.Style(theme.Muted).Render(l))
		}
	}
	lines = append(lines, "")
	write, cancel := keyName(keys.Write), keyName(keys.Cancel)
	if len(r.problems) > 0 {
		for _, p := range r.problems {
			lines = append(lines, pal.Style(theme.Error).Render(ansi.Wrap("Cannot save: "+p.String(), width, "")))
		}
		lines = append(lines, cancel+" goes back.")
	} else {
		lines = append(lines, ansi.Wrap(fmt.Sprintf("%s writes the file and keeps the current one as a backup; %s keeps it as it is.", write, cancel), width, ""))
	}
	if over := len(lines) - height + 2; over > 0 { // the buttons take two lines
		lines = append(lines[:3], lines[min(3+over, len(lines)):]...)
	}
	return r.choices.draw(d, strings.Join(lines, "\n"), len(r.problems) == 0)
}
