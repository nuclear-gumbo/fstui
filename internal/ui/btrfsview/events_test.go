// SPDX-License-Identifier: GPL-3.0-or-later

package btrfsview

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/ui/uitest"
)

// changing is a machine that changes between reads: a device of the
// RAID1 goes missing.
type changing struct {
	*btrfs.Reader
	reads int
}

func (c *changing) Filesystems(ctx context.Context) ([]btrfs.Filesystem, error) {
	fss, err := c.Reader.Filesystems(ctx)
	c.reads++
	if c.reads > 2 && err == nil { // after the first read of the Filesystems and Events views
		for i := range fss {
			if fss[i].Name() == "fstuitest_capraid1" {
				fss[i].Devices[1].Missing = true
				fss[i].Devices[0].Errors.Read = 2
			}
		}
	}
	return fss, err
}

func TestEventsAndDashboard(t *testing.T) {
	src := &changing{Reader: machine(t)}
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local)
	o := Options{Now: func() time.Time { return at }}
	fss, evs := newFilesystems(src, o), newEvents(src, o)
	dash := NewDashboard(fss, evs)
	load(t, fss) // the first reads: nothing changed yet
	load(t, evs)
	if !strings.Contains(ansi.Strip(evs.Render(display(), 100, 10)), "Nothing has changed") {
		t.Error(ansi.Strip(evs.Render(display(), 100, 10)))
	}
	// The next read of each: the change log, and what the dashboard shows.
	evs.Update(evs.poll.Start()())
	fss.Update(fss.poll.Start()())
	out := ansi.Strip(evs.Render(display(), 120, 10))
	for _, want := range []string{"error", "device 2 missing", "2 read errors more, 2 in all"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if evs.Status().Figure != "2 changes" {
		t.Errorf("%q", evs.Status().Figure)
	}
	uitest.Golden(t, ansi.Strip(dash.Render(display(), 120, 24)))
	if v := Views(src, o); v[0].Name() != "Dashboard" || v[7].Name() != "Events" {
		t.Errorf("%s, %s", v[0].Name(), v[7].Name())
	}
}
