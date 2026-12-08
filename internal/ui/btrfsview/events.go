// SPDX-License-Identifier: GPL-3.0-or-later

package btrfsview

import (
	"context"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/format"
	"github.com/nuclear-gumbo/fstui/internal/problem"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/keys"
)

const (
	eventsView    = 7
	dashboardView = 10 // the 0 key
)

// eventRow is a change and when fstui saw it.
type eventRow struct {
	at time.Time
	btrfs.Change
}

// changeLog turns successive reads into changes. Its reads run one at
// a time (the poller starts the next when the last has been handled),
// so it needs no lock.
type changeLog struct {
	prev   []btrfs.Filesystem
	read   bool
	rows   []eventRow // oldest first
	keep   func() int
	now    func() time.Time
	source Source
}

func (c *changeLog) next(ctx context.Context) ([]eventRow, error) {
	fss, err := c.source.Filesystems(ctx)
	if err != nil {
		return nil, err
	}
	if c.read {
		at := c.now()
		// Shown newest first, and within one read the worst first:
		// kept oldest first, so a read's changes go in best first.
		changes := btrfs.Changes(c.prev, fss)
		for _, ch := range slices.Backward(changes) {
			c.rows = append(c.rows, eventRow{at: at, Change: ch})
		}
		if n := len(c.rows) - c.keep(); n > 0 {
			c.rows = slices.Delete(c.rows, 0, n)
		}
	}
	c.prev, c.read = fss, true
	out := slices.Clone(c.rows)
	slices.Reverse(out)
	return out, nil
}

func severityToken(s problem.Severity) theme.Token {
	switch s {
	case problem.Error:
		return theme.Error
	case problem.Warning:
		return theme.Warn
	case problem.Info:
	}
	return theme.Muted
}

// NewEvents is the Events view: what changed in the filesystems while
// fstui ran, newest first (Btrfs keeps no event log of its own).
func NewEvents(src Source, o Options) ui.Screen { return newEvents(src, o) }

func newEvents(src Source, o Options) *list[eventRow] {
	settings := settingsOr(o.Settings)
	log := &changeLog{source: src, now: o.Now, keep: func() int { return max(settings.Events.Retention, 1) }}
	return newList(&list[eventRow]{
		name: "Events", noun: "change", nouns: "changes", number: eventsView, interval: refreshFS,
		empty: "Nothing has changed since fstui started. Devices going missing, error counts rising and operations starting or ending are listed here.",
		columns: []column{
			{title: "TIME", width: len("12-31 23:59:59")},
			{title: "LEVEL", width: len("warning")},
			{title: "FILESYSTEM", width: 16},
			{title: "WHAT"},
		},
		cells: func(d ui.Display, r eventRow) []string {
			return []string{
				r.at.Local().Format("01-02 15:04:05"), d.Palette.Style(severityToken(r.Severity)).Render(r.Severity.String()),
				r.Filesystem, r.Text,
			}
		},
	}, log.next, o)
}

// Dashboard is one screen for leaving open: the filesystems, what is
// wrong, and the latest changes, from the Filesystems and Events views.
type Dashboard struct {
	fs  *list[fsRow]
	evs *list[eventRow]
}

// NewDashboard shows what fs and evs read.
func NewDashboard(fs *list[fsRow], evs *list[eventRow]) *Dashboard {
	return &Dashboard{fs: fs, evs: evs}
}

// Name implements ui.Screen.
func (d *Dashboard) Name() string { return "Dashboard" }

// Number implements ui.Numbered.
func (d *Dashboard) Number() int { return dashboardView }

// Keys implements ui.Screen.
func (d *Dashboard) Keys() []key.Binding { return []key.Binding{keys.Get(keys.Refresh)} }

// Nested implements ui.Screen.
func (d *Dashboard) Nested() bool { return false }

// Init implements ui.Screen: the views it shows read for it.
func (d *Dashboard) Init() tea.Cmd { return nil }

// Update implements ui.Screen.
func (d *Dashboard) Update(msg tea.Msg) (ui.Screen, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok && key.Matches(k, keys.Get(keys.Refresh)) {
		return d, tea.Batch(d.fs.poll.Refresh(), d.evs.poll.Refresh())
	}
	return d, nil
}

// Render implements ui.Screen.
func (d *Dashboard) Render(disp ui.Display, width, height int) string {
	muted, bold := disp.Palette.Style(theme.Muted), disp.Palette.Style(theme.Accent).Bold(true)
	if d.fs.poll.Loaded.IsZero() {
		return d.fs.Render(disp, width, height) // reading, or why it could not
	}
	lines := []string{bold.Render("Filesystems")}
	if len(d.fs.poll.Data) == 0 {
		lines = append(lines, d.fs.empty)
	}
	for _, r := range d.fs.poll.Data {
		word, tok := state(shown(r.problems, d.fs.settings.Expert))
		f := r.f
		used := f.Space.Data.Used + f.Space.Metadata.Used + f.Space.System.Used
		size := "?"
		if n, ok := f.Size(); ok {
			size = format.Size(n, disp.Exact)
		}
		running := ""
		if f.Exclusive != "none" && f.Exclusive != "" {
			running = disp.Palette.Style(theme.Warn).Render(f.Exclusive)
		}
		lines = append(lines, "  "+cell(column{}, 16, f.Name())+sp+cell(column{}, 8, disp.Palette.Style(tok).Render(word))+sp+
			cell(column{right: true}, sizeWidth, format.Size(used, disp.Exact))+muted.Render(" of ")+cell(column{right: true}, sizeWidth, size)+sp+running)
	}
	if probs := problemLines(disp, d.fs.poll.Data, width, d.fs.settings.Expert); len(probs) > 0 {
		lines = append(append(lines, "", bold.Render("Problems")), probs...)
	}
	lines = append(lines, "", bold.Render("Latest changes"))
	room := height - len(lines)
	switch {
	case len(d.evs.poll.Data) == 0:
		lines = append(lines, muted.Render("None since fstui started."))
	case room > 0:
		for _, r := range d.evs.poll.Data[:min(room, len(d.evs.poll.Data))] {
			lines = append(lines, "  "+muted.Render(r.at.Local().Format("15:04:05"))+sp+
				disp.Palette.Style(severityToken(r.Severity)).Render(cell(column{}, len("warning"), r.Severity.String()))+sp+r.Filesystem+": "+r.Text)
		}
	}
	return strings.Join(lines[:min(len(lines), height)], "\n")
}

// Status implements ui.Screen.
func (d *Dashboard) Status() ui.Status { return d.fs.Status() }
