// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// clickTab clicks the first place the Hosts tab draws text.
func clickTab(t *testing.T, h *Hosts, text string) tea.Cmd {
	t.Helper()
	for y, l := range strings.Split(ansi.Strip(h.Render(asciiDisplay(false), 100, 40)), "\n") {
		if i := strings.Index(l, text); i >= 0 {
			return h.Update(ClickMsg{X: ansi.StringWidth(l[:i]), Y: y})
		}
	}
	t.Fatalf("%q not drawn:\n%s", text, ansi.Strip(h.Render(asciiDisplay(false), 100, 40)))
	return nil
}

// A host added and written with the mouse alone, past typing its name
// and destination: Done finishes the form, Write writes the file.
func TestHostsTabByMouse(t *testing.T) {
	h, file := hostsTab(t, "theme: nord\n", nil)
	h.Update(k("a"))
	clickTab(t, h, "Name")
	for _, r := range "pve1" {
		h.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	clickTab(t, h, "Destination")
	for _, r := range "root@pve1" {
		h.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	clickTab(t, h, " Done ")
	if h.form != nil || h.review == nil {
		t.Fatalf("Done: form %v, review %v, message %q", h.form != nil, h.review != nil, h.message)
	}
	if cmd := clickTab(t, h, " Write "); cmd == nil {
		t.Fatalf("Write wrote nothing: %s", h.message)
	}
	b, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(b), "root@pve1") {
		t.Fatalf("file %q, %v", b, err)
	}
	h.Update(k("a"))
	clickTab(t, h, " Cancel ")
	if h.form != nil {
		t.Error("Cancel left the form open")
	}
}
