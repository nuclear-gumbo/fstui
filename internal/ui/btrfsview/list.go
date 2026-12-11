// SPDX-License-Identifier: GPL-3.0-or-later

// Package btrfsview is the Btrfs views: the dashboard, filesystems,
// subvolumes, snapshots, devices, space, maintenance and events. It
// knows nothing of ZFS.
package btrfsview

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/format"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/keys"
	"github.com/nuclear-gumbo/fstui/internal/ui/view"
)

// Source reads the filesystems and their subvolumes. *btrfs.Reader
// implements it.
type Source interface {
	Filesystems(ctx context.Context) ([]btrfs.Filesystem, error)
	Subvolumes(ctx context.Context, f btrfs.Filesystem) ([]btrfs.Subvolume, error)
}

// Options are what every Btrfs view takes.
type Options struct {
	Settings *config.Config // shared with the other views, updated on save
	Now      func() time.Time
	// Status reads scrub and balance status for the Maintenance view;
	// nil where the btrfs command cannot be run.
	Status StatusSource
	// OtherHost marks views of a host shown over ssh: what fstui reads
	// through the kernel's ioctls (subvolumes, scrub and balance) is
	// said to be read on the machine fstui runs on, not tried.
	OtherHost bool
}

// otherHostNote is what a view that needs the kernel says on another host.
const otherHostNote = "fstui reads %s through the kernel's own interface, which it reaches only on the machine it runs on. Run fstui on that host to see them."

// The view numbers, as the view bar shows them; 8 and 9 are the views
// every backend shares, and the dashboard is on 0.
const (
	filesystemsView = 1
	subvolumesView  = 2
	snapshotsView   = 3
	devicesView     = 4
	spaceView       = 5
	maintenanceView = 6
	eventsView      = 7
	dashboardView   = 10 // the 0 key
)

const (
	markerWidth = 2
	gap         = 2
	sizeWidth   = len("1023.9 GiB")
)

var sp = strings.Repeat(" ", gap)

// column is one column of a list; width 0 takes the room left (one per
// list).
type column struct {
	title string
	width int
	right bool
	path  bool // cut from the left, so its end stays
}

// list is a Btrfs view that is a list of rows of type T, read whole at
// each refresh. T must be a type no other view's poller uses.
type list[T any] struct {
	name, noun, nouns string
	// empty and next are the empty state (view.Empty).
	empty, next string
	number      int
	interval    func(config.Config) time.Duration
	columns     []column
	cells       func(d ui.Display, r T) []string
	// below draws lines under the list (the filesystems' problems).
	below func(d ui.Display, rows []T, width int) []string
	// target is what the change menu acts on for a row; nil offers none.
	target func(r T) ui.Target
	// unavailable, if set, is shown instead of the list, which is not
	// read at all.
	unavailable string

	poll     view.Poller[[]T]
	cursor   view.Cursor
	settings *config.Config // shared by the views; updated when the Config view saves
}

// settingsOr is s, or the defaults when there is none (tests).
func settingsOr(s *config.Config) *config.Config {
	if s == nil {
		d := config.Default()
		return &d
	}
	return s
}

func newList[T any](l *list[T], read func(context.Context) ([]T, error), o Options) *list[T] {
	settings := settingsOr(o.Settings)
	l.settings = settings
	l.poll = view.Poller[[]T]{Read: read, Interval: l.interval(*settings), Now: o.Now, Limits: &settings.Limits}
	return l
}

// Name implements ui.Screen.
func (l *list[T]) Name() string { return l.name }

// Number implements ui.Numbered.
func (l *list[T]) Number() int { return l.number }

// Keys implements ui.Screen.
func (l *list[T]) Keys() []key.Binding {
	return append([]key.Binding{keys.Get(keys.Refresh)}, view.ListKeys()...)
}

// Nested implements ui.Screen.
func (l *list[T]) Nested() bool { return false }

// Init implements ui.Screen.
func (l *list[T]) Init() tea.Cmd {
	if l.unavailable != "" {
		return nil
	}
	return l.poll.Start()
}

// Update implements ui.Screen.
func (l *list[T]) Update(msg tea.Msg) (ui.Screen, tea.Cmd) {
	n := len(l.poll.Data)
	if cmd, updated := l.poll.Handle(msg); cmd != nil || updated {
		l.cursor.Clamp(len(l.poll.Data))
		return l, cmd
	}
	if l.cursor.Mouse(msg, n, 1) { // below the header
		return l, nil
	}
	switch msg := msg.(type) {
	case ui.ConfigMsg:
		*l.settings = msg.Config
		l.poll.Interval = l.interval(msg.Config)
	case ui.ChangedMsg:
		return l, l.poll.Refresh()
	case tea.KeyPressMsg:
		if l.cursor.Move(msg, n) {
			return l, nil
		}
		if key.Matches(msg, keys.Get(keys.Refresh)) {
			return l, l.poll.Refresh()
		}
	}
	return l, nil
}

// Render implements ui.Screen.
func (l *list[T]) Render(d ui.Display, width, height int) string {
	muted := d.Palette.Style(theme.Muted)
	switch {
	case l.unavailable != "":
		return strings.Join(wrap(l.unavailable, width), "\n")
	case l.poll.Loaded.IsZero() && l.poll.LastErr.IsEmpty():
		return muted.Render("Reading " + l.nouns)
	case l.poll.Loaded.IsZero():
		return "Could not read " + l.nouns + "\n" + l.poll.LastErr.Display() + "\n" + muted.Render("fstui retries automatically; r retries now.")
	case len(l.poll.Data) == 0:
		return view.Empty(d, width, l.empty, l.next)
	}
	var under []string
	if l.below != nil {
		under = l.below(d, l.poll.Data, width)
	}
	widths := l.widths(width)
	head := make([]string, len(l.columns))
	for i, c := range l.columns {
		head[i] = cell(c, widths[i], c.title)
	}
	lines := []string{muted.Render(strings.Repeat(" ", markerWidth) + strings.Join(head, sp))}
	rows := max(height-1-len(under), 1)
	start, end := l.cursor.Window(len(l.poll.Data), rows)
	for i := start; i < end; i++ {
		lines = append(lines, l.row(d, l.poll.Data[i], i == l.cursor.I, widths))
	}
	if len(under) > 0 {
		lines = append(lines, "")
		lines = append(lines, under[:min(len(under), max(height-len(lines), 0))]...)
	}
	return strings.Join(lines, "\n")
}

// widths gives the flexible column what the others leave of width.
func (l *list[T]) widths(width int) []int {
	out := make([]int, len(l.columns))
	used, flex := markerWidth, -1
	for i, c := range l.columns {
		if i > 0 {
			used += gap
		}
		if c.width == 0 {
			flex = i
			continue
		}
		out[i] = c.width
		used += c.width
	}
	if flex >= 0 {
		out[flex] = max(width-used, len(l.columns[flex].title))
	}
	return out
}

func (l *list[T]) row(d ui.Display, r T, selected bool, widths []int) string {
	cells := l.cells(d, r)
	parts := make([]string, len(l.columns))
	for i, c := range l.columns {
		parts[i] = cell(c, widths[i], cells[i])
	}
	marker := "  "
	if selected {
		marker = d.Palette.Style(theme.Accent).Render(">") + " "
		parts[0] = lipgloss.NewStyle().Bold(true).Render(parts[0])
	}
	return marker + strings.Join(parts, sp)
}

// cell fits s to w columns, aligned as c says.
func cell(c column, w int, s string) string {
	if c.path {
		s = view.LeftTrunc(s, w)
	} else {
		s = ansi.Truncate(s, w, "…")
	}
	if c.right {
		return view.Lpad(s, w)
	}
	return view.Pad(s, w)
}

// Selection implements ui.Selector: the row under the cursor.
func (l *list[T]) Selection() (ui.Target, bool) {
	if l.target == nil || len(l.poll.Data) == 0 {
		return ui.Target{}, false
	}
	return l.target(l.poll.Data[l.cursor.I]), true
}

// Backend names Btrfs in a ui.Target.
const Backend = "btrfs"

// filesystemTarget is a filesystem, by UUID, for the change menu.
func filesystemTarget(f btrfs.Filesystem) ui.Target {
	return ui.Target{Backend: Backend, Kind: "filesystem", Names: []string{f.UUID}, Label: f.Name()}
}

// Status implements ui.Screen.
func (l *list[T]) Status() ui.Status {
	if l.unavailable != "" {
		return ui.Status{Static: true}
	}
	st := ui.Status{Refreshed: l.poll.Loaded, LastError: l.poll.LastErr}
	if !l.poll.Loaded.IsZero() {
		st.Figure = fmt.Sprintf("%d %s", len(l.poll.Data), format.Plural(len(l.poll.Data), l.noun, l.nouns))
	}
	return st
}

// wrap breaks s into lines of at most width columns, at spaces.
func wrap(s string, width int) []string {
	return strings.Split(ansi.Wrap(s, max(width, 10), " "), "\n")
}

// mountedNext is the empty state's hint of the views of mounted
// filesystems: they are read again on every refresh.
const mountedNext = "A filesystem shows here once it is mounted."
