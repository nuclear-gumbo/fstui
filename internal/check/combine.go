// SPDX-License-Identifier: GPL-3.0-or-later

package check

import (
	"context"
	"errors"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/events"
	"github.com/nuclear-gumbo/fstui/internal/problem"
)

// Combined checks several backends as one, ZFS and Btrfs: the measures
// of each, and the events of each. One that cannot be read does not
// hide the others: what was read comes back with the errors.
type Combined []Source

// Measures implements Source.
func (c Combined) Measures(ctx context.Context, now time.Time, need map[string]bool) ([]problem.Measure, error) {
	var out []problem.Measure
	var errs []error
	for _, s := range c {
		ms, err := s.Measures(ctx, now, need)
		out = append(out, ms...)
		errs = append(errs, err)
	}
	return out, errors.Join(errs...)
}

// Events implements Source; the event number is the highest any source
// gave (only ZFS numbers its events).
func (c Combined) Events(ctx context.Context) ([]events.Event, int, error) {
	var out []events.Event
	var errs []error
	last := 0
	for _, s := range c {
		evs, n, err := s.Events(ctx)
		out = append(out, evs...)
		last = max(last, n)
		errs = append(errs, err)
	}
	return out, last, errors.Join(errs...)
}
