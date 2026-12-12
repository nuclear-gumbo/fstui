// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"strings"
	"unicode"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	tea "charm.land/bubbletea/v2"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/theme"
)

// formField is one text field of a form; hint is shown while it is
// selected, and placeholder, muted, while it is empty: what an empty
// field means. group is the heading the field sits under.
type formField struct {
	key, label, hint, placeholder, group string
}

// fieldForm is a form in the Config view, with the change forms'
// behaviour: the focused field takes typing at once, enter goes to the
// next field and finishes on the last, tab and shift+tab move,
// ctrl+enter finishes from anywhere, esc drops the form. A click focuses
// a field; Done and Cancel are buttons.
type fieldForm struct {
	title    string
	values   map[string]string
	cursor   int
	problem  string // why the form could not be finished, shown until the next key
	fieldsOf func(values map[string]string) []formField
	// lineField is the field each drawn line shows, -1 for none, and
	// buttonLine and buttons where Cancel and Done were drawn: for clicks.
	lineField  []int
	buttonLine int
	buttons    [][2]int
}

func (f *fieldForm) fields() []formField { return f.fieldsOf(f.values) }

// clickButton reports what a click at x, y on the buttons does: done
// with Cancel, done and keep with Done; nothing elsewhere.
func (f *fieldForm) clickButton(x, y int) (done, keep bool) {
	if y != f.buttonLine {
		return false, false
	}
	switch ButtonAt(f.buttons, x) {
	case 0:
		return f.key(tea.KeyPressMsg{Code: tea.KeyEscape})
	case 1:
		return f.key(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl})
	}
	return false, false
}

// click focuses the field drawn on line y, and reports whether there
// is one.
func (f *fieldForm) click(y int) bool {
	if y >= 0 && y < len(f.lineField) && f.lineField[y] >= 0 {
		f.cursor = f.lineField[y]
		return true
	}
	return false
}

// key handles a key; done reports that the user left the form, and keep
// whether with the edits.
func (f *fieldForm) key(msg tea.KeyPressMsg) (done, keep bool) {
	fs := f.fields()
	f.cursor = min(f.cursor, len(fs)-1)
	fl := fs[f.cursor]
	f.problem = ""
	switch k := msg.String(); {
	case k == "esc":
		return true, false
	case k == "enter" && f.cursor < len(fs)-1:
		f.cursor++
	case k == "enter" || k == "ctrl+enter" || k == "alt+enter":
		return true, true
	case k == "tab" || k == "down":
		f.cursor = (f.cursor + 1) % len(fs)
	case k == "shift+tab" || k == "up":
		f.cursor = (f.cursor + len(fs) - 1) % len(fs)
	case k == "backspace":
		f.values[fl.key] = dropLast(f.values[fl.key])
	case msg.Text != "" && !strings.ContainsFunc(msg.Text, unicode.IsControl) && len(f.values[fl.key])+len(msg.Text) <= maxField:
		f.values[fl.key] += msg.Text
	}
	return false, false
}

func dropLast(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return string(r[:len(r)-1])
}

// The keys of a form, the same as the change forms'.
var (
	formNext = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "next field"))
	formMove = key.NewBinding(key.WithKeys("tab", "shift+tab"), key.WithHelp("tab/shift+tab", "move"))
	formDone = key.NewBinding(key.WithKeys("ctrl+enter"), key.WithHelp("ctrl+enter", "finish"))
	formDrop = key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "drop the form"))
)

// maxField bounds a typed value.
const maxField = 512

// formHelp is the line under every form.
var formHelp = keyMark("enter") + " goes to the next field and, on the last, finishes the form; " + keyMark("tab") + " and " + keyMark("shift+tab") + " move; " + keyMark("esc") + " drops the form."

// render draws the form: a row per field, the focused one's label in the
// accent colour with the typing cursor, its hint, the keys and the
// buttons.
func (f *fieldForm) render(d Display, width int) string {
	pal := d.Palette
	accent := pal.Style(theme.Accent).Bold(true)
	fs := f.fields()
	labelCol := 0
	for _, fl := range fs {
		labelCol = max(labelCol, len(fl.label))
	}
	lines := []string{accent.Render(f.title)}
	f.lineField = []int{-1}
	group := "\x00"
	for i, fl := range fs {
		if fl.group != group {
			group = fl.group
			lines, f.lineField = append(lines, "", lipgloss.NewStyle().Bold(true).Render(group)), append(f.lineField, -1, -1)
		}
		lines, f.lineField = append(lines, ansi.Truncate(f.row(d, fl, i == f.cursor, labelCol), width, "…")), append(f.lineField, i)
	}
	if hint := fs[f.cursor].hint; hint != "" {
		lines = append(lines, "", ansi.Wrap(hint+".", width, ""))
	}
	if f.problem != "" {
		lines = append(lines, "", pal.Style(theme.Error).Render(ansi.Wrap("Cannot finish: "+f.problem, width, "")))
	}
	lines = append(lines, "", pal.Style(theme.Muted).Render(ansi.Wrap(formHelp, width, "")))
	row, spans := Buttons(d, "Cancel", "Done")
	text := strings.Join(append(lines, "", row), "\n")
	f.buttons, f.buttonLine = spans, lipgloss.Height(text)-1
	return text
}

// row is one field: its label and value, or its placeholder.
func (f *fieldForm) row(d Display, fl formField, focused bool, labelCol int) string {
	label := pad(labelCol, fl.label)
	v := termtext.New(f.values[fl.key]).Display()
	if focused {
		label = d.Palette.Style(theme.Accent).Bold(true).Render(label)
	}
	if v == "" {
		v = d.Palette.Style(theme.Muted).Render(fl.placeholder)
	}
	if focused {
		v += Cursor(d)
	}
	return "  " + label + "  " + v
}
