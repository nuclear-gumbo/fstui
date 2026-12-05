// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
)

// window is a modal that may be running and may hold a secret.
type window struct{ busy, wiped bool }

func (w *window) Update(tea.Msg) (Modal, tea.Cmd) { return w, nil }
func (w *window) Render(Display, int, int) string { return "" }
func (w *window) Keys() []key.Binding             { return nil }
func (w *window) Busy() bool                      { return w.busy }
func (w *window) Wipe()                           { w.wiped = true }

// A window replaced by another is wiped; a running one is not replaced,
// or the change's result would be lost.
func TestOpenModalKeepsBusyAndWipesReplaced(t *testing.T) {
	m := New(Session{}, nil, Options{Profile: colorprofile.ASCII})
	running := &window{busy: true}
	m.modal = running
	out, _ := m.Update(OpenModalMsg{Modal: &window{}})
	m = out.(Model) //nolint:forcetypeassert // Update always returns Model
	if m.modal != running || running.wiped {
		t.Error("a running window was replaced or wiped")
	}
	idle := &window{}
	m.modal = idle
	next := &window{}
	out, _ = m.Update(OpenModalMsg{Modal: next})
	m = out.(Model) //nolint:forcetypeassert // as above
	if m.modal != next || !idle.wiped {
		t.Error("the replaced window was not wiped")
	}
}
