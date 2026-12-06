// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo

package demo

import (
	"slices"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/plan"
)

// The demo sends a dataset's snapshots into a new dataset, then the
// newer ones on top, as a real pool would; the copy has them all, with
// the same GUIDs, and the holds are gone.
func TestDemoTransfer(t *testing.T) {
	b, pl, _ := world(t)
	ctx := t.Context()
	pts, err := b.R.GUIDPoints(ctx, "tank/home")
	if err != nil {
		t.Fatal(err)
	}
	var snaps []string
	for _, p := range pts {
		if !p.Bookmark {
			snaps = append(snaps, p.Name)
		}
	}
	if len(snaps) < 2 {
		t.Fatalf("tank/home has %v", snaps)
	}
	p, err := b.Transfer(ctx, snaps[:1], "tank/copy", zfs.SendOptions{Compressed: true})
	run(t, pl, p, err)
	p, err = b.Transfer(ctx, snaps, "tank/copy", zfs.SendOptions{})
	if err == nil && len(p.Steps) == 0 {
		t.Fatalf("nothing held for the second transfer: %+v", p)
	}
	run(t, pl, p, err)
	got, err := b.R.GUIDPoints(ctx, "tank/copy")
	if err != nil || len(got) != len(snaps) {
		t.Fatalf("copy has %+v, %v", got, err)
	}
	for i, g := range got {
		if g.GUID != pts[slices.IndexFunc(pts, func(p zfs.GUIDPoint) bool { return p.Name == snaps[i] })].GUID {
			t.Errorf("%s has another GUID than %s", g.Name, snaps[i])
		}
	}
	holds, err := b.R.Holds(ctx, snaps)
	if err != nil {
		t.Fatal(err)
	}
	for s, tags := range holds {
		if slices.Contains(tags, plan.TransferHold) {
			t.Errorf("%s still held", s)
		}
	}
}
