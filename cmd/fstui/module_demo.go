// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo

package main

import (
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
	if err := demoFiles(reader, sched.Root); err != nil {
		return opened{}, err
	}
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

// demoHome is the filesystem the demo gives files to recover.
const demoHome = "tank/home"

// demoFiles makes demoHome's files, now and in its recorded snapshots,
// under root, where file recovery reads them in the demo.
func demoFiles(r *zfs.Reader, root string) error {
	ctx := context.Background()
	props, err := r.Get(ctx, []string{demoHome}, []string{"mountpoint"})
	if err != nil {
		return fmt.Errorf("demo files: %w", err)
	}
	ds, err := name.ParseDataset(demoHome)
	if err != nil {
		return fmt.Errorf("demo files: %w", err)
	}
	snaps, err := r.DatasetSnapshots(ctx, ds)
	if err != nil {
		return fmt.Errorf("demo files: %w", err)
	}
	var short []string
	for _, s := range snaps {
		_, n, _ := strings.Cut(s.Name, "@")
		short = append(short, n)
	}
	_, err = demo.MakeFiles(root, props[demoHome]["mountpoint"], short)
	return err
}
