// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/events"
	"github.com/nuclear-gumbo/fstui/internal/problem"
)

// The measures fstui check takes of a Btrfs filesystem (config.Metrics).
const (
	MetricMissing      = "btrfs_missing"       // devices missing; 1 for a degraded mount
	MetricDeviceErrors = "btrfs_device_errors" // the devices' error counters, summed
	// MetricMetadataRoom is the unallocated space per device plus two,
	// which upstream asks to be 1 GiB on a filesystem over 50 GiB;
	// measured only there.
	MetricMetadataRoom   = "btrfs_metadata_room"
	MetricParityMetadata = "btrfs_parity_metadata" // 1 when metadata or system is RAID5 or RAID6
	MetricProfiles       = "btrfs_profiles"        // types with two profiles, out of a balance
)

// CheckSource is fstui check on the Btrfs filesystems Reader reads.
type CheckSource struct {
	Reader *Reader
}

// Measures implements check.Source: one measure a filesystem, named by
// its label (or UUID).
func (s CheckSource) Measures(ctx context.Context, _ time.Time, _ map[string]bool) ([]problem.Measure, error) {
	fss, err := s.Reader.Filesystems(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]problem.Measure, len(fss))
	for i, f := range fss {
		out[i] = Measure(f)
	}
	return out, nil
}

// Events implements check.Source: Btrfs has no event stream; what
// changes is in the measures.
func (CheckSource) Events(context.Context) ([]events.Event, int, error) { return nil, 0, nil }

// Measure is what fstui check measures of f.
func Measure(f Filesystem) problem.Measure {
	m := problem.Measure{Subject: f.Name(), Numbers: map[string]float64{}, Details: map[string]string{}}
	var missing []string
	for _, d := range f.Devices {
		if d.Missing {
			missing = append(missing, fmt.Sprint(d.ID))
		}
	}
	switch {
	case len(missing) > 0:
		m.Numbers[MetricMissing] = float64(len(missing))
		m.Details[MetricMissing] = ": device " + strings.Join(missing, ", ") + " missing"
	case f.Degraded():
		m.Numbers[MetricMissing] = 1
		m.Details[MetricMissing] = ": mounted degraded"
	default:
		m.Numbers[MetricMissing] = 0
	}
	var total uint64
	var parts []string
	for _, d := range f.Devices {
		if n := d.Errors.Total(); n > 0 {
			total += n
			parts = append(parts, fmt.Sprintf("device %d: %s", d.ID, errorText(d.Errors)))
		}
	}
	m.Numbers[MetricDeviceErrors] = float64(total)
	if len(parts) > 0 {
		m.Details[MetricDeviceErrors] = " (" + strings.Join(parts, "; ") + ")"
	}
	if size, ok := f.Size(); ok && size > largeFilesystem {
		if free, ok := f.Unallocated(); ok {
			m.Numbers[MetricMetadataRoom] = float64(free / uint64(len(f.Devices)+2))
		}
	}
	m.Numbers[MetricParityMetadata] = 0
	if parityProfile(f.Space.Metadata) != "" || parityProfile(f.Space.System) != "" {
		m.Numbers[MetricParityMetadata] = 1
	}
	mixed := 0
	if !strings.HasPrefix(f.Exclusive, "balance") {
		for _, a := range []Allocation{f.Space.Data, f.Space.Metadata, f.Space.System} {
			if len(a.Profiles) > 1 {
				mixed++
			}
		}
	}
	m.Numbers[MetricProfiles] = float64(mixed)
	return m
}
