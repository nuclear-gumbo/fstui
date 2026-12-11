// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package zfsactions

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/actions"
	"github.com/nuclear-gumbo/fstui/internal/ui/keys"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/name"
	"github.com/nuclear-gumbo/fstui/internal/zfs/plan"
)

// Properties is the window of a dataset's properties: every property
// fstui changes, with its value and where the value comes from. enter
// changes the selected one (a list of its values, or a form), i makes it
// inherit, a adds a user property. Each change goes to the usual
// confirmation.
type Properties struct {
	ds      string
	b       plan.Builder
	confirm func(*mutate.Plan, actions.Rebuild) ui.Modal
	perms   map[string]bool // delegated permissions; nil when not limited
	rows    []propRow
	cursor  int
	top     int // first row shown
	shown   int // how many rows were drawn, from top
	loading bool
	busy    bool   // a plan is being built
	note    string // why the last key did nothing, or a read error
	choice  *propChoice
}

// propRow is one property in the window.
type propRow struct {
	name    string
	raw     string // as zfs get -p gives it
	source  zfs.Source
	choices []string // fixed values; nil when the value is typed
	hint    string
}

// propChoice is the list of values open for one property.
type propChoice struct {
	row    propRow
	cursor int
}

type propsReadMsg struct {
	w    *Properties
	rows []propRow
	err  error
}

type propsBuiltMsg struct {
	w       *Properties
	plan    *mutate.Plan
	rebuild actions.Rebuild
	err     error
}

var (
	keyInherit = key.NewBinding(key.WithKeys("i"), key.WithHelp("i", "inherit"))
	keyAddProp = key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "add a user property"))
)

// NewProperties opens the window for ds and starts reading its
// properties.
func NewProperties(b plan.Builder, ds string, confirm func(*mutate.Plan, actions.Rebuild) ui.Modal, perms map[string]bool) (*Properties, tea.Cmd) {
	w := &Properties{ds: ds, b: b, confirm: confirm, perms: perms, loading: true}
	return w, func() tea.Msg {
		rows, err := readProperties(context.Background(), b, ds)
		return propsReadMsg{w: w, rows: rows, err: err}
	}
}

// readProperties lists the properties of ds fstui changes, then the
// user properties set on it, by name.
func readProperties(ctx context.Context, b plan.Builder, ds string) ([]propRow, error) {
	n, err := name.ParseDataset(ds)
	if err != nil {
		return nil, fmt.Errorf("dataset %s: %w", termtext.New(ds).Display(), err)
	}
	d, err := b.R.DatasetProperties(ctx, n)
	if err != nil {
		return nil, err
	}
	var rows []propRow
	for _, e := range plan.EditableProperties() {
		p, ok := d.Properties[e.Name]
		if !ok || p.Text.Raw() == "-" {
			continue // not one this kind of dataset has (a volume's mountpoint)
		}
		rows = append(rows, propRow{name: e.Name, raw: p.Text.Raw(), source: p.Source, choices: e.Choices, hint: e.Hint})
	}
	var user []propRow
	for k, p := range d.Properties {
		if strings.Contains(k, ":") {
			user = append(user, propRow{name: k, raw: p.Text.Raw(), source: p.Source, hint: "any text"})
		}
	}
	slices.SortFunc(user, func(a, b propRow) int { return cmp.Compare(a.name, b.name) })
	return append(rows, user...), nil
}

// Busy implements ui.Modal.
func (w *Properties) Busy() bool { return false }

// Keys implements ui.Modal.
func (w *Properties) Keys() []key.Binding {
	if w.choice != nil {
		return []key.Binding{keys.As(keys.Select, "set this value"), keys.As(keys.Down, "next"), keys.As(keys.Up, "previous"), keys.As(keys.Back, "back to the list")}
	}
	return []key.Binding{keys.As(keys.Select, "change"), keyInherit, keyAddProp, keys.As(keys.Down, "next"), keys.As(keys.Up, "previous"), actions.KeyEscCancel}
}

// Update implements ui.Modal.
func (w *Properties) Update(msg tea.Msg) (ui.Modal, tea.Cmd) {
	switch msg := msg.(type) {
	case propsReadMsg:
		if msg.w == w {
			w.read(msg)
		}
		return w, nil
	case propsBuiltMsg:
		if msg.w != w {
			return w, nil
		}
		w.busy = false
		if msg.err != nil {
			w.note = safe(msg.err.Error())
			return w, nil
		}
		return w.confirmBack(msg.plan, msg.rebuild), nil
	case tea.KeyPressMsg:
		if w.loading || w.busy {
			return w, nil
		}
		w.note = ""
		if w.choice != nil {
			return w.choiceKey(msg)
		}
		return w.listKey(msg)
	case ui.ScrollMsg:
		w.scroll(msg.Delta)
	case ui.ClickMsg:
		if !w.loading && !w.busy {
			return w.click(msg.Y)
		}
	}
	return w, nil
}

// read takes the properties as read, the cursor kept on its property.
func (w *Properties) read(msg propsReadMsg) {
	was := ""
	if w.cursor < len(w.rows) {
		was = w.rows[w.cursor].name
	}
	w.loading, w.rows = false, msg.rows
	w.cursor = max(slices.IndexFunc(w.rows, func(r propRow) bool { return r.name == was }), 0)
	if msg.err != nil {
		w.note = "Cannot read the properties: " + safe(msg.err.Error())
	}
}

// scroll moves the cursor of the list shown by delta.
func (w *Properties) scroll(delta int) {
	if c := w.choice; c != nil {
		c.cursor = max(min(c.cursor+delta, len(c.row.choices)-1), 0)
		return
	}
	w.cursor = max(min(w.cursor+delta, len(w.rows)-1), 0)
}

// Dismissible implements ui.Dismissible: the window holds nothing typed.
func (w *Properties) Dismissible() bool { return !w.busy }

// click selects the property or value on line y; on the one selected
// already, it goes as enter does.
func (w *Properties) click(y int) (ui.Modal, tea.Cmd) {
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	if c := w.choice; c != nil {
		i := y - 2 // under the question and a blank line
		switch {
		case i < 0 || i >= len(c.row.choices):
		case i != c.cursor:
			c.cursor = i
		default:
			return w.choiceKey(enter)
		}
		return w, nil
	}
	i := w.top + y - 1 // under the header
	switch {
	case y < 1 || y > w.shown || i >= len(w.rows):
	case i != w.cursor:
		w.cursor = i
	default:
		return w.listKey(enter)
	}
	return w, nil
}

func (w *Properties) listKey(k tea.KeyPressMsg) (ui.Modal, tea.Cmd) {
	switch {
	case k.String() == "esc" || key.Matches(k, keys.Get(keys.Back)):
		return nil, nil
	case key.Matches(k, keys.Get(keys.Down)):
		w.cursor = min(w.cursor+1, len(w.rows)-1)
	case key.Matches(k, keys.Get(keys.Up)):
		w.cursor = max(w.cursor-1, 0)
	case key.Matches(k, keyAddProp):
		return w.form("Add a User Property to "+w.ds, []actions.Field{
			{Name: "property", Label: "Name (module:name, such as backup:keep)"},
			{Name: "value", Label: "Value"},
		}, func(ctx context.Context, v map[string]string) (*mutate.Plan, error) {
			return w.b.PropertySet(ctx, w.ds, v["property"], v["value"])
		}), nil
	case len(w.rows) == 0:
	case key.Matches(k, keys.Get(keys.Select)):
		return w.edit(w.rows[w.cursor])
	case key.Matches(k, keyInherit):
		return w.inherit(w.rows[w.cursor])
	}
	return w, nil
}

func (w *Properties) choiceKey(k tea.KeyPressMsg) (ui.Modal, tea.Cmd) {
	c := w.choice
	switch {
	case k.String() == "esc" || key.Matches(k, keys.Get(keys.Back)):
		w.choice = nil
	case key.Matches(k, keys.Get(keys.Down)):
		c.cursor = min(c.cursor+1, len(c.row.choices)-1)
	case key.Matches(k, keys.Get(keys.Up)):
		c.cursor = max(c.cursor-1, 0)
	case key.Matches(k, keys.Get(keys.Select)):
		v := c.row.choices[c.cursor]
		if v == c.row.raw {
			w.note = c.row.name + " is " + v + " already"
			return w, nil
		}
		w.choice = nil
		return w.build(func(ctx context.Context) (*mutate.Plan, error) { return w.b.PropertySet(ctx, w.ds, c.row.name, v) })
	}
	return w, nil
}

// edit opens the list of values for a property with fixed ones, or the
// form for one that is typed, filled with its value.
func (w *Properties) edit(r propRow) (ui.Modal, tea.Cmd) {
	if why := w.cannot(r.name); why != "" {
		w.note = why
		return w, nil
	}
	if r.choices != nil {
		w.choice = &propChoice{row: r, cursor: max(slices.Index(r.choices, r.raw), 0)}
		return w, nil
	}
	label := "Value (" + r.hint + ")"
	return w.form("Set "+r.name+" of "+w.ds, []actions.Field{{Name: "value", Label: label, Default: plan.EditValue(r.name, r.raw)}},
		func(ctx context.Context, v map[string]string) (*mutate.Plan, error) {
			return w.b.PropertySet(ctx, w.ds, r.name, v["value"])
		}), nil
}

// inherit plans zfs inherit for a value set on this dataset.
func (w *Properties) inherit(r propRow) (ui.Modal, tea.Cmd) {
	if r.source.Kind != zfs.SourceLocal && r.source.Kind != zfs.SourceReceived {
		w.note = r.name + " is not set on " + w.ds + " itself, so there is nothing to inherit"
		return w, nil
	}
	if why := w.cannot(r.name); why != "" {
		w.note = why
		return w, nil
	}
	return w.build(func(ctx context.Context) (*mutate.Plan, error) { return w.b.PropertyInherit(ctx, w.ds, r.name) })
}

// cannot is why the user may not change prop here, from what zfs allow
// grants them; "" as root.
func (w *Properties) cannot(prop string) string {
	if w.perms == nil {
		return ""
	}
	if miss := actions.Missing(propertyNeed(map[string]string{"property": prop}), w.perms); len(miss) > 0 {
		return "needs root or delegated " + strings.Join(miss, ", ") + " on " + w.ds
	}
	return ""
}

// form opens a form whose plan goes to the confirmation, checked
// against the delegated permissions as the change menu's forms are.
func (w *Properties) form(title string, fields []actions.Field, build actions.Build) *actions.Form {
	f := actions.NewForm(title, fields, build, w.confirmBack)
	f.ReturnTo(w.reopen)
	if w.perms != nil {
		f.Require(propertyNeed, w.perms, w.ds)
	}
	return f
}

// confirmBack opens the confirmation of p, which returns to this window
// when it closes, the change made or not.
func (w *Properties) confirmBack(p *mutate.Plan, rebuild actions.Rebuild) ui.Modal {
	m := w.confirm(p, rebuild)
	if c, ok := m.(*actions.Confirm); ok {
		c.ReturnTo(w.reopen)
	}
	return m
}

// reopen shows the window again, its values read anew (a change may
// have run), the cursor kept on the property it was on.
func (w *Properties) reopen() (ui.Modal, tea.Cmd) {
	w.loading, w.busy, w.choice = true, false, nil
	return w, func() tea.Msg {
		rows, err := readProperties(context.Background(), w.b, w.ds)
		return propsReadMsg{w: w, rows: rows, err: err}
	}
}

// build makes a plan outside Update, then opens its confirmation.
func (w *Properties) build(planIt actions.Rebuild) (ui.Modal, tea.Cmd) {
	w.busy = true
	return w, func() tea.Msg {
		p, err := planIt(context.Background())
		return propsBuiltMsg{w: w, plan: p, rebuild: planIt, err: err}
	}
}

// sourceText says where a value comes from, in words.
func sourceText(s zfs.Source) string {
	switch s.Kind {
	case zfs.SourceLocal:
		return "set here"
	case zfs.SourceInherited:
		return "from " + s.From().Display()
	case zfs.SourceDefault:
		return "default"
	case zfs.SourceReceived:
		return "received"
	case zfs.SourceNone, zfs.SourceTemporary, zfs.SourceOther:
	}
	return strings.ToLower(termtext.New(s.Word()).Display())
}

// Render implements ui.Modal.
func (w *Properties) Render(d ui.Display, width, height int) string {
	wd := min(width, actions.MaxModalWidth)
	iw, ih := ui.Inner(wd, height)
	muted, accent := d.Palette.Style(theme.Muted), d.Palette.Style(theme.Accent).Bold(true)
	var body []string
	if w.choice != nil {
		body = w.choiceLines(accent, muted, iw)
	} else {
		body = w.listLines(d, iw, ih)
	}
	body = append(body, "")
	if w.note != "" {
		body = append(body, d.Palette.Style(theme.Warn).Render(fit(w.note, iw)))
	}
	if w.busy {
		body = append(body, muted.Render("Planning…"))
	}
	body = append(body, muted.Render(fit("Change applies following confirmation.", iw)))
	title := "Properties: " + termtext.New(w.ds).Display()
	return ui.Panel{Title: fit(title, iw-4), Focused: true}.Render(d, strings.Join(body, "\n"), wd, min(height, len(body)+2))
}

// listLines are the table of properties, scrolled to keep the cursor in
// view, and what the selected one is.
func (w *Properties) listLines(d ui.Display, iw, ih int) []string {
	muted, accent := d.Palette.Style(theme.Muted), d.Palette.Style(theme.Accent).Bold(true)
	if w.loading {
		return []string{muted.Render("Reading the properties…")}
	}
	if len(w.rows) == 0 {
		return []string{muted.Render("No properties to change here.")}
	}
	nameCol, valueCol := len("PROPERTY"), len("VALUE")
	for _, r := range w.rows {
		nameCol = max(nameCol, min(len(r.name), 28))
		valueCol = max(valueCol, min(len(termtext.New(plan.ShownValue(r.name, r.raw)).Display()), 24))
	}
	about := w.about(w.rows[w.cursor], iw)
	shown := max(ih-len(about)-5, 3) // header, blank, note, footer and the frame
	if w.cursor < w.top {
		w.top = w.cursor
	}
	if w.cursor >= w.top+shown {
		w.top = w.cursor - shown + 1
	}
	w.shown = min(shown, len(w.rows)-w.top)
	lines := []string{muted.Render(fmt.Sprintf("  %-*s  %-*s  %s", nameCol, "PROPERTY", valueCol, "VALUE", "FROM"))}
	for i := w.top; i < len(w.rows) && i < w.top+shown; i++ {
		r := w.rows[i]
		mark := "  "
		if i == w.cursor {
			mark = accent.Render(">") + " "
		}
		value := termtext.New(plan.ShownValue(r.name, r.raw)).Display()
		row := fmt.Sprintf("%-*s  %-*s  ", nameCol, fit(termtext.New(r.name).Display(), nameCol), valueCol, fit(value, valueCol))
		lines = append(lines, fit(mark+row+muted.Render(sourceText(r.source)), iw))
	}
	if more := len(w.rows) - (w.top + shown); more > 0 {
		lines = append(lines, muted.Render(fmt.Sprintf("  … %d more", more)))
	}
	return append(append(lines, ""), about...)
}

// about says what the selected property does and what it takes.
func (w *Properties) about(r propRow, iw int) []string {
	var text string
	if h, ok := zfs.DatasetHelp(r.name); ok {
		text = h.Summary
		if h.Effect == zfs.NewDataOnly {
			text += " " + h.Effect.Text()
		}
	}
	takes := r.hint
	if r.choices != nil {
		takes = "one of " + strings.Join(r.choices, ", ")
	}
	plain := lipgloss.NewStyle()
	out := wrapStyled(plain, cmp.Or(text, "A property of your own, kept with the dataset."), iw)
	return append(out, wrapStyled(plain, "Takes "+takes+".", iw)...)
}

// choiceLines list a property's values, the current one marked.
func (w *Properties) choiceLines(accent, muted lipgloss.Style, iw int) []string {
	c := w.choice
	lines := []string{"Set " + c.row.name + " of " + termtext.New(w.ds).Display() + " to:", ""}
	for i, v := range c.row.choices {
		mark := "  "
		if i == c.cursor {
			mark = accent.Render(">") + " "
		}
		now := ""
		if v == c.row.raw {
			now = muted.Render("  (now)")
		}
		lines = append(lines, fit(mark+v+now, iw))
	}
	return lines
}
