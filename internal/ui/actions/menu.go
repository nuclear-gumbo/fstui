// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package actions

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/charmbracelet/x/ansi"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/keys"
)

// Offer is one change offered for a selection.
type Offer struct {
	Key      string    // one letter, unique in the menu
	Name     string    // "Create snapshot"
	Op       mutate.Op // what it asks for comes from its tier range
	Disabled string    // why it cannot be offered, or empty
	Fields   []Field
	Build    Build
	// Need lists the delegated permissions the change needs (zfs-allow(8)),
	// from the form's values where they matter (setting a property needs
	// that property's permission). Nil needs none.
	Need func(values map[string]string) []string
	// Check, if set, says why the change cannot be made now ("no scrub
	// is running"), or "". The menu asks when it opens, so a change
	// that would be refused shows as unavailable before it is chosen.
	Check func(ctx context.Context) string
	// BuildSecret replaces Build for a change that needs a passphrase,
	// typed into the form's Secret fields.
	BuildSecret BuildSecret
	// Open, if set, replaces the form with a modal of its own, given the
	// function that opens the confirmation and the delegated permissions
	// (nil when not limited): creating a pool, a dataset's properties.
	Open func(confirm func(*mutate.Plan, Rebuild) ui.Modal, perms map[string]bool) (ui.Modal, tea.Cmd)
}

// Permissions reads what the user may do on the selection; nil when
// fstui runs as root and may do everything.
type Permissions func(ctx context.Context) (map[string]bool, error)

type permsMsg struct {
	menu    *Menu
	perms   map[string]bool // nil when not limited
	err     error
	reasons map[int]string // offer index -> why it cannot be made now
}

// Missing returns the permissions in need that perms lacks.
func Missing(need []string, perms map[string]bool) []string {
	var out []string
	for _, p := range need {
		if !perms[p] {
			out = append(out, p)
		}
	}
	return out
}

// Menu lists the changes offered for a selection. Choosing one opens
// its form, or straight away its preview when it has no parameters.
type Menu struct {
	title    string
	offers   []Offer
	cursor   int
	confirm  func(*mutate.Plan, Rebuild) ui.Modal
	form     *Form           // a form without fields, building
	perms    map[string]bool // delegated permissions; nil when not limited
	checking bool            // permissions are being read
	auto     string          // offer to choose once permissions are known
	rows     []int           // the offer (position in order) on each line drawn, -1 for none
	back     func() (ui.Modal, tea.Cmd)
}

// ReturnTo implements ui.Returner: closing the menu, or the form or
// confirmation chosen in it, opens the window back opens.
func (m *Menu) ReturnTo(back func() (ui.Modal, tea.Cmd)) {
	m.back = back
	inner := m.confirm
	m.confirm = func(p *mutate.Plan, r Rebuild) ui.Modal {
		md := inner(p, r)
		if c, ok := md.(*Confirm); ok {
			c.ReturnTo(back)
		}
		return md
	}
}

// close is what closing the menu shows: the window it came from, or
// nothing.
func (m *Menu) close() (ui.Modal, tea.Cmd) {
	if m.back != nil {
		return m.back()
	}
	return nil, nil
}

// autoChoose makes the menu choose the offer with key k as soon as it
// can; if that offer is disabled, the menu stays open and says why.
func (m *Menu) autoChoose(k string, cmd tea.Cmd) (ui.Modal, tea.Cmd) {
	if m.checking {
		m.auto = k
		return m, cmd
	}
	return m.chooseKey(k)
}

func (m *Menu) chooseKey(k string) (ui.Modal, tea.Cmd) {
	for i, o := range m.offers {
		if o.Key == k {
			return m.choose(i)
		}
	}
	return m, nil
}

// NewMenu opens the menu for offers; title names the selection. With
// perms set, it returns the command that reads them; changes stay
// unavailable until they are known.
func NewMenu(title string, offers []Offer, confirm func(*mutate.Plan, Rebuild) ui.Modal, perms Permissions) (*Menu, tea.Cmd) {
	m := &Menu{title: title, offers: offers, confirm: confirm}
	checks := map[int]func(context.Context) string{}
	for i, o := range offers {
		if o.Check != nil {
			checks[i] = o.Check
		}
	}
	if perms == nil && len(checks) == 0 {
		return m, nil
	}
	m.checking = true
	return m, func() tea.Msg {
		ctx := context.Background()
		msg := permsMsg{menu: m, reasons: map[int]string{}}
		if perms != nil {
			msg.perms, msg.err = perms(ctx)
		}
		for i, check := range checks {
			msg.reasons[i] = check(ctx)
		}
		return msg
	}
}

// limit disables the offers whose fixed needs are not delegated.
func (m *Menu) limit(msg permsMsg) {
	m.checking = false
	for i, why := range msg.reasons {
		if why != "" && m.offers[i].Disabled == "" {
			m.offers[i].Disabled = why
		}
	}
	if msg.err != nil {
		for i := range m.offers {
			m.offers[i].Disabled = "cannot read the delegated permissions: " + msg.err.Error()
		}
		return
	}
	m.perms = msg.perms
	if m.perms == nil {
		return // fstui runs as root: only the checks above apply
	}
	for i, o := range m.offers {
		if o.Disabled != "" || o.Need == nil || len(o.Fields) > 0 && needsValues(o) {
			continue // checked by the form once the values are known
		}
		if miss := Missing(o.Need(nil), m.perms); len(miss) > 0 {
			m.offers[i].Disabled = "needs root or delegated " + strings.Join(miss, ", ") + " on " + termtext.New(m.title).Display()
		}
	}
}

// needsValues reports whether an offer's needs depend on its form.
func needsValues(o Offer) bool { return o.Need(nil) == nil }

// Busy implements ui.Modal.
func (m *Menu) Busy() bool { return false }

// Dismissible implements ui.Dismissible: a click outside closes the
// menu, but not a form it opened, nor a menu opened from a window, which
// esc returns to.
func (m *Menu) Dismissible() bool { return m.form == nil && m.back == nil }

// Keys implements ui.Modal.
func (m *Menu) Keys() []key.Binding {
	return []key.Binding{keys.As(keys.Select, "choose"), keys.As(keys.Down, "next"), keys.As(keys.Up, "previous"), KeyEscCancel}
}

// Update implements ui.Modal.
func (m *Menu) Update(msg tea.Msg) (ui.Modal, tea.Cmd) {
	if m.form != nil {
		return m.form.Update(msg)
	}
	if pm, ok := msg.(permsMsg); ok && pm.menu == m {
		m.limit(pm)
		if m.auto != "" {
			return m.chooseKey(m.auto)
		}
		return m, nil
	}
	switch msg.(type) {
	case ui.ScrollMsg, ui.ClickMsg:
		return m.mouse(msg)
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch {
	case k.String() == "esc" || key.Matches(k, keys.Get(keys.Back)):
		return m.close()
	case key.Matches(k, keys.Get(keys.Down)):
		m.cursor = min(m.cursor+1, len(m.offers)-1)
	case key.Matches(k, keys.Get(keys.Up)):
		m.cursor = max(m.cursor-1, 0)
	case key.Matches(k, keys.Get(keys.Select)):
		if len(m.offers) == 0 {
			return m, nil
		}
		return m.choose(m.order()[m.cursor])
	default:
		for i, o := range m.offers {
			if o.Key == k.String() {
				return m.choose(i)
			}
		}
	}
	return m, nil
}

// mouse moves the cursor with the wheel or to the offer clicked; a
// click on the offer under the cursor chooses it.
func (m *Menu) mouse(msg tea.Msg) (ui.Modal, tea.Cmd) {
	switch msg := msg.(type) {
	case ui.ScrollMsg:
		m.cursor = max(min(m.cursor+msg.Delta, len(m.offers)-1), 0)
	case ui.ClickMsg:
		if msg.Y >= len(m.rows) || m.rows[msg.Y] < 0 {
			return m, nil
		}
		if pos := m.rows[msg.Y]; pos != m.cursor {
			m.cursor = pos
			return m, nil
		}
		return m.choose(m.order()[m.cursor])
	}
	return m, nil
}

// order lists the offers as shown: those possible now first, then
// those that are not, each group in the order offered. The cursor is a
// position in this order.
func (m *Menu) order() []int {
	var on, off []int
	for i, o := range m.offers {
		if o.Disabled == "" {
			on = append(on, i)
		} else {
			off = append(off, i)
		}
	}
	return append(on, off...)
}

func (m *Menu) choose(i int) (ui.Modal, tea.Cmd) {
	m.cursor = slices.Index(m.order(), i)
	o := m.offers[i]
	if o.Disabled != "" || m.checking {
		return m, nil
	}
	if o.Open != nil {
		return o.Open(m.confirm, m.perms)
	}
	f := NewForm(o.Name, o.Fields, o.Build, m.confirm)
	if m.back != nil {
		f.ReturnTo(m.back)
	}
	if o.BuildSecret != nil {
		f.withSecret(o.BuildSecret)
	}
	if m.perms != nil && o.Need != nil {
		f.need, f.perms, f.on = o.Need, m.perms, m.title
	}
	if len(o.Fields) > 0 {
		return f, nil
	}
	m.form = f
	f.busy = true
	return m, func() tea.Msg {
		p, err := o.Build(context.Background(), nil)
		return builtMsg{form: f, plan: p, err: err}
	}
}

// Render implements ui.Modal.
func (m *Menu) Render(d ui.Display, width, height int) string {
	if m.form != nil {
		return m.form.Render(d, width, height)
	}
	w := min(width, MaxModalWidth)
	iw, _ := ui.Inner(w, height)
	muted := d.Palette.Style(theme.Muted)
	lines := m.offerLines(d, iw)
	order := m.order()
	if len(m.offers) == 0 {
		lines = append(lines, muted.Render("Nothing can be changed here."))
	}
	if m.checking {
		lines = append(lines, "", muted.Render("Checking what can be done now…"))
	}
	lines = append(lines, "")
	if m.cursor < len(order) {
		o := m.offers[order[m.cursor]]
		if o.Disabled == "" {
			lines = append(lines, muted.Render(fit(asks(o.Op), iw)))
		}
	}
	lines = append(lines, muted.Render(fit("Change applies following confirmation.", iw)))
	title := "Changes: " + termtext.New(m.title).Display()
	return ui.Panel{Title: fit(title, iw-4), Focused: true}.Render(d, strings.Join(lines, "\n"), w, min(height, len(lines)+2))
}

// offerLines lists the changes possible now, then under a heading those
// that are not, each with its reason.
func (m *Menu) offerLines(d ui.Display, iw int) []string {
	accent, muted := d.Palette.Style(theme.Accent).Bold(true), d.Palette.Style(theme.Muted)
	lines := []string{}
	m.rows = m.rows[:0]
	// add puts lines in the menu, each standing for the offer at pos (-1
	// for none), for clicks.
	add := func(pos int, ls ...string) {
		lines = append(lines, ls...)
		for range ls {
			m.rows = append(m.rows, pos)
		}
	}
	nameCol := 0 // of the unavailable changes, to line up the reasons
	for _, o := range m.offers {
		if o.Disabled != "" {
			nameCol = max(nameCol, len(o.Name))
		}
	}
	order := m.order()
	for pos, i := range order {
		o := m.offers[i]
		if o.Disabled != "" && (pos == 0 || m.offers[order[pos-1]].Disabled == "") {
			if pos > 0 {
				add(-1, "")
			}
			add(-1, muted.Render("  Unavailable"))
		}
		mark := "  "
		if pos == m.cursor {
			mark = "> "
		}
		if o.Disabled == "" {
			add(pos, fit(mark+accent.Render(o.Key)+"  "+o.Name, iw))
			continue
		}
		add(pos, reasonLines(muted, mark+o.Key+"  "+fmt.Sprintf("%-*s", nameCol, o.Name)+"  ", safe(o.Disabled), iw)...)
	}
	return lines
}

// reasonLines puts why a change is unavailable after head, wrapped in
// its own column: a reason names the pool or device, and a long device
// path would otherwise push the point of it off the edge.
func reasonLines(style lipgloss.Style, head, reason string, iw int) []string {
	col := lipgloss.Width(head)
	if iw-col < 20 { // too narrow for a column: cut as before
		return []string{style.Render(fit(head+reason, iw))}
	}
	var out []string
	for i, l := range strings.Split(ansi.Wrap(reason, iw-col, " /-"), "\n") {
		lead := head
		if i > 0 {
			lead = strings.Repeat(" ", col)
		}
		out = append(out, style.Render(lead+l))
	}
	return out
}

// asks says how a change is confirmed: y; y then enter; typing the
// name; or, where it depends on the choices in the form (recursive,
// several items), the least and the most it asks.
func asks(op mutate.Op) string {
	least, most := mutate.Range(op)
	word := map[mutate.Tier]string{mutate.Low: "y", mutate.Medium: "y, then enter", mutate.High: "typing the name"}
	how := map[mutate.Tier]string{mutate.Low: "with y", mutate.Medium: "with y, then enter", mutate.High: "by typing the name"}
	if least == most {
		return "Confirm " + how[least] + "."
	}
	return "Confirm " + how[least] + "; some choices ask for " + word[most] + "."
}
