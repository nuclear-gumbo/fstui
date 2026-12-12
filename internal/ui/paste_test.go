// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/config"
)

// A destination pasted into a field lands whole, without the trailing
// newline finishing the form; a paste where nothing takes text is
// dropped, not run as keys.
func TestPasteIntoField(t *testing.T) {
	h, _ := hostsTab(t, "theme: nord\n", nil)
	s := NewSettings(h.file, nil, h.cfg, nil, config.Load, nil)
	cfgView := NewConfig(s, NewSchedules(nil, "", time.Minute, time.Now)).WithHosts(h)
	cfgView.tab = tabHosts
	m := sized(newModel(colorprofile.ASCII, cfgView), 120, 40)
	m = step(t, m, k("a"))
	if h.form == nil {
		t.Fatal("no form")
	}
	h.form.cursor = 1 // Destination
	const dest = "root@pve1.example.org"
	m = step(t, m, tea.PasteMsg{Content: dest + "\n"})
	if h.form == nil || h.form.values["destination"] != dest {
		t.Fatalf("destination %q, form open %v", h.form.values["destination"], h.form != nil)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, dest) {
		t.Errorf("the pasted destination is not shown:\n%s", view)
	}
	h.form = nil
	step(t, m, tea.PasteMsg{Content: "ad"})
	if h.form != nil || h.message != "" {
		t.Errorf("a paste outside a field acted: form %v, message %q", h.form != nil, h.message)
	}
}

func step(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	next, _ := m.Update(msg)
	out, ok := next.(Model)
	if !ok {
		t.Fatalf("Update returned %T", next)
	}
	return out
}
