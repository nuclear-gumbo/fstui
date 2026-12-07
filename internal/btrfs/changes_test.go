// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"slices"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

func texts(cs []Change) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Severity.String() + " " + c.Filesystem + ": " + c.Text
	}
	return out
}

func TestChanges(t *testing.T) {
	fs := func(uuid, excl string, devs ...Device) Filesystem {
		return Filesystem{UUID: uuid, Label: termtext.New(uuid), Exclusive: excl, Devices: devs}
	}
	dev := func(id uint64, missing bool, read uint64) Device {
		return Device{ID: id, Missing: missing, HasErrors: true, Errors: ErrorCounters{Read: read}}
	}
	before := []Filesystem{fs("a", "none", dev(1, false, 0), dev(2, false, 1)), fs("gone", "none")}
	after := []Filesystem{fs("a", "balance", dev(1, false, 3), dev(2, true, 1)), fs("new", "none")}
	got := texts(Changes(before, after))
	want := []string{
		"error a: device 2 missing",
		"warning a: device 1: 3 read errors more, 3 in all",
		"info a: balance started",
		"info new: mounted",
		"info gone: no longer mounted",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	if c := Changes(after, after); len(c) != 0 {
		t.Errorf("no change: %v", texts(c))
	}
	// Recorded: the degraded filesystem, from its healthy self.
	deg := readScenario(t, "degraded")
	healthy := deg
	healthy.Mounts = nil
	healthy.Devices = []Device{deg.Devices[0], {ID: 2, HasErrors: true}}
	if got := texts(Changes([]Filesystem{healthy}, []Filesystem{deg})); len(got) != 2 {
		t.Errorf("%q", got)
	}
}
