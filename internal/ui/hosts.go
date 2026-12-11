// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"context"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui/keys"
)

// HostEntry is one line of the host list.
type HostEntry struct {
	Name        string // what --host takes; the machine fstui runs on is "local"
	Destination string // where ssh connects; empty for this machine
	Cluster     string // the Proxmox VE cluster it was found in, or ""
	// ListedBy is the remote host whose cluster file named this node,
	// or "". Such a node is the other host's word: fstui shows it but
	// connects only when the user chooses it.
	ListedBy string
	KeyFile  string // the key to log in with, for a host not yet saved; else from the settings
	Current  bool   // the host fstui shows now
}

// HostLister fills the host list: the hosts known without connecting,
// and then, a host at a time, what each holds. Both take the settings
// as they are now, so a host saved in the Config view is listed at once.
type HostLister struct {
	Entries func(cfg config.Config) []HostEntry
	// Status reads one host: a line on its pools ("3 pools, 1 DEGRADED")
	// or why it could not be read, and the other nodes of its Proxmox
	// VE cluster, if it is in one. It runs outside the UI goroutine.
	Status func(ctx context.Context, cfg config.Config, e HostEntry) (string, []HostEntry)
}

// SwitchHostMsg asks fstui to show another host: the program ends and
// starts again on it (see Model.Next).
type SwitchHostMsg struct{ Host HostEntry }

type hostStatusMsg struct {
	list  *hostList
	name  string
	text  string
	found []HostEntry
}

// hostList is the modal H opens.
type hostList struct {
	lister  HostLister
	cfg     config.Config
	entries []HostEntry
	status  map[string]string
	cursor  int
	rows    []int // the entry on each line drawn, -1 for none (for clicks)
}

func openHosts(l HostLister, cfg config.Config) (Modal, tea.Cmd) {
	h := &hostList{lister: l, cfg: cfg, entries: l.Entries(cfg), status: map[string]string{}}
	return h, h.read(h.entries)
}

// read asks each host for its status at the same time.
func (h *hostList) read(es []HostEntry) tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(es))
	cfg := h.cfg
	for _, e := range es {
		cmds = append(cmds, func() tea.Msg {
			text, found := h.lister.Status(context.Background(), cfg, e)
			return hostStatusMsg{list: h, name: e.Name, text: text, found: found}
		})
	}
	return tea.Batch(cmds...)
}

func (h *hostList) Busy() bool { return false }

// Dismissible implements Dismissible: the list holds nothing typed.
func (h *hostList) Dismissible() bool { return true }

func (h *hostList) Keys() []key.Binding {
	return []key.Binding{keys.As(keys.Select, "show this host"), keys.As(keys.Down, "next"), keys.As(keys.Up, "previous"), keys.As(keys.Back, "close")}
}

func (h *hostList) Update(msg tea.Msg) (Modal, tea.Cmd) {
	switch msg := msg.(type) {
	case hostStatusMsg:
		if msg.list != h {
			return h, nil
		}
		h.status[msg.name] = msg.text
		for _, f := range msg.found {
			if !slices.ContainsFunc(h.entries, func(e HostEntry) bool { return e.Name == f.Name }) {
				h.entries = append(h.entries, f)
			}
		}
		h.sort()
		return h, nil
	case ScrollMsg:
		h.cursor = max(min(h.cursor+msg.Delta, len(h.entries)-1), 0)
	case ClickMsg:
		if msg.Y < len(h.rows) && h.rows[msg.Y] >= 0 {
			if i := h.rows[msg.Y]; i != h.cursor {
				h.cursor = i
				return h, nil
			}
			return h.choose()
		}
	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, keys.Get(keys.Back), keys.Get(keys.Hosts)):
			return nil, nil
		case key.Matches(msg, keys.Get(keys.Down)):
			h.cursor = min(h.cursor+1, len(h.entries)-1)
		case key.Matches(msg, keys.Get(keys.Up)):
			h.cursor = max(h.cursor-1, 0)
		case key.Matches(msg, keys.Get(keys.Select)):
			return h.choose()
		}
	}
	return h, nil
}

// choose shows the host under the cursor; the one shown now just closes
// the list.
func (h *hostList) choose() (Modal, tea.Cmd) {
	if e := h.entries[h.cursor]; !e.Current {
		return nil, func() tea.Msg { return SwitchHostMsg{Host: e} }
	}
	return nil, nil
}

// sort keeps this machine and the configured hosts first, in their
// order, then each cluster's nodes by name; the cursor stays on its
// host.
func (h *hostList) sort() {
	at := h.entries[h.cursor].Name
	slices.SortStableFunc(h.entries, func(a, b HostEntry) int {
		if c := strings.Compare(a.Cluster, b.Cluster); c != 0 || a.Cluster == "" {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	h.cursor = slices.IndexFunc(h.entries, func(e HostEntry) bool { return e.Name == at })
}

func (h *hostList) Render(d Display, width, height int) string {
	w := min(width, maxHostListWidth)
	iw, _ := Inner(w, height)
	muted, accent := d.Palette.Style(theme.Muted), d.Palette.Style(theme.Accent)
	nameCol := 0
	for _, e := range h.entries {
		nameCol = max(nameCol, len(e.Name))
	}
	var lines []string
	h.rows = h.rows[:0]
	group := "\x00"
	for i, e := range h.entries {
		if e.Cluster != group {
			if group = e.Cluster; group != "" {
				lines = append(lines, "", muted.Render("Proxmox VE cluster "+termtext.New(group).Display()))
				h.rows = append(h.rows, -1, -1)
			}
		}
		marker := "  "
		if i == h.cursor {
			marker = accent.Render(">") + " "
		}
		status, ok := h.status[e.Name]
		switch {
		case !ok && e.ListedBy != "":
			status = "listed by " + e.ListedBy + "; not read until chosen"
		case !ok:
			status = "reading…"
		}
		if e.Current {
			status = "shown now; " + status
		}
		line := marker + pad(nameCol, e.Name) + "  " + muted.Render(termtext.New(status).Display())
		lines = append(lines, fit(line, iw))
		h.rows = append(h.rows, i)
	}
	lines = append(lines, "", muted.Render(fit("Hosts are reached over SSH; the Config view's Hosts tab adds them.", iw)))
	return Panel{Title: "Hosts", Focused: true}.Render(d, strings.Join(lines, "\n"), w, min(height, len(lines)+2))
}

// maxHostListWidth keeps the list readable on a wide terminal.
const maxHostListWidth = 100
