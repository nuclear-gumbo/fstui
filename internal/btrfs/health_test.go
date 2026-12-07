// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"slices"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/problem"
)

func kinds(ps []problem.Problem) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Kind+"/"+p.Severity.String())
	}
	slices.Sort(out)
	return out
}

// Each recorded filesystem, with what upstream would call wrong in it.
func TestHealthOnRecordings(t *testing.T) {
	for scenario, want := range map[string][]string{
		"raid1":        nil,
		"single":       nil,
		"raid5":        {"btrfs_parity_data/warning"},
		"raid5meta":    {"btrfs_parity_data/warning", "btrfs_parity_metadata/error"},
		"two-profiles": {"btrfs_profiles/warning"},
	} {
		sys, _ := scenarioSys(t, scenario)
		fss, err := ReadFilesystems(sys)
		if err != nil || len(fss) != 1 {
			t.Fatalf("%s: %v, %d", scenario, err, len(fss))
		}
		if got := kinds(Health(fss[0])); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", scenario, got, want)
		}
	}
}

func TestHealthDevicesAndMounts(t *testing.T) {
	f := Filesystem{
		UUID: "u", Devices: []Device{{ID: 1}, {ID: 2, Missing: true, Errors: ErrorCounters{Read: 3, Corruption: 1}}},
		Mounts: []Mount{{Degraded: true}},
	}
	got := Health(f)
	if k := kinds(got); !slices.Equal(k, []string{"btrfs_degraded/error", "btrfs_device_errors/warning", "btrfs_missing/error"}) {
		t.Fatalf("%v", k)
	}
	for _, p := range got {
		if p.Kind == "btrfs_device_errors" && p.Text != "u: device 2 has 3 read errors, 1 corruption error" {
			t.Errorf("%q", p.Text)
		}
	}
	// A balance converting profiles has two for a while: not a problem.
	conv := Filesystem{UUID: "u", Exclusive: "balance", Space: Space{Data: Allocation{Profiles: []ProfileSpace{{Profile: "single"}, {Profile: "raid1"}}}}}
	if len(Health(conv)) != 0 {
		t.Errorf("%v", Health(conv))
	}
}
