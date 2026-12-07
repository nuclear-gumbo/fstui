// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"fmt"
	"strings"

	"github.com/nuclear-gumbo/fstui/internal/format"
	"github.com/nuclear-gumbo/fstui/internal/problem"
)

// Health is what is wrong with f, by upstream's own guidance
// (btrfs-progs Documentation: Status, RAID56; btrfs-filesystem(8)): a
// device missing or a degraded mount, RAID5 or RAID6 for metadata,
// device error counters above zero, RAID5 or RAID6 for data, two
// profiles for one type of data (a conversion that did not finish), and
// too little unallocated space for new metadata.
func Health(f Filesystem, o HealthOptions) []problem.Problem {
	h := health{f: f, name: f.Name(), o: o}
	h.devices()
	h.profiles()
	h.space()
	return h.out
}

// HealthOptions are the thresholds of Health.
type HealthOptions struct {
	// UnallocatedPerDevice is upstream's room for new metadata block
	// groups on a filesystem over 50 GiB: this much (1 GiB) times the
	// devices plus two (btrfs-balance(8), Adding new device). 0 is off.
	UnallocatedPerDevice uint64
}

// largeFilesystem is the size from which upstream's rule applies.
const largeFilesystem = 50 << 30

// UnallocatedWanted is the unallocated space upstream asks f to keep,
// and whether the rule applies (a size known, over 50 GiB, a threshold).
func (o HealthOptions) UnallocatedWanted(f Filesystem) (uint64, bool) {
	size, ok := f.Size()
	if !ok || size <= largeFilesystem || o.UnallocatedPerDevice == 0 {
		return 0, false
	}
	return o.UnallocatedPerDevice * uint64(len(f.Devices)+2), true
}

// health collects one filesystem's problems.
type health struct {
	f    Filesystem
	name string
	o    HealthOptions
	out  []problem.Problem
}

// space: less unallocated space than new metadata may need.
func (h *health) space() {
	want, ok := h.o.UnallocatedWanted(h.f)
	free, known := h.f.Unallocated()
	if !ok || !known || free >= want {
		return
	}
	h.add("btrfs_unallocated", "low", problem.Warning, false,
		fmt.Sprintf("%s unallocated, below %s: new metadata may not fit; a balance with usage filters frees some",
			format.Size(free, false), format.Size(want, false)))
}

func (h *health) add(kind, state string, sev problem.Severity, advisory bool, text string) {
	h.out = append(h.out, problem.Problem{
		Key: kind + ":" + h.f.UUID, State: state, Severity: sev, Advisory: advisory,
		Text: h.name + ": " + text, Subject: h.name, Kind: kind,
	})
}

// devices: missing, a degraded mount, error counters.
func (h *health) devices() {
	var missing []string
	for _, d := range h.f.Devices {
		if d.Missing {
			missing = append(missing, fmt.Sprint(d.ID))
		}
	}
	if len(missing) > 0 {
		h.add("btrfs_missing", strings.Join(missing, ","), problem.Error, false,
			fmt.Sprintf("device %s missing", strings.Join(missing, ", ")))
	}
	if h.f.Degraded() {
		h.add("btrfs_degraded", "degraded", problem.Error, false, "mounted degraded, a device is missing")
	}
	for _, d := range h.f.Devices {
		if n := d.Errors.Total(); n > 0 {
			h.add("btrfs_device_errors", fmt.Sprintf("%d:%d", d.ID, n), problem.Warning, false,
				fmt.Sprintf("device %d has %s", d.ID, errorText(d.Errors)))
		}
	}
}

// profiles: RAID5 or RAID6 where upstream advises against it, and two
// profiles for one type.
func (h *health) profiles() {
	types := []struct {
		kind string
		a    Allocation
	}{{"data", h.f.Space.Data}, {"metadata", h.f.Space.Metadata}, {"system", h.f.Space.System}}
	var parity, mixed []string
	for _, t := range types {
		if p := parityProfile(t.a); p != "" && t.kind != "data" {
			parity = append(parity, t.kind+" is "+strings.ToUpper(p))
		}
		if len(t.a.Profiles) > 1 {
			mixed = append(mixed, t.kind+" is "+profileNames(t.a))
		}
	}
	if len(parity) > 0 {
		h.add("btrfs_parity_metadata", strings.Join(parity, ","), problem.Error, false,
			strings.Join(parity, " and ")+"; upstream says never to use RAID5 or RAID6 for metadata (raid1 or raid1c3 instead)")
	}
	if p := parityProfile(h.f.Space.Data); p != "" {
		h.add("btrfs_parity_data", p, problem.Warning, true,
			fmt.Sprintf("data is %s, which upstream says is not for production use", strings.ToUpper(p)))
	}
	// A balance converting has two profiles for a while.
	if len(mixed) > 0 && !strings.HasPrefix(h.f.Exclusive, "balance") {
		h.add("btrfs_profiles", strings.Join(mixed, ","), problem.Warning, false,
			strings.Join(mixed, " and ")+", a conversion that did not finish (balance with convert to finish it)")
	}
}

// Name is the filesystem's label, or its UUID without one.
func (f Filesystem) Name() string {
	if l := f.Label.Display(); l != "" {
		return l
	}
	return f.UUID
}

func parityProfile(a Allocation) string {
	for _, p := range a.Profiles {
		if p.Profile == "raid5" || p.Profile == "raid6" {
			return p.Profile
		}
	}
	return ""
}

func profileNames(a Allocation) string {
	names := make([]string, len(a.Profiles))
	for i, p := range a.Profiles {
		names[i] = p.Profile
	}
	return strings.Join(names, " and ")
}

// errorText lists the counters above zero: "3 read errors, 1 corruption".
func errorText(e ErrorCounters) string {
	var parts []string
	for _, c := range []struct {
		n    uint64
		what string
	}{{e.Write, "write"}, {e.Read, "read"}, {e.Flush, "flush"}, {e.Corruption, "corruption"}, {e.Generation, "generation"}} {
		if c.n > 0 {
			s := "s"
			if c.n == 1 {
				s = ""
			}
			parts = append(parts, fmt.Sprintf("%d %s error%s", c.n, c.what, s))
		}
	}
	return strings.Join(parts, ", ")
}
