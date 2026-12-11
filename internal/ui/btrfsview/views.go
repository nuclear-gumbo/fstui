// SPDX-License-Identifier: GPL-3.0-or-later

package btrfsview

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/format"
	"github.com/nuclear-gumbo/fstui/internal/problem"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui"
)

func refreshFS(c config.Config) time.Duration   { return c.Refresh.Btrfs }
func refreshSubs(c config.Config) time.Duration { return c.Refresh.BtrfsSubvolumes }

// fsRow is a filesystem and what is wrong with it.
type fsRow struct {
	f        btrfs.Filesystem
	problems []problem.Problem
}

// NewFilesystems is the Filesystems view: each mounted filesystem, its
// state, profiles, space and mounts, and what is wrong below.
func NewFilesystems(src Source, o Options) ui.Screen { return newFilesystems(src, o) }

func newFilesystems(src Source, o Options) *list[fsRow] {
	settings := settingsOr(o.Settings)
	read := func(ctx context.Context) ([]fsRow, error) {
		fss, err := src.Filesystems(ctx)
		ho := healthOptions(*settings)
		rows := make([]fsRow, len(fss))
		for i, f := range fss {
			rows[i] = fsRow{f: f, problems: btrfs.Health(f, ho)}
		}
		return rows, err
	}
	return newList(&list[fsRow]{
		name: "Filesystems", noun: "filesystem", nouns: "filesystems", number: filesystemsView, interval: refreshFS,
		empty: "No Btrfs filesystem is mounted.",
		next:  mountedNext,
		columns: []column{
			{title: "LABEL", width: 16},
			{title: "STATE", width: len("DEGRADED")},
			{title: "PROFILES", width: len("raid1c3/raid1c4")},
			{title: "USED", width: sizeWidth, right: true},
			{title: "ALLOCATED", width: sizeWidth, right: true},
			{title: "SIZE", width: sizeWidth, right: true},
			{title: "DEVICES", width: len("DEVICES"), right: true},
			{title: "RUNNING", width: len("balance paused")},
			{title: "MOUNTED AT", path: true},
		},
		cells: func(d ui.Display, r fsRow) []string {
			f := r.f
			sp := f.Space
			word, tok := state(shown(r.problems, settings.Expert))
			running := f.Exclusive
			if running == "none" || running == "" {
				running = "-"
			}
			mounted := "-"
			if len(f.Mounts) > 0 {
				mounted = f.Mounts[0].Point.Display()
				if len(f.Mounts) > 1 {
					mounted += fmt.Sprintf(" (+%d)", len(f.Mounts)-1)
				}
			}
			size := "?"
			if n, ok := f.Size(); ok {
				size = format.Size(n, d.Exact)
			}
			return []string{
				f.Name(), d.Palette.Style(tok).Render(word), profiles(sp.Data) + "/" + profiles(sp.Metadata),
				format.Size(sp.Data.Used+sp.Metadata.Used+sp.System.Used, d.Exact),
				format.Size(sp.Data.Total+sp.Metadata.Total+sp.System.Total, d.Exact),
				size, fmt.Sprint(len(f.Devices)), running, mounted,
			}
		},
		below: func(d ui.Display, rows []fsRow, width int) []string {
			return problemLines(d, rows, width, settings.Expert)
		},
		target: func(r fsRow) ui.Target { return filesystemTarget(r.f) },
	}, read, o)
}

// healthOptions are the thresholds of btrfs.Health from the settings.
func healthOptions(c config.Config) btrfs.HealthOptions {
	return btrfs.HealthOptions{UnallocatedPerDevice: uint64(max(c.Thresholds.BtrfsUnallocated, 0)) << 30}
}

// shown are the problems a view shows: in expert mode, not the advisory
// ones.
func shown(ps []problem.Problem, expert bool) []problem.Problem {
	if !expert {
		return ps
	}
	return slices.DeleteFunc(slices.Clone(ps), func(p problem.Problem) bool { return p.Advisory })
}

// state is the filesystem's state word: DEGRADED with a device missing,
// else the worst problem's severity.
func state(ps []problem.Problem) (string, theme.Token) {
	worst := problem.Severity(-1)
	for _, p := range ps {
		if p.Kind == "btrfs_missing" || p.Kind == "btrfs_degraded" {
			return "DEGRADED", theme.Error
		}
		worst = max(worst, p.Severity)
	}
	switch worst {
	case problem.Error:
		return "ERROR", theme.Error
	case problem.Warning:
		return "WARNING", theme.Warn
	case problem.Info:
	}
	return "OK", theme.OK
}

func profiles(a btrfs.Allocation) string {
	names := make([]string, len(a.Profiles))
	for i, p := range a.Profiles {
		names[i] = p.Profile
	}
	return cmp.Or(strings.Join(names, "+"), "?")
}

// problemLines lists every filesystem's problems, worst first, wrapped
// to width, then what could not be read (shown as ? above).
func problemLines(d ui.Display, rows []fsRow, width int, expert bool) []string {
	var ps []problem.Problem
	for _, r := range rows {
		ps = append(ps, shown(r.problems, expert)...)
	}
	slices.SortStableFunc(ps, func(a, b problem.Problem) int { return cmp.Compare(b.Severity, a.Severity) })
	var out []string
	for _, p := range ps {
		tok := theme.Warn
		if p.Severity == problem.Error {
			tok = theme.Error
		}
		for i, l := range wrap(p.Text, width-2) {
			mark := "  "
			if i == 0 {
				mark = d.Palette.Style(tok).Render("! ")
			}
			out = append(out, mark+l)
		}
	}
	muted := d.Palette.Style(theme.Muted)
	for _, r := range rows {
		if len(r.f.Missing) > 0 {
			for _, l := range wrap(r.f.Name()+": not read here, so shown as ?: "+missingText(r.f.Missing), width) {
				out = append(out, muted.Render(l))
			}
		}
	}
	return out
}

// missingText names what a filesystem's sysfs or this machine lacked:
// device sizes on another host, or files an older kernel does not have.
func missingText(missing []string) string {
	var out []string
	for _, m := range missing {
		switch m {
		case "device sizes":
			out = append(out, "device sizes (read through the kernel on the machine fstui runs on)")
		default:
			out = append(out, m+" (not in this kernel's sysfs)")
		}
	}
	return strings.Join(slices.Compact(out), ", ")
}

// devRow is one device of a filesystem.
type devRow struct {
	fs  string
	dev btrfs.Device
}

// NewDevices is the Devices view: every device of every filesystem, with
// its error counters (btrfs device stats).
func NewDevices(src Source, o Options) ui.Screen {
	read := func(ctx context.Context) ([]devRow, error) {
		fss, err := src.Filesystems(ctx)
		var rows []devRow
		for _, f := range fss {
			for _, dev := range f.Devices {
				rows = append(rows, devRow{fs: f.Name(), dev: dev})
			}
		}
		return rows, err
	}
	n := len("1234567")
	return newList(&list[devRow]{
		name: "Devices", noun: "device", nouns: "devices", number: devicesView, interval: refreshFS,
		empty: "No Btrfs filesystem is mounted.",
		next:  mountedNext,
		columns: []column{
			{title: "FILESYSTEM", width: 16},
			{title: "ID", width: 4, right: true},
			{title: "DEVICE", path: true},
			{title: "STATE", width: len("replacing")},
			{title: "SIZE", width: sizeWidth, right: true},
			{title: "ALLOCATED", width: sizeWidth, right: true},
			{title: "WRITE", width: n, right: true},
			{title: "READ", width: n, right: true},
			{title: "FLUSH", width: n, right: true},
			{title: "CORRUPT", width: n, right: true},
			{title: "GENERATION", width: len("GENERATION"), right: true},
		},
		cells: func(d ui.Display, r devRow) []string {
			dev := r.dev
			word, tok := "ok", theme.OK
			switch {
			case dev.Missing:
				word, tok = "missing", theme.Error
			case dev.ReplaceTarget:
				word, tok = "replacing", theme.Warn
			case !dev.Writeable:
				word, tok = "read-only", theme.Warn
			}
			count := func(v uint64) string {
				switch {
				case !dev.HasErrors:
					return "?"
				case v > 0:
					return d.Palette.Style(theme.Error).Render(fmt.Sprint(v))
				}
				return "0"
			}
			e := dev.Errors
			node, size, alloc := "?", "?", "?"
			if dev.HasInfo {
				node = cmp.Or(termtext.New(dev.Info.Path).Display(), "-")
				size, alloc = format.Size(dev.Info.Size, d.Exact), format.Size(dev.Info.Allocated, d.Exact)
			}
			return []string{
				r.fs, fmt.Sprint(dev.ID), node, d.Palette.Style(tok).Render(word), size, alloc,
				count(e.Write), count(e.Read), count(e.Flush), count(e.Corruption), count(e.Generation),
			}
		},
	}, read, o)
}

// spaceRow is the space of one type and profile of a filesystem, or its
// global reserve (kind "reserve").
type spaceRow struct {
	fs, kind, profile string
	total, used       uint64
	free              bool // unallocated: no use to show
}

// NewSpace is the Space view: by filesystem, type and profile, what is
// allocated and used (btrfs filesystem df).
func NewSpace(src Source, o Options) ui.Screen {
	read := func(ctx context.Context) ([]spaceRow, error) {
		fss, err := src.Filesystems(ctx)
		var rows []spaceRow
		for _, f := range fss {
			for _, t := range []struct {
				kind string
				a    btrfs.Allocation
			}{{"data", f.Space.Data}, {"metadata", f.Space.Metadata}, {"system", f.Space.System}} {
				for _, p := range t.a.Profiles {
					rows = append(rows, spaceRow{fs: f.Name(), kind: t.kind, profile: p.Profile, total: p.Total, used: p.Used})
				}
			}
			rows = append(rows, spaceRow{fs: f.Name(), kind: "reserve", profile: "-", total: f.Space.GlobalReserve, used: f.Space.GlobalReserveUsed})
			if free, ok := f.Unallocated(); ok {
				rows = append(rows, spaceRow{fs: f.Name(), kind: "unallocated", profile: "-", total: free, free: true})
			}
		}
		return rows, err
	}
	return newList(&list[spaceRow]{
		name: "Space", noun: "allocation", nouns: "allocations", number: spaceView, interval: refreshFS,
		empty: "No Btrfs filesystem is mounted.",
		next:  mountedNext,
		columns: []column{
			{title: "FILESYSTEM"},
			{title: "TYPE", width: len("unallocated")},
			{title: "PROFILE", width: len("raid1c4")},
			{title: "ALLOCATED", width: sizeWidth, right: true},
			{title: "USED", width: sizeWidth, right: true},
			{title: "USE", width: len("100%"), right: true},
		},
		cells: func(d ui.Display, r spaceRow) []string {
			if r.free {
				return []string{r.fs, r.kind, r.profile, format.Size(r.total, d.Exact), "-", "-"}
			}
			pct := "-"
			if r.total > 0 {
				pct = fmt.Sprintf("%d%%", r.used*100/r.total)
			}
			return []string{r.fs, r.kind, r.profile, format.Size(r.total, d.Exact), format.Size(r.used, d.Exact), pct}
		},
	}, read, o)
}

// subRow is a subvolume or snapshot; partial is set on the rows of a
// filesystem not every subvolume of which could be read.
type subRow struct {
	fs      string
	s       btrfs.Subvolume
	origin  string // a snapshot's source path, if it is still there
	partial bool
}

// snapRow is a snapshot: a type of its own, as each view's poller needs.
type snapRow subRow

// subvolumeRows reads every filesystem's subvolumes: snapshots or the
// others.
func subvolumeRows(ctx context.Context, src Source, snapshots bool) ([]subRow, error) {
	fss, err := src.Filesystems(ctx)
	if err != nil {
		return nil, err
	}
	var rows []subRow
	for _, f := range fss {
		subs, err := src.Subvolumes(ctx, f)
		partial := errors.Is(err, btrfs.ErrPartial)
		if errors.Is(err, btrfs.ErrNotMounted) {
			continue
		}
		if err != nil && !partial {
			return nil, fmt.Errorf("%s: %w", f.Name(), err)
		}
		paths := map[string]string{}
		for _, s := range subs {
			paths[s.UUID] = s.Path.Display()
		}
		for _, s := range subs {
			if s.Snapshot() == snapshots {
				rows = append(rows, subRow{fs: f.Name(), s: s, origin: paths[s.ParentUUID], partial: partial})
			}
		}
	}
	return rows, nil
}

func partialNote(d ui.Display, partial bool) []string {
	if !partial {
		return nil
	}
	return []string{d.Palette.Style(theme.Muted).Render("Some are not shown: fstui is not root, and lists only those below directories it may open.")}
}

const dateWidth = len("2006-01-02 15:04")

func created(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04")
}

func readOnly(ro bool) string {
	if ro {
		return "yes"
	}
	return "no"
}

// NewSubvolumes is the Subvolumes view: every subvolume that is not a
// snapshot.
func NewSubvolumes(src Source, o Options) ui.Screen {
	read := func(ctx context.Context) ([]subRow, error) { return subvolumeRows(ctx, src, false) }
	return newList(&list[subRow]{
		name: "Subvolumes", noun: "subvolume", nouns: "subvolumes", number: subvolumesView, interval: refreshSubs,
		empty: "No subvolumes but the top level.",
		next:  "Subvolumes made with btrfs subvolume create show here.",
		columns: []column{
			{title: "PATH", path: true},
			{title: "FILESYSTEM", width: 16},
			{title: "ID", width: 6, right: true},
			{title: "CREATED", width: dateWidth},
			{title: "READ-ONLY", width: len("READ-ONLY")},
		},
		cells: func(_ ui.Display, r subRow) []string {
			return []string{r.s.Path.Display(), r.fs, fmt.Sprint(r.s.ID), created(r.s.Created), readOnly(r.s.ReadOnly)}
		},
		below: func(d ui.Display, rows []subRow, _ int) []string {
			return partialNote(d, slices.ContainsFunc(rows, func(r subRow) bool { return r.partial }))
		},
		unavailable: otherHost(o, "subvolumes"),
	}, read, o)
}

// NewSnapshots is the Snapshots view: every snapshot and what it was
// taken of.
func NewSnapshots(src Source, o Options) ui.Screen {
	read := func(ctx context.Context) ([]snapRow, error) {
		rows, err := subvolumeRows(ctx, src, true)
		out := make([]snapRow, len(rows))
		for i, r := range rows {
			out[i] = snapRow(r)
		}
		return out, err
	}
	return newList(&list[snapRow]{
		name: "Snapshots", noun: "snapshot", nouns: "snapshots", number: snapshotsView, interval: refreshSubs,
		empty: "No snapshots.",
		next:  "Snapshots made with btrfs subvolume snapshot show here.",
		columns: []column{
			{title: "PATH", path: true},
			{title: "OF", width: 24, path: true},
			{title: "FILESYSTEM", width: 16},
			{title: "CREATED", width: dateWidth},
			{title: "READ-ONLY", width: len("READ-ONLY")},
		},
		cells: func(d ui.Display, r snapRow) []string {
			origin := r.origin
			if origin == "" {
				origin = d.Palette.Style(theme.Muted).Render("(gone)")
			}
			return []string{r.s.Path.Display(), origin, r.fs, created(r.s.Created), readOnly(r.s.ReadOnly)}
		},
		below: func(d ui.Display, rows []snapRow, _ int) []string {
			return partialNote(d, slices.ContainsFunc(rows, func(r snapRow) bool { return r.partial }))
		},
		unavailable: otherHost(o, "snapshots"),
	}, read, o)
}

// otherHost is otherHostNote for what, on another host; "" here.
func otherHost(o Options, what string) string {
	if !o.OtherHost {
		return ""
	}
	return fmt.Sprintf(otherHostNote, what)
}

// Views are the Btrfs views in view-bar order, the dashboard first.
// They share each read of src.
func Views(src Source, o Options) []ui.Screen {
	src = share(src)
	fss, evs := newFilesystems(src, o), newEvents(src, o)
	return []ui.Screen{
		NewDashboard(fss, evs), fss, NewSubvolumes(src, o), NewSnapshots(src, o), NewDevices(src, o), NewSpace(src, o),
		NewMaintenance(src, o.Status, o), evs,
	}
}
