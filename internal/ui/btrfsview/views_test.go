// SPDX-License-Identifier: GPL-3.0-or-later

package btrfsview

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/btrfs/btrfstest"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/uitest"
)

var epoch = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func display() ui.Display {
	return ui.Display{Palette: theme.Resolve(theme.Theme{}, true, colorprofile.ASCII, nil), ASCII: true}
}

// machine is four recorded filesystems, one degraded and one with RAID5
// metadata, and subvolumes on the first.
func machine(t *testing.T) *btrfs.Reader {
	r := btrfstest.Reader(t, "raid1", "degraded", "raid5meta", "single")
	r.Devices = func(_, mount string, ids []uint64) (map[uint64]btrfs.DevInfo, error) {
		out := map[uint64]btrfs.DevInfo{}
		for _, id := range ids {
			out[id] = btrfs.DevInfo{Size: 1 << 30, Allocated: 100 << 20, Path: fmt.Sprintf("/dev/loop%d%s", id, mount[5:])}
		}
		return out, nil
	}
	r.List = func(_, mount, _ string) ([]btrfs.Subvolume, error) {
		if mount != "/mnt/raid1" {
			return nil, nil
		}
		at := time.Date(2026, 12, 1, 9, 30, 0, 0, time.Local)
		return []btrfs.Subvolume{
			{ID: 256, Path: termtext.New("home"), UUID: "u1", Created: at},
			{ID: 257, Path: termtext.New("snaps/home-1"), UUID: "u2", ParentUUID: "u1", ReadOnly: true, Created: at.Add(time.Hour)},
			{ID: 258, Path: termtext.New("snaps/old"), UUID: "u3", ParentUUID: "gone", ReadOnly: true, Created: at},
		}, btrfs.ErrPartial
	}
	return r
}

// load runs a screen's first read.
func load(t *testing.T, s ui.Screen) ui.Screen {
	t.Helper()
	msg := s.Init()()
	s, _ = s.Update(msg)
	if st := s.Status(); !st.LastError.IsEmpty() {
		t.Fatal(st.LastError.Display())
	}
	return s
}

func TestViewsGolden(t *testing.T) {
	src := machine(t)
	for _, s := range Views(src, Options{Now: func() time.Time { return epoch }})[1:6] { // the lists; dashboard and events in events_test.go
		t.Run(s.Name(), func(t *testing.T) {
			s = load(t, s)
			uitest.Golden(t, ansi.Strip(s.Render(display(), 120, 16)))
		})
	}
}

// What is wrong is said under the filesystems, the worst first; the
// state column agrees.
func TestFilesystemsStates(t *testing.T) {
	s := load(t, NewFilesystems(machine(t), Options{Now: time.Now}))
	out := ansi.Strip(s.Render(display(), 140, 30))
	for _, want := range []string{"DEGRADED", "ERROR", "metadata is RAID5", "mounted degraded", "/mnt/single"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if s.Status().Figure != "4 filesystems" {
		t.Errorf("%q", s.Status().Figure)
	}
}

// j moves the selection, and a read keeps it in range.
func TestListCursor(t *testing.T) {
	s := load(t, NewDevices(machine(t), Options{Now: time.Now}))
	s, _ = s.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	lines := strings.Split(ansi.Strip(s.Render(display(), 100, 10)), "\n")
	if !strings.HasPrefix(lines[2], ">") {
		t.Errorf("%q", lines)
	}
}

// statusFake answers as btrfs scrub status and balance status would.
type statusFake struct{}

func (statusFake) Scrub(_ context.Context, mount string) (btrfs.ScrubStatus, error) {
	switch mount {
	case "/mnt/raid1":
		return btrfs.ScrubStatus{State: btrfs.ScrubFinished, Started: time.Date(2026, 12, 1, 3, 0, 0, 0, time.Local), Duration: 95 * time.Minute, CsumErrors: 2, Corrected: 2}, nil
	case "/mnt/single":
		return btrfs.ScrubStatus{}, btrfs.ErrNeedsRoot
	}
	return btrfs.ScrubStatus{State: btrfs.ScrubRunning, Started: time.Date(2026, 12, 7, 11, 0, 0, 0, time.Local), Duration: time.Hour}, nil
}

func (statusFake) Balance(_ context.Context, mount string) (btrfs.BalanceStatus, error) {
	if mount == "/mnt/degraded" {
		return btrfs.BalanceStatus{Paused: true, Done: 3, Total: 5, Considered: 3, Left: 40}, nil
	}
	return btrfs.BalanceStatus{}, nil
}

func TestMaintenanceGolden(t *testing.T) {
	s := NewMaintenance(machine(t), statusFake{}, Options{Now: time.Now})
	load(t, s)
	uitest.Golden(t, ansi.Strip(s.Render(display(), 120, 8)))
	sel, isSel := s.(ui.Selector)
	if !isSel {
		t.Fatal("not a selector")
	}
	if tg, ok := sel.Selection(); !ok || tg.Backend != Backend || tg.Kind != "filesystem" || len(tg.Names) != 1 {
		t.Errorf("%+v", tg)
	}
}

// On another host, what needs the kernel says so and reads nothing.
func TestOtherHost(t *testing.T) {
	for _, s := range Views(machine(t), Options{Now: time.Now, OtherHost: true}) {
		out := strings.ReplaceAll(ansi.Strip(s.Render(display(), 100, 10)), "\n", " ")
		switch s.Name() {
		case "Subvolumes", "Snapshots", "Maintenance":
			if s.Init() != nil || !strings.Contains(out, "only on the machine it runs on") || !s.Status().Static {
				t.Errorf("%s: %q", s.Name(), out)
			}
		}
	}
}

// What was not read is said under the list, not left as an unexplained ?.
func TestMissingSaid(t *testing.T) {
	r := machine(t)
	r.Devices = nil // as on another host
	s := load(t, NewFilesystems(r, Options{Now: time.Now}))
	out := strings.ReplaceAll(ansi.Strip(s.Render(display(), 200, 30)), "\n", " ")
	if !strings.Contains(out, "fstuitest_capraid1: not read here, so shown as ?: device sizes") {
		t.Errorf("%s", out)
	}
}

// Expert mode hides advisory problems (RAID5 data), never the others.
func TestExpertHidesAdvice(t *testing.T) {
	c := config.Default()
	c.Expert = true
	s := load(t, NewFilesystems(machine(t), Options{Now: time.Now, Settings: &c}))
	out := strings.ReplaceAll(ansi.Strip(s.Render(display(), 200, 30)), "\n", " ")
	if strings.Contains(out, "not for production") || !strings.Contains(out, "metadata is RAID5") {
		t.Errorf("%s", out)
	}
}

// counting counts reads of a source.
type counting struct {
	Source
	fss, subs int
}

func (c *counting) Filesystems(ctx context.Context) ([]btrfs.Filesystem, error) {
	c.fss++
	return c.Source.Filesystems(ctx)
}

func (c *counting) Subvolumes(ctx context.Context, f btrfs.Filesystem) ([]btrfs.Subvolume, error) {
	c.subs++
	return c.Source.Subvolumes(ctx, f)
}

// Every view reading at once makes one read of the filesystems, and one
// of each filesystem's subvolumes.
func TestViewsShareReads(t *testing.T) {
	src := &counting{Source: machine(t)}
	for _, s := range Views(src, Options{Now: time.Now}) {
		if cmd := s.Init(); cmd != nil {
			s.Update(cmd())
		}
	}
	if src.fss != 1 || src.subs != 4 {
		t.Errorf("%d reads of the filesystems, %d of subvolumes", src.fss, src.subs)
	}
}
