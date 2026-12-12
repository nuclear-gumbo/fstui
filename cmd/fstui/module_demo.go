// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo

package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nuclear-gumbo/fstui/internal/zfs/health"

	"github.com/nuclear-gumbo/fstui/internal/schedule"

	"github.com/nuclear-gumbo/fstui/internal/check"

	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/demo"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/registry"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/name"
)

// The demo build (tag fstui_demo) shows recorded OpenZFS output instead
// of running zfs and zpool: nothing it does reaches a real pool, and it
// needs no ZFS on the machine. It is built as fstui-demo and shipped in
// the demo container image.

// buildLabel is shown before the mode in the status bar.
const buildLabel = "DEMO"

func registerZFS(r *registry.Registry) {
	r.Add(registry.Module{Name: "demo", Kind: registry.Backend, Describe: describeDemo})
}

func describeDemo(context.Context) string {
	v, err := demo.New().Version()
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("recorded output of %s; no ZFS is used", v.Userland)
}

// zfsScreens returns the ZFS views on the demo's recordings.
func zfsScreens(cfg config.Config) (opened, error) {
	cmds := demo.New()
	v, err := cmds.Version()
	if err != nil {
		return opened{}, err
	}
	arc, err := demo.NewARC()
	if err != nil {
		return opened{}, err
	}
	cmds.UseARC(arc)
	sched, err := demo.NewSchedules()
	if err != nil {
		return opened{}, err
	}
	host := schedule.Detect(sched.Root)
	cmds.UseSchedules(sched)
	reader := zfs.NewReader(cmds)
	reader.CronFile = ""            // the host's cron file is not part of the demo
	reader.ReadFile = cmds.ReadFile // nor its module parameters or modprobe.d
	reader.ReadDir = cmds.ReadDir   // nor its kstat directories
	if err := demoFiles(cmds, reader, sched.Root); err != nil {
		return opened{}, err
	}
	cmds.UseFiles(sched.Root)
	o := zfsViews(cfg, zfsSource{reader: reader, version: v, root: true, arc: arc.Read, hosts: hostLister(config.LocalHost), fileRoot: sched.Root}) // the recordings include pool history
	o.write, o.scheduleHost, o.scheduleRun = demoWrite(cmds, reader, sched, "", ""), &host, sched
	o.scheduleTasks = func(ctx context.Context) ([]schedule.Task, []schedule.Job, error) {
		return reader.ScheduleTasks(ctx, "/usr/sbin/zpool")
	}
	o.cleanup = func() { _ = sched.Close() } // a temporary directory; nothing to report at exit
	return o, nil
}

// checkSource is fstui check on the demo's pools: the same problems and
// kernel events a real check finds, from the recordings.
func checkSource(cfg config.Config) (check.Source, error) {
	cmds := demo.New()
	v, err := cmds.Version()
	if err != nil {
		return nil, err
	}
	r := zfs.NewReader(cmds)
	r.CronFile = ""
	return health.Source{Reader: r, Options: health.Options{Thresholds: cfg.Thresholds, Version: v}}, nil
}

// checkStateDir keeps the demo's check state with its other files,
// apart from a real check's.
func checkStateDir(string) string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("fstui-demo-%d", os.Geteuid()), "check")
}

// demoWrite gives the write module the demo's changes, on this machine or
// (node and dest set) on a node of its cluster: none, unless
// module_demo_write.go, built with the write module, sets it.
var demoWrite = func(*demo.Commands, *zfs.Reader, *demo.Schedules, string, string) writeHooks { return writeHooks{} }

// demoHome is the filesystem the demo gives files to recover, where it
// has one; else the first filesystem with snapshots.
const demoHome = "tank/home"

// demoFiles makes a filesystem's files, now and in its recorded
// snapshots, under root, where file recovery reads them in the demo.
// With no filesystem that has snapshots, as on the cluster's nodes, the
// first mounted one gets two, taken as write mode takes them.
func demoFiles(cmds *demo.Commands, r *zfs.Reader, root string) error {
	ctx := context.Background()
	all, err := r.Datasets(ctx)
	if err != nil {
		return fmt.Errorf("demo files: %w", err)
	}
	var first string                           // the first mounted filesystem, to take snapshots of
	for _, want := range []bool{true, false} { // demoHome first, then any
		for _, d := range all {
			mnt := d.Properties["mountpoint"].Text.Raw()
			if d.Type != zfs.Filesystem || want && d.Name != demoHome || !filepath.IsAbs(mnt) {
				continue
			}
			first = cmp.Or(first, d.Name)
			if short := demoSnapshots(ctx, r, d.Name); len(short) > 0 {
				_, err = demo.MakeFiles(root, mnt, short)
				return err
			}
		}
	}
	if first == "" {
		return nil // nothing mounted: nothing to recover
	}
	for _, s := range []string{"daily-1", "daily-2"} {
		if _, err := cmds.Apply(execute.Argv{Tool: execute.ZFS, Options: []string{"snapshot"}, Operands: []string{first + "@" + s}}, nil); err != nil {
			return fmt.Errorf("demo files: %w", err)
		}
	}
	return demoFiles(cmds, r, root)
}

// demoSnapshots are the short names of ds's snapshots, oldest first.
func demoSnapshots(ctx context.Context, r *zfs.Reader, ds string) []string {
	n, err := name.ParseDataset(ds)
	if err != nil {
		return nil
	}
	snaps, err := r.DatasetSnapshots(ctx, n)
	if err != nil {
		return nil
	}
	var short []string
	for _, s := range snaps {
		_, sn, _ := strings.Cut(s.Name, "@")
		short = append(short, sn)
	}
	return short
}
