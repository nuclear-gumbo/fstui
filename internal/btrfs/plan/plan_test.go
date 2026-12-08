// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package plan

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

type scrubs map[string]btrfs.ScrubState

func (s scrubs) Scrub(_ context.Context, mount string) (btrfs.ScrubStatus, error) {
	return btrfs.ScrubStatus{State: s[mount]}, nil
}

func fs(label, excl string, profile string) btrfs.Filesystem {
	a := btrfs.Allocation{Profiles: []btrfs.ProfileSpace{{Profile: profile}}}
	return btrfs.Filesystem{
		UUID: label + "-uuid", Label: termtext.New(label), Exclusive: excl,
		Mounts:  []btrfs.Mount{{Point: termtext.New("/mnt/" + label)}},
		Space:   btrfs.Space{Data: a, Metadata: a},
		Devices: []btrfs.Device{{ID: 1, HasInfo: true, Info: btrfs.DevInfo{Path: "/dev/sdb"}}, {ID: 2, Missing: true}},
	}
}

func builder(st scrubs, fss ...btrfs.Filesystem) Builder {
	return Builder{Read: func(context.Context) ([]btrfs.Filesystem, error) { return fss, nil }, Status: st}
}

func build(t *testing.T, b Builder, op mutate.Op, params map[string]string) *mutate.Plan {
	t.Helper()
	p, err := b.Build(t.Context(), op, params)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// The commands, exactly; a scrub's start leaves its child running.
func TestSteps(t *testing.T) {
	b := builder(scrubs{"/mnt/data": btrfs.ScrubAborted}, fs("data", "balance paused", "raid1"))
	for _, c := range []struct {
		op     mutate.Op
		params map[string]string
		want   string
		detach bool
	}{
		{mutate.BtrfsScrubStart, nil, "btrfs scrub start -- /mnt/data", true},
		{mutate.BtrfsScrubStart, map[string]string{ParamReadOnly: "true", ParamPriority: "normal"}, "btrfs scrub start -r -c 2 -n 4 -- /mnt/data", true},
		{mutate.BtrfsScrubStart, map[string]string{ParamDevice: "1"}, "btrfs scrub start -- /dev/sdb", true},
		{mutate.BtrfsScrubResume, nil, "btrfs scrub resume -- /mnt/data", true},
		{mutate.BtrfsScrubCancel, nil, "btrfs scrub cancel -- /mnt/data", false},
		{mutate.BtrfsBalanceStart, map[string]string{ParamData: "5", ParamMetadata: "0"}, "btrfs balance start --bg -dusage=5 -musage=0 -- /mnt/data", false},
		{mutate.BtrfsBalanceResume, nil, "btrfs balance resume -- /mnt/data", false},
		{mutate.BtrfsBalanceCancel, nil, "btrfs balance cancel -- /mnt/data", false},
	} {
		params := map[string]string{ParamUUID: "data-uuid"}
		for k, v := range c.params {
			params[k] = v
		}
		p := build(t, b, c.op, params)
		if len(p.Steps) != 1 || p.Steps[0].String() != c.want || p.Steps[0].Detached != c.detach {
			t.Errorf("%s %v: %v", c.op, c.params, p.Steps)
		}
		if p.Params[ParamUUID] != "data-uuid" || p.Baseline == nil || p.Recheck == nil {
			t.Errorf("%s: %+v", c.op, p)
		}
	}
}

// Blocked where btrfs would refuse or do nothing.
func TestBlocked(t *testing.T) {
	idle := builder(scrubs{"/mnt/data": btrfs.ScrubFinished}, fs("data", "none", "raid1"), fs("parity", "balance", "raid5"))
	a, err := idle.Availability(t.Context(), "data-uuid")
	avail := a.Reasons
	if err != nil {
		t.Fatal(err)
	}
	for op, want := range map[mutate.Op]string{
		mutate.BtrfsScrubStart: "", mutate.BtrfsBalanceStart: "",
		mutate.BtrfsScrubResume: "no scrub of data was cancelled", mutate.BtrfsScrubCancel: "no scrub of data is running",
		mutate.BtrfsBalancePause: "no balance", mutate.BtrfsBalanceResume: "no balance", mutate.BtrfsBalanceCancel: "no balance",
	} {
		if got := avail[op]; (want == "") != (got == "") || !strings.HasPrefix(got, want) {
			t.Errorf("%s: %q, want %q", op, got, want)
		}
	}
	pa, _ := idle.Availability(t.Context(), "parity-uuid")
	par := pa.Reasons
	if pa.DeviceScrub != "" {
		t.Errorf("one device of RAID5: %q", pa.DeviceScrub)
	}
	if !strings.Contains(par[mutate.BtrfsScrubStart], "one device at a time") || par[mutate.BtrfsBalancePause] != "" ||
		!strings.Contains(par[mutate.BtrfsBalanceStart], "busy: balance") {
		t.Errorf("%v", par)
	}
	if p := build(t, idle, mutate.BtrfsScrubStart, map[string]string{ParamUUID: "parity-uuid", ParamDevice: "1"}); len(p.Blocked) != 0 {
		t.Errorf("one device of RAID5: %v", p.Blocked)
	}
	root := idle
	root.Unprivileged = true
	if p := build(t, root, mutate.BtrfsBalanceStart, map[string]string{ParamUUID: "data-uuid", ParamData: "0", ParamMetadata: "0"}); !slices.Contains(p.Blocked, "Btrfs changes need root") {
		t.Errorf("%v", p.Blocked)
	}
}

func TestBadParams(t *testing.T) {
	b := builder(scrubs{}, fs("data", "none", "raid1"))
	for _, params := range []map[string]string{
		{ParamUUID: "nope"},
		{ParamUUID: "data-uuid", ParamData: "101", ParamMetadata: "0"},
		{ParamUUID: "data-uuid", ParamData: "x", ParamMetadata: "0"},
		{ParamUUID: "data-uuid", ParamDevice: "2"}, // missing
		{ParamUUID: "data-uuid", ParamDevice: "9"},
		{ParamUUID: "data-uuid", ParamPriority: "realtime"},
	} {
		op := mutate.BtrfsScrubStart
		if params[ParamData] != "" {
			op = mutate.BtrfsBalanceStart
		}
		if _, err := b.Build(t.Context(), op, params); err == nil {
			t.Errorf("%v accepted", params)
		}
	}
	if _, err := b.Build(t.Context(), mutate.ScrubStart, map[string]string{ParamUUID: "data-uuid"}); err == nil {
		t.Error("a ZFS op accepted")
	}
}

// A mount path that leads elsewhere blocks the change.
func TestWrongMountBlocks(t *testing.T) {
	b := builder(scrubs{}, fs("data", "none", "raid1"))
	b.CheckMount = func(string, string) error { return errors.New("/mnt/data is filesystem x now, not data-uuid") }
	p := build(t, b, mutate.BtrfsScrubStart, map[string]string{ParamUUID: "data-uuid"})
	if !slices.Contains(p.Blocked, "/mnt/data is filesystem x now, not data-uuid") {
		t.Errorf("%v", p.Blocked)
	}
}
