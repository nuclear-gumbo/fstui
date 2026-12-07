// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// What fstui check measures of the recorded filesystems.
func TestMeasureOnRecordings(t *testing.T) {
	for scenario, want := range map[string]map[string]float64{
		"raid1":        {MetricMissing: 0, MetricDeviceErrors: 0, MetricParityMetadata: 0, MetricProfiles: 0},
		"degraded":     {MetricMissing: 1, MetricParityMetadata: 0},
		"raid5meta":    {MetricParityMetadata: 1},
		"two-profiles": {MetricProfiles: 1},
	} {
		m := Measure(readScenario(t, scenario))
		for k, v := range want {
			if got, ok := m.Numbers[k]; !ok || got != v {
				t.Errorf("%s: %s = %v (%v), want %v", scenario, k, got, ok, v)
			}
		}
		if _, ok := m.Numbers[MetricMetadataRoom]; ok {
			t.Errorf("%s: room measured without device sizes", scenario)
		}
	}
	if d := Measure(readScenario(t, "degraded")).Details[MetricMissing]; d != ": device 2 missing" {
		t.Errorf("%q", d)
	}
}

// Room for metadata: over 50 GiB, the unallocated space per device plus
// two; device errors with what they were.
func TestMeasureSpaceAndErrors(t *testing.T) {
	dev := func(id uint64, e ErrorCounters) Device {
		return Device{ID: id, Errors: e, HasInfo: true, Info: DevInfo{Size: 100 << 30, Allocated: 98 << 30}}
	}
	f := Filesystem{UUID: "u", Label: termtext.New("data"), Devices: []Device{dev(1, ErrorCounters{}), dev(2, ErrorCounters{Read: 3})}}
	m := Measure(f)
	if m.Subject != "data" || m.Numbers[MetricMetadataRoom] != float64(1<<30) || m.Numbers[MetricDeviceErrors] != 3 ||
		m.Details[MetricDeviceErrors] != " (device 2: 3 read errors)" {
		t.Errorf("%+v", m)
	}
}
