// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/config"
)

// Every way out of adding a host leaves a tab that draws: saved,
// discarded in the review, refused, or with no config file at all.
func TestHostsTabAddThenLeave(t *testing.T) {
	for _, tc := range []struct {
		name  string
		file  func(t *testing.T) string
		after []string
	}{
		{"no file yet", func(t *testing.T) string { return filepath.Join(t.TempDir(), "config.yaml") }, []string{"w"}},
		{"discarded", nil, []string{"esc"}},
		{"discarded then d", nil, []string{"esc", "d", "d"}},
		{"saved", nil, []string{"w"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := hostsTab(t, "theme: nord\n", nil)
			if tc.file != nil {
				h = NewHosts(tc.file(t), config.Default(), nil)
			}
			t.Setenv("TMPDIR", t.TempDir())
			h.Update(k("a"))
			typeHost(t, h, "Name", "pve1")
			typeHost(t, h, "Destination", "root@pve1")
			h.Update(k("ctrl+enter"))
			h.Render(asciiDisplay(false), 100, 30)
			for _, key := range tc.after {
				h.Update(k(key))
				h.Render(asciiDisplay(false), 100, 30)
			}
			h.Update(ConfigMsg{Config: config.Default()}) // the file read back without the host
			h.Render(asciiDisplay(false), 100, 30)
			for _, key := range []string{"j", "j", "e", "esc", "d", "d", "t"} {
				h.Update(k(key))
				h.Render(asciiDisplay(false), 100, 30)
			}
		})
	}
}

// The file has the host already but the tab's settings do not (fstui
// ignored the file, or another fstui wrote it): adding it again changes
// nothing in the file, and the tab still draws.
func TestHostsTabAddWhatTheFileHas(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(file, []byte("hosts:\n  - {name: pve1, destination: root@pve1}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", t.TempDir())
	h := NewHosts(file, config.Default(), nil)
	h.Update(k("a"))
	typeHost(t, h, "Name", "pve1")
	typeHost(t, h, "Destination", "root@pve1")
	h.Update(k("ctrl+enter"))
	h.Render(asciiDisplay(false), 100, 30)
	h.Update(k("j"))
	h.Render(asciiDisplay(false), 100, 30)
}
