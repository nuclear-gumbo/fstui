// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nozfs || fstui_demo

package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/format"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/zfsview"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/snapfiles"
)

// zfsSource is what the ZFS views read: the local machine's tools and
// files, or a remote host's.
type zfsSource struct {
	reader  *zfs.Reader
	version zfs.Version
	root    bool // fstui is root where the pools are
	remote  bool // the pools are on another host
	arc     func() (zfs.ARCStats, error)
	hosts   *ui.HostLister // for the dashboard's hosts panel
	// fileRoot, if set, is where the filesystems' files are instead of
	// /: the demo's.
	fileRoot string
	// files reads the filesystems' files: nil here, else over ssh.
	files snapfiles.FS
}

// zfsViews are the ZFS views over src, the dashboard first in the view
// bar, and the pool names the Alerts tab offers.
func zfsViews(cfg config.Config, src zfsSource) opened {
	settings := &cfg // one copy the views share and update when the Config view saves
	reader := src.reader
	pools := zfsview.NewPools(reader, zfsview.PoolsOptions{
		Interval: cfg.Refresh.Pools, DatasetInterval: cfg.Refresh.Datasets, Thresholds: cfg.Thresholds, Expert: cfg.Expert,
		Version: src.version, Root: src.root, Remote: src.remote, Now: time.Now, Settings: settings,
	})
	recoverOpts := &zfsview.RecoveryOptions{
		Source: reader, Files: src.files, Limit: cfg.Recovery.Snapshots, Hide: cfg.Recovery.Hide,
		CanRestore: writeBuilt, FileRoot: src.fileRoot,
	}
	datasets := zfsview.NewDatasets(reader, zfsview.DatasetsOptions{
		Interval: cfg.Refresh.Datasets, Now: time.Now, Settings: settings,
		Recovery: recoverOpts,
	})
	snapshots := zfsview.NewSnapshots(reader, settings, time.Now)
	volumes := zfsview.NewVolumes(reader, settings, time.Now)
	arc := zfsview.NewARC(src.arc, settings, time.Now)
	io := zfsview.NewIO(reader, settings, time.Now)
	evs := zfsview.NewEvents(reader, zfsview.EventsOptions{
		Root: src.root, Retention: cfg.Events.Retention, Filters: cfg.Events.Filters, Now: time.Now, Settings: settings,
	})
	dash := zfsview.NewDashboard(pools, evs, io, arc, zfsview.DashboardOptions{
		Now: time.Now, Settings: settings, Hosts: src.hosts,
	})
	recovery := zfsview.NewRecovery(reader, *recoverOpts, settings, time.Now)
	perf := ui.NewTabbed("Performance", arc, io).Numbered(5)
	return opened{
		screens:   []ui.Screen{dash, pools, datasets, snapshots, volumes, perf, recovery, evs},
		poolNames: poolNames(reader, cfg.Limits.ReadTimeout),
	}
}

// poolSummary is "3 pools", with how many are not ONLINE by state.
func poolSummary(ctx context.Context, r *zfs.Reader) string {
	os, err := r.Overviews(ctx)
	if err != nil {
		return "pools not read: " + err.Error()
	}
	states := map[string]int{}
	for _, o := range os {
		if o.Status.State != "ONLINE" {
			states[o.Status.State]++
		}
	}
	parts := []string{fmt.Sprintf("%d %s", len(os), format.Plural(len(os), "pool", "pools"))}
	for _, s := range slices.Sorted(maps.Keys(states)) {
		parts = append(parts, fmt.Sprintf("%d %s", states[s], termtext.New(s).Display()))
	}
	return strings.Join(parts, ", ")
}
