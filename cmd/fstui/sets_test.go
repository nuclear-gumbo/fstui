// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/ui"
)

type stubScreen struct{ name string }

func (s stubScreen) Init() tea.Cmd                       { return nil }
func (s stubScreen) Name() string                        { return s.name }
func (s stubScreen) Keys() []key.Binding                 { return nil }
func (s stubScreen) Nested() bool                        { return false }
func (s stubScreen) Update(tea.Msg) (ui.Screen, tea.Cmd) { return s, nil }
func (s stubScreen) Render(ui.Display, int, int) string  { return s.name }
func (s stubScreen) Status() ui.Status                   { return ui.Status{} }

// Both backends: a set each, shown first as ui.storage says; auto takes
// the one with something to show, ZFS first. One backend: no sets.
func TestViewSets(t *testing.T) {
	zfs, btr, shared := []ui.Screen{stubScreen{"Pools"}}, []ui.Screen{stubScreen{"Filesystems"}}, []ui.Screen{stubScreen{"Config"}}
	for _, c := range []struct {
		storage          string
		hasZFS, hasBtrfs bool
		first            int
	}{
		{config.StorageAuto, true, true, 0},
		{config.StorageAuto, false, true, 1},
		{config.StorageAuto, false, false, 0},
		{config.StorageBtrfs, true, true, 1},
		{config.StorageZFS, false, true, 0},
	} {
		screens, sets, first := viewSets(opened{screens: zfs, btrfs: btr, hasZFS: c.hasZFS, hasBtrfs: c.hasBtrfs}, c.storage, shared)
		if len(sets) != 2 || len(screens) != 1 || first != c.first {
			t.Errorf("%+v: %d sets, %d screens, first %d", c, len(sets), len(screens), first)
		}
	}
	screens, sets, _ := viewSets(opened{btrfs: btr, hasBtrfs: true}, config.StorageZFS, shared)
	if len(sets) != 0 || len(screens) != 2 || screens[0].Name() != "Filesystems" {
		t.Errorf("Btrfs only: %d sets, %v", len(sets), screens)
	}
}
