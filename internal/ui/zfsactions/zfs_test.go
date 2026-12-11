// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package zfsactions

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/tune"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/zfs/plan"
)

func render(m ui.Modal) string {
	d := ui.Display{Palette: theme.Resolve(theme.Theme{}, true, colorprofile.ASCII, nil)}
	return ansi.Strip(m.Render(d, 100, 30))
}

// Menu letters must not be keys the menu uses to move or close, or the
// change can only be reached with the arrows.
func TestOfferKeysDoNotCollideWithMenuKeys(t *testing.T) {
	offers := ZFSOffers(plan.Builder{}, time.Now)
	reserved := map[string]bool{"j": true, "k": true, "q": true, "g": true, "G": true, " ": true}
	for _, kind := range []string{"filesystem", "volume", "snapshot", "pool", "pools", "device", "arc"} {
		_, list := offers(ui.Target{Backend: "zfs", Kind: kind, Names: []string{"tank/a@1"}, Parent: "tank"})
		seen := map[string]string{}
		for _, o := range list {
			if reserved[o.Key] {
				t.Errorf("%s: %q uses %q, which the menu uses to move or close", kind, o.Name, o.Key)
			}
			if other, dup := seen[o.Key]; dup {
				t.Errorf("%s: %q and %q share %q", kind, other, o.Name, o.Key)
			}
			seen[o.Key] = o.Name
		}
	}
}

func TestBatchMenuOffersOnlyWhatAppliesToSeveral(t *testing.T) {
	title, list := ZFSOffers(plan.Builder{}, time.Now)(ui.Target{Backend: "zfs", Kind: "snapshot", Names: []string{"tank/a@1", "tank/a@2"}})
	var keys []string
	for _, o := range list {
		keys = append(keys, o.Key)
	}
	if title != "2 snapshots" || strings.Join(keys, "") != "huds" {
		t.Fatalf("title %q, offers %q", title, keys)
	}
	title, list = ZFSOffers(plan.Builder{}, time.Now)(ui.Target{Backend: "zfs", Kind: "filesystem", Names: []string{"tank/a", "tank/b"}})
	if title != "2 datasets" || len(list) != 1 || list[0].Op != mutate.SnapshotCreate {
		t.Fatalf("datasets: %q, %+v", title, list)
	}
}

// docs/keys.md lists every change menu letter with the menu's own name for
// it, so the reference cannot drift from the menus.
func TestKeysDocListsEveryOffer(t *testing.T) {
	doc, err := os.ReadFile("../../../docs/keys.md")
	if err != nil {
		t.Fatal(err)
	}
	offers := ZFSOffers(plan.Builder{}, time.Now)
	for _, tg := range []ui.Target{
		{Kind: "pool", Names: []string{"tank"}},
		{Kind: "pools", Names: []string{"pools"}},
		{Kind: "device", Names: []string{"/dev/sda"}, Parent: "tank"},
		{Kind: "filesystem", Names: []string{"tank/a"}},
		{Kind: "filesystem", Names: []string{"tank/a", "tank/b"}},
		{Kind: "volume", Names: []string{"tank/v"}},
		{Kind: "snapshot", Names: []string{"tank/a@1"}},
		{Kind: "snapshot", Names: []string{"tank/a@1", "tank/a@2"}},
		{Kind: "arc", Names: []string{"arc"}},
	} {
		tg.Backend = "zfs"
		_, list := offers(tg)
		for _, o := range list {
			if row := "| `" + o.Key + "` | " + o.Name + " |"; !strings.Contains(string(doc), row) {
				t.Errorf("docs/keys.md lacks %q (%s)", row, tg.Kind)
			}
		}
	}
}

// The Tune tab's selection carries the changes its findings point to.
func TestTuneOffers(t *testing.T) {
	names := []string{
		"tank",
		tune.Change{Kind: "property", Dataset: "tank/db", Name: "recordsize", Value: "16K"}.Encode(),
		tune.Change{Kind: "property", Dataset: "tank/media", Name: "compression", Value: "lz4"}.Encode(),
		tune.Change{Kind: "param", Name: "zfs_prefetch_disable", Value: "1"}.Encode(),
		tune.Change{Kind: "arc"}.Encode(),
		"not a change",
	}
	title, offers := ZFSOffers(plan.Builder{}, time.Now)(ui.Target{Backend: "zfs", Kind: "tune", Names: names})
	var got []string
	for _, o := range offers {
		got = append(got, o.Key+" "+o.Name)
	}
	want := "r Set recordsize=16K on tank/db|c Set compression=lz4 on tank/media|p Set zfs_prefetch_disable to 1 Until Reboot|s Set ARC Limits Now"
	if strings.Join(got, "|") != want || !strings.Contains(title, "tank") {
		t.Errorf("%q: %q", title, got)
	}
}
