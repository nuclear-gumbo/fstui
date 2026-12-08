// SPDX-License-Identifier: GPL-3.0-or-later

package btrfsview

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui"
)

const maintenanceView = 6

// StatusSource reads scrub and balance status (btrfs.StatusReader).
type StatusSource interface {
	Scrub(ctx context.Context, mount string) (btrfs.ScrubStatus, error)
	Balance(ctx context.Context, mount string) (btrfs.BalanceStatus, error)
}

// maintRow is a filesystem's scrub and balance.
type maintRow struct {
	f        btrfs.Filesystem
	scrub    btrfs.ScrubStatus
	scrubErr error
	bal      btrfs.BalanceStatus
	balErr   error
}

// NewMaintenance is the Maintenance view: each filesystem's last scrub
// and its result, and the balance or other operation running.
func NewMaintenance(src Source, status StatusSource, o Options) ui.Screen {
	read := func(ctx context.Context) ([]maintRow, error) {
		fss, err := src.Filesystems(ctx)
		if err != nil {
			return nil, err
		}
		rows := make([]maintRow, len(fss))
		for i, f := range fss {
			rows[i] = maintRow{f: f, scrubErr: btrfs.ErrNotMounted, balErr: btrfs.ErrNotMounted}
			if status == nil {
				rows[i].scrubErr, rows[i].balErr = btrfs.ErrThisMachine, btrfs.ErrThisMachine
			}
			if len(f.Mounts) == 0 || status == nil {
				continue
			}
			mount := f.Mounts[0].Point.Raw()
			rows[i].scrub, rows[i].scrubErr = status.Scrub(ctx, mount)
			rows[i].bal, rows[i].balErr = status.Balance(ctx, mount)
		}
		return rows, nil
	}
	return newList(&list[maintRow]{
		name: "Maintenance", noun: "filesystem", nouns: "filesystems", number: maintenanceView, interval: refreshFS,
		empty: "No Btrfs filesystem is mounted.",
		columns: []column{
			{title: "FILESYSTEM", width: 16},
			{title: "LAST SCRUB", width: len("interrupted")},
			{title: "STARTED", width: dateWidth},
			{title: "TOOK", width: len("100h59m"), right: true},
			{title: "ERRORS", width: len("12, 12 unfixed"), right: true},
			{title: "BALANCE"},
		},
		cells:       maintCells,
		target:      func(r maintRow) ui.Target { return filesystemTarget(r.f) },
		unavailable: otherHost(o, "scrub and balance status"),
	}, read, o)
}

func maintCells(d ui.Display, r maintRow) []string {
	muted := d.Palette.Style(theme.Muted)
	scrub, started, took, errs := statusWord(d, r.scrubErr), "", "", ""
	if r.scrubErr == nil {
		s := r.scrub
		scrub = s.State.String()
		if s.State == btrfs.ScrubRunning {
			scrub = d.Palette.Style(theme.Warn).Render(scrub)
		}
		if !s.Started.IsZero() {
			started, took = created(s.Started), duration(s.Duration)
			errs = fmt.Sprint(s.Errors())
			switch {
			case s.Uncorrectable > 0:
				errs = d.Palette.Style(theme.Error).Render(fmt.Sprintf("%d, %d unfixed", s.Errors(), s.Uncorrectable))
			case s.Errors() > 0:
				errs = d.Palette.Style(theme.Warn).Render(errs + " fixed")
			}
		}
	}
	balance := statusWord(d, r.balErr)
	switch b := r.bal; {
	case r.balErr != nil:
	case b.Running || b.Paused:
		word := "running"
		if b.Paused {
			word = "paused"
		}
		balance = d.Palette.Style(theme.Warn).Render(word) + fmt.Sprintf(": %d of about %d chunks, %d%% left", b.Done, b.Total, b.Left)
	case r.f.Exclusive != "" && r.f.Exclusive != "none":
		balance = muted.Render("none; " + r.f.Exclusive + " runs")
	default:
		balance = "none"
	}
	return []string{r.f.Name(), scrub, started, took, errs, balance}
}

// duration is how long a scrub took: 1h35m, 12m05s, 40s.
func duration(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d >= time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	case d >= time.Minute:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}

// statusWord says why a status was not read.
func statusWord(d ui.Display, err error) string {
	muted := d.Palette.Style(theme.Muted)
	switch {
	case err == nil:
		return ""
	case errors.Is(err, btrfs.ErrNeedsRoot):
		return muted.Render("needs root")
	case errors.Is(err, btrfs.ErrNotMounted):
		return muted.Render("not mounted")
	case errors.Is(err, btrfs.ErrThisMachine):
		return muted.Render("not over ssh")
	}
	return d.Palette.Style(theme.Error).Render("unread")
}
