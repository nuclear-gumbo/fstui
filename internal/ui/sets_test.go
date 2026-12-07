// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/ui/keys"
)

// twoSets is fstui with ZFS and Btrfs views and one shared view.
func twoSets(start int) (m Model, btrfs, shared *fakeScreen) {
	btrfs, shared = &fakeScreen{name: "Filesystems"}, &fakeScreen{name: "Plans"}
	s := Session{Host: termtext.New("host01"), Privilege: "root"}
	m = New(s, []Screen{shared}, Options{
		Profile: colorprofile.ASCII, Now: func() time.Time { return epoch }, StartSet: start,
		Sets: []Set{
			{Name: "ZFS", Key: keys.ZFSView, Screens: []Screen{&fakeScreen{name: "Pools"}, &fakeScreen{name: "Datasets"}}},
			{Name: "Btrfs", Key: keys.BtrfsView, Screens: []Screen{btrfs}},
		},
	})
	return sized(m, 100, 30), btrfs, shared
}

func bar(m Model) string { return ansi.Strip(strings.SplitN(m.View().Content, "\n", 2)[0]) }

// B and Z switch between the backends' views; the bar names the one
// shown; a view number both have is kept, and the shared views stay.
func TestViewSets(t *testing.T) {
	m, _, _ := twoSets(0)
	if b := bar(m); !strings.HasPrefix(b, " ZFS:") || !strings.Contains(b, "Pools") || strings.Contains(b, "Filesystems") || !strings.Contains(b, "Plans") {
		t.Fatalf("start: %q", b)
	}
	m, _ = press(t, m, "B")
	if b := bar(m); !strings.HasPrefix(b, " Btrfs:") || !strings.Contains(b, "Filesystems") || strings.Contains(b, "Pools") {
		t.Fatalf("after B: %q", b)
	}
	if m.screens[m.active].Name() != "Filesystems" {
		t.Errorf("view 1 not kept: %s", m.screens[m.active].Name())
	}
	m, _ = press(t, m, "Z")
	if b := bar(m); !strings.HasPrefix(b, " ZFS:") {
		t.Errorf("after Z: %q", b)
	}
	if n, _, _ := twoSets(1); !strings.HasPrefix(bar(n), " Btrfs:") {
		t.Errorf("ui.storage btrfs: %q", bar(n))
	}
}

// The set not shown still gets the replies and ticks its reads wait for.
func TestHiddenSetKeepsReading(t *testing.T) {
	m, btrfs, shared := twoSets(0)
	type reply struct{}
	m.Update(reply{})
	got := func(f *fakeScreen) bool {
		for _, g := range f.got {
			if _, ok := g.(reply); ok {
				return true
			}
		}
		return false
	}
	if !got(btrfs) || !got(shared) {
		t.Errorf("btrfs %v, shared %v", got(btrfs), got(shared))
	}
}

// With one backend there is no prefix and B does nothing.
func TestOneSet(t *testing.T) {
	m := sized(newModel(colorprofile.ASCII, &fakeScreen{name: "Pools"}), 100, 30)
	m, _ = press(t, m, "B")
	if b := bar(m); strings.Contains(b, "ZFS") || !strings.Contains(b, "Pools") {
		t.Errorf("%q", b)
	}
}
