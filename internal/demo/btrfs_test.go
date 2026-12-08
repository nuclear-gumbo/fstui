// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo

package demo

import (
	"testing"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/execute"
)

// The demo's filesystems read as a machine's do, and its scrubs and
// balances run, end, and are refused where btrfs would refuse them.
func TestBtrfs(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	b := NewBtrfs(func() time.Time { return now })
	fss, err := b.Reader().Filesystems(t.Context())
	if err != nil || len(fss) != 4 {
		t.Fatalf("%d, %v", len(fss), err)
	}
	names := map[string]btrfs.Filesystem{}
	for _, f := range fss {
		names[f.Name()] = f
		if len(f.Mounts) != 1 {
			t.Errorf("%s: mounts %+v", f.Name(), f.Mounts)
		}
	}
	if !names["photos"].Degraded() || names["home"].Degraded() {
		t.Error("photos is the degraded one")
	}
	if _, ok := names["home"].Size(); !ok {
		t.Error("no device sizes")
	}
	subs, err := b.Reader().Subvolumes(t.Context(), names["home"])
	if err != nil || len(subs) != 5 || !subs[2].Snapshot() {
		t.Errorf("%v, %v", subs, err)
	}
	argv := func(opts ...string) execute.Argv {
		return execute.Argv{Tool: execute.Btrfs, Options: opts, Operands: []string{"/home"}}
	}
	if _, err := b.Apply(argv("scrub", "start")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Apply(argv("scrub", "start")); err == nil {
		t.Error("a second scrub started")
	}
	if s, _ := b.Scrub(t.Context(), "/home"); s.State != btrfs.ScrubRunning {
		t.Errorf("%+v", s)
	}
	now = now.Add(demoScrub)
	if s, _ := b.Scrub(t.Context(), "/home"); s.State != btrfs.ScrubFinished {
		t.Errorf("%+v", s)
	}
	if _, err := b.Apply(argv("balance", "start", "--bg", "-dusage=0", "-musage=0")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Apply(argv("balance", "pause")); err != nil || b.exclusive("/home") != "balance paused" {
		t.Errorf("%v, %s", err, b.exclusive("/home"))
	}
	if _, err := b.Apply(argv("balance", "resume")); err != nil {
		t.Fatal(err)
	}
	now = now.Add(demoBalanceTime)
	if b.exclusive("/home") != "none" {
		t.Error("the balance did not end")
	}
	if _, err := b.Apply(argv("balance", "cancel")); err == nil {
		t.Error("cancelled nothing")
	}
}
