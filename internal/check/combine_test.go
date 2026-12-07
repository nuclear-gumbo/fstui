// SPDX-License-Identifier: GPL-3.0-or-later

package check

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/events"
	"github.com/nuclear-gumbo/fstui/internal/problem"
)

type fixed struct {
	subject string
	err     error
	last    int
}

func (f fixed) Measures(context.Context, time.Time, map[string]bool) ([]problem.Measure, error) {
	if f.err != nil {
		return nil, f.err
	}
	return []problem.Measure{{Subject: f.subject}}, nil
}

func (f fixed) Events(context.Context) ([]events.Event, int, error) {
	return []events.Event{{ID: uint64(f.last)}}, f.last, nil
}

// A backend that fails does not hide the other's measures.
func TestCombined(t *testing.T) {
	boom := errors.New("boom")
	c := Combined{fixed{subject: "tank", last: 7}, fixed{subject: "data", err: boom}}
	ms, err := c.Measures(t.Context(), time.Now(), nil)
	if len(ms) != 1 || ms[0].Subject != "tank" || !errors.Is(err, boom) {
		t.Errorf("%+v, %v", ms, err)
	}
	evs, last, err := c.Events(t.Context())
	if len(evs) != 2 || last != 7 || err != nil {
		t.Errorf("%+v, %d, %v", evs, last, err)
	}
}
