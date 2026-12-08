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
		if got := kinds(Health(fss[0], HealthOptions{UnallocatedPerDevice: 1 << 30})); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", scenario, got, want)
		}
	}
}

func TestHealthDevicesAndMounts(t *testing.T) {
	f := Filesystem{
		UUID: "u", Devices: []Device{{ID: 1}, {ID: 2, Missing: true, Errors: ErrorCounters{Read: 3, Corruption: 1}}},
		Mounts: []Mount{{Degraded: true}},
	}
	got := Health(f, HealthOptions{})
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
	if len(Health(conv, HealthOptions{})) != 0 {
		t.Errorf("%v", Health(conv, HealthOptions{}))
	}
}

// Upstream's rule: over 50 GiB, keep 1 GiB times the devices plus two
// unallocated. Smaller filesystems, and unknown sizes, are left alone.
func TestHealthUnallocated(t *testing.T) {
	dev := func(size, alloc uint64) Device {
		return Device{ID: 1, HasInfo: true, Info: DevInfo{Size: size, Allocated: alloc}}
	}
	o := HealthOptions{UnallocatedPerDevice: 1 << 30}
	for _, c := range []struct {
		devs []Device
		want bool
	}{
		{[]Device{dev(100<<30, 98<<30), dev(100<<30, 98<<30)}, false}, // 4 GiB left, 4 wanted
		{[]Device{dev(100<<30, 99<<30), dev(100<<30, 98<<30)}, true},  // 3 GiB left
		{[]Device{dev(40<<30, 40<<30)}, false},                        // small
		{[]Device{{ID: 1}}, false},                                    // size unknown
	} {
		got := kinds(Health(Filesystem{UUID: "u", Devices: c.devs}, o))
		if slices.Contains(got, "btrfs_unallocated/warning") != c.want {
			t.Errorf("%+v: %v", c.devs, got)
		}
	}
	full := Filesystem{UUID: "u", Devices: []Device{dev(100<<30, 100<<30)}}
	if len(Health(full, HealthOptions{})) != 0 {
		t.Error("0 is off")
	}
}

// Errors on several devices are one problem, naming each.
func TestHealthErrorsOnTwoDevices(t *testing.T) {
	f := Filesystem{UUID: "u", Devices: []Device{
		{ID: 1, Writeable: true, Errors: ErrorCounters{Read: 1}},
		{ID: 2, Writeable: true, Errors: ErrorCounters{Flush: 2, Corruption: 1}},
	}}
	got := Health(f, HealthOptions{})
	if len(got) != 1 || got[0].Text != "u: device 1 has 1 read error; device 2 has 2 flush errors, 1 corruption error" || got[0].State != "4" {
		t.Errorf("%+v", got)
	}
}

// A missing device's space is not unallocated space.
func TestUnallocatedLeavesOutMissing(t *testing.T) {
	f := Filesystem{Devices: []Device{
		{ID: 1, HasInfo: true, Info: DevInfo{Size: 100, Allocated: 40}},
		{ID: 2, Missing: true, HasInfo: true, Info: DevInfo{Size: 100, Allocated: 40}},
	}}
	if n, ok := f.Unallocated(); !ok || n != 60 {
		t.Errorf("%d, %v", n, ok)
	}
}
