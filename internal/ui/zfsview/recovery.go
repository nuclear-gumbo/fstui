// SPDX-License-Identifier: GPL-3.0-or-later

package zfsview

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/format"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/keys"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
)

// recoveryView is the Recovery view's number.
const recoveryView = 6

// RecoverySource lists the filesystems and reads what file recovery
// needs; *zfs.Reader is one.
type RecoverySource interface {
	RecoverSource
	Datasets(ctx context.Context) ([]zfs.Dataset, error)
}

// Recovery is view 6: the filesystems on the left, and on the right the
// one opened, as now and as its snapshots hold it.
type Recovery struct {
	opts    RecoveryOptions
	poll    poller[[]zfs.Dataset]
	cursor  int
	browser *recoverWindow // the filesystem opened; nil before enter
	focus   bool           // keys go to the browser
	geo     geometry       // layout of the last render, for the mouse
	set     *config.Config
}

// NewRecovery returns the Recovery view.
func NewRecovery(src RecoverySource, o RecoveryOptions, settings *config.Config, now func() time.Time) *Recovery {
	settings = settingsOr(settings)
	o.Source = src
	return &Recovery{opts: o, set: settings, poll: poller[[]zfs.Dataset]{Read: src.Datasets, Interval: settings.Refresh.Datasets, Now: now, Slow: true, Limits: &settings.Limits}}
}

// Name implements ui.Screen.
func (r *Recovery) Name() string { return "Recovery" }

// Number implements ui.Numbered.
func (r *Recovery) Number() int { return recoveryView }

// Framed implements ui.Framed: the list and the browser are panels.
func (r *Recovery) Framed() bool { return true }

// Init implements ui.Screen.
func (r *Recovery) Init() tea.Cmd { return r.poll.Start() }

// Nested implements ui.Screen: esc goes back to the list first.
func (r *Recovery) Nested() bool { return r.focus }

// Status implements ui.Screen.
func (r *Recovery) Status() ui.Status {
	st := ui.Status{Refreshed: r.poll.Loaded, LastError: r.poll.LastErr}
	if fs := r.filesystems(); len(fs) > 0 {
		st.Figure = fmt.Sprintf("%d %s", len(fs), format.Plural(len(fs), "filesystem", "filesystems"))
	}
	return st
}

// Keys implements ui.Screen.
func (r *Recovery) Keys() []key.Binding {
	if r.focus && r.browser != nil {
		return r.browser.Keys()
	}
	return append([]key.Binding{keys.As(keys.Select, "browse"), keys.Get(keys.Refresh)}, listKeys()...)
}

// filesystems are the listed filesystems, volumes left out.
func (r *Recovery) filesystems() []zfs.Dataset {
	var out []zfs.Dataset
	for _, d := range r.poll.Data {
		if d.Type == zfs.Filesystem {
			out = append(out, d)
		}
	}
	return out
}

// Update implements ui.Screen.
func (r *Recovery) Update(msg tea.Msg) (ui.Screen, tea.Cmd) {
	if cmd, updated := r.poll.Handle(msg); cmd != nil || updated {
		r.cursor = max(min(r.cursor, len(r.filesystems())-1), 0)
		return r, cmd
	}
	switch msg := msg.(type) {
	case ui.RecoverFilesMsg:
		return r, tea.Batch(r.open(msg.Dataset), switchView(recoveryView))
	case ui.ConfigMsg:
		r.opts.Limit, r.opts.Hide = msg.Config.Recovery.Snapshots, msg.Config.Recovery.Hide
	case ui.ChangedMsg: // a restore ran: read the folder again, the cursor kept
		if r.browser != nil {
			r.browser.versions = nil
			return r, r.browser.read(r.browser.rel, r.browser.selectedName())
		}
	case tea.KeyPressMsg:
		return r, r.key(msg)
	case ui.ClickMsg:
		return r, r.click(msg)
	case ui.ScrollMsg:
		if r.focus && r.browser != nil {
			return r, r.toBrowser(msg)
		}
		r.cursor = max(min(r.cursor+msg.Delta, len(r.filesystems())-1), 0)
		return r, nil
	}
	if r.browser != nil {
		return r, r.toBrowser(msg)
	}
	return r, nil
}

// open browses filesystem ds and gives it the keys.
func (r *Recovery) open(ds string) tea.Cmd {
	for i, d := range r.filesystems() {
		if d.Name == ds {
			r.cursor = i
		}
	}
	r.browser = &recoverWindow{ds: ds, src: r.opts.Source, opts: r.opts, loading: true}
	r.focus = true
	return r.browser.start
}

// toBrowser gives msg to the browser; when it closes, the list has the
// keys again.
func (r *Recovery) toBrowser(msg tea.Msg) tea.Cmd {
	m, cmd := r.browser.Update(msg)
	if m == nil {
		r.focus = false
	}
	return cmd
}

func (r *Recovery) key(msg tea.KeyPressMsg) tea.Cmd {
	if r.focus && r.browser != nil {
		return r.toBrowser(msg)
	}
	fs := r.filesystems()
	switch {
	case key.Matches(msg, keys.Get(keys.Down)):
		r.cursor = min(r.cursor+1, max(len(fs)-1, 0))
	case key.Matches(msg, keys.Get(keys.Up)):
		r.cursor = max(r.cursor-1, 0)
	case key.Matches(msg, keys.Get(keys.First)):
		r.cursor = 0
	case key.Matches(msg, keys.Get(keys.Last)):
		r.cursor = max(len(fs)-1, 0)
	case key.Matches(msg, keys.Get(keys.Refresh)):
		return r.poll.Refresh()
	case key.Matches(msg, keys.Get(keys.Select), keys.Get(keys.Right)) && r.cursor < len(fs):
		return r.open(fs[r.cursor].Name)
	}
	return nil
}

// click selects a filesystem, opens it on a second click, or goes to the
// browser.
func (r *Recovery) click(msg ui.ClickMsg) tea.Cmd {
	left, _ := r.geo.detail()
	inBrowser := r.geo.split && msg.X >= left || !r.geo.split && r.focus
	if inBrowser && r.browser != nil {
		r.focus = true
		return r.toBrowser(ui.ClickMsg{X: msg.X - left - 1, Y: msg.Y - 1})
	}
	r.focus = false
	i := msg.Y - 2 // the border and the header
	fs := r.filesystems()
	switch {
	case i < 0 || i >= len(fs):
	case i == r.cursor:
		return r.open(fs[i].Name)
	default:
		r.cursor = i
	}
	return nil
}

// Render implements ui.Screen: the list and the browser side by side on
// a wide terminal, else the one with the keys.
func (r *Recovery) Render(d ui.Display, width, height int) string {
	split := width >= r.set.UI.SplitFrom
	var out string
	out, r.geo = splitPanels(d, width, height, split, r.focus && r.browser != nil, r.listPanel, r.filesPanel)
	return out
}

// filesPanel is the browser, or what to do before one is open.
func (r *Recovery) filesPanel(d ui.Display, width, height int, focused bool) string {
	if r.browser == nil {
		return ui.Panel{Title: "Files", Focused: focused}.Render(d, d.Palette.Style(theme.Muted).Render("enter browses the selected filesystem."), width, height)
	}
	r.browser.blur = !focused
	return r.browser.Render(d, width, height)
}

// listPanel lists the filesystems with what their snapshots hold.
func (r *Recovery) listPanel(d ui.Display, width, height int, focused bool) string {
	iw, ih := ui.Inner(width, height)
	muted, accent := d.Palette.Style(theme.Muted), d.Palette.Style(theme.Accent).Bold(true)
	fs := r.filesystems()
	var lines []string
	switch {
	case r.poll.Loaded.IsZero():
		lines = loadingLines(d, r.poll.LastErr, "filesystems")
	case len(fs) == 0:
		lines = []string{"No filesystems."}
	default:
		nameCol := max(iw-18, 10)
		lines = append(lines, muted.Render(fmt.Sprintf("  %-*s %14s", nameCol, "NAME", "SNAPSHOT SPACE")))
		first := max(r.cursor-(ih-2), 0)
		for i := first; i < len(fs) && len(lines) < ih; i++ {
			mark := "  "
			if i == r.cursor {
				mark = accent.Render(">") + " "
			}
			n, _ := fs[i].Properties.Number("usedbysnapshots")
			held := format.Size(n, d.Exact)
			lines = append(lines, mark+fmt.Sprintf("%-*s %14s", nameCol, ansi.Truncate(termtext.New(fs[i].Name).Display(), nameCol, "…"), held))
		}
	}
	return ui.Panel{Title: "Filesystems", Focused: focused}.Render(d, strings.Join(lines, "\n"), width, height)
}

// Selection implements ui.Selector: the file or folder selected in the
// browser, to restore with a.
func (r *Recovery) Selection() (ui.Target, bool) {
	if !r.focus || r.browser == nil {
		return ui.Target{}, false
	}
	return r.browser.selection()
}

// Selects implements ui.Selects: only the browser has a selection.
func (r *Recovery) Selects() bool { return r.focus && r.browser != nil }

// NoChangeReason implements ui.Reasoner.
func (r *Recovery) NoChangeReason() string {
	if r.Selects() {
		return "No other version in the snapshots."
	}
	return ""
}
