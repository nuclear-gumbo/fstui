// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/nuclear-gumbo/fstui/internal/problem"
)

// Change is something that changed in a filesystem between two reads.
// Btrfs keeps no event log a program can read (the kernel's messages
// are free text): fstui compares what sysfs says from one read to the
// next.
type Change struct {
	Filesystem string // its label, or UUID
	Severity   problem.Severity
	Text       string
}

// Changes lists what changed from before to after, by filesystem UUID:
// filesystems mounted or gone, devices missing or back, a degraded
// mount, error counters that grew, an operation started or ended.
func Changes(before, after []Filesystem) []Change {
	var out []Change
	old := map[string]Filesystem{}
	for _, f := range before {
		old[f.UUID] = f
	}
	seen := map[string]bool{}
	for _, f := range after {
		seen[f.UUID] = true
		b, ok := old[f.UUID]
		if !ok {
			out = append(out, Change{f.Name(), problem.Info, "mounted"})
			continue
		}
		out = append(out, deviceChanges(b, f)...)
		if f.Degraded() && !b.Degraded() {
			out = append(out, Change{f.Name(), problem.Error, "mounted degraded"})
		}
		if c, ok := exclusiveChange(f.Name(), b.Exclusive, f.Exclusive); ok {
			out = append(out, c)
		}
	}
	for _, f := range before {
		if !seen[f.UUID] {
			out = append(out, Change{f.Name(), problem.Info, "no longer mounted"})
		}
	}
	slices.SortStableFunc(out, func(a, b Change) int { return cmp.Compare(b.Severity, a.Severity) })
	return out
}

func deviceChanges(b, f Filesystem) []Change {
	var out []Change
	prev := map[uint64]Device{}
	for _, d := range b.Devices {
		prev[d.ID] = d
	}
	for _, d := range f.Devices {
		p, ok := prev[d.ID]
		switch {
		case !ok:
			out = append(out, Change{f.Name(), problem.Info, fmt.Sprintf("device %d added", d.ID)})
			continue
		case d.Missing && !p.Missing:
			out = append(out, Change{f.Name(), problem.Error, fmt.Sprintf("device %d missing", d.ID)})
		case !d.Missing && p.Missing:
			out = append(out, Change{f.Name(), problem.Info, fmt.Sprintf("device %d is back", d.ID)})
		}
		if grew := grown(p.Errors, d.Errors); d.HasErrors && p.HasErrors && grew.Total() > 0 {
			out = append(out, Change{
				f.Name(), problem.Warning,
				fmt.Sprintf("device %d: %s more, %d in all", d.ID, errorText(grew), d.Errors.Total()),
			})
		}
		delete(prev, d.ID)
	}
	for id := range prev {
		out = append(out, Change{f.Name(), problem.Info, fmt.Sprintf("device %d removed", id)})
	}
	return out
}

// grown is how much each counter grew; a counter reset is no growth.
func grown(a, b ErrorCounters) ErrorCounters {
	d := func(x, y uint64) uint64 {
		if y > x {
			return y - x
		}
		return 0
	}
	return ErrorCounters{d(a.Write, b.Write), d(a.Read, b.Read), d(a.Flush, b.Flush), d(a.Corruption, b.Corruption), d(a.Generation, b.Generation)}
}

// exclusiveChange says that the running operation changed: started,
// paused, ended.
func exclusiveChange(name, before, after string) (Change, bool) {
	idle := func(s string) bool { return s == "" || s == "none" }
	switch {
	case before == after:
		return Change{}, false
	case idle(before):
		return Change{name, problem.Info, after + " started"}, true
	case idle(after):
		return Change{name, problem.Info, before + " ended"}, true
	}
	return Change{name, problem.Info, before + " is now " + after}, true
}
