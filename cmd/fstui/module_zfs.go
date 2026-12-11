// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nozfs && !fstui_demo

package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/nuclear-gumbo/fstui/internal/notify"

	"github.com/nuclear-gumbo/fstui/internal/schedule"

	"github.com/nuclear-gumbo/fstui/internal/zfs/health"

	"github.com/nuclear-gumbo/fstui/internal/check"

	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/registry"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
)

func registerZFS(r *registry.Registry) {
	r.Add(registry.Module{Name: "zfs", Kind: registry.Backend, Describe: describeZFS})
}

// describeZFS reports the OpenZFS userland and kernel module versions, or
// why they could not be read or are not supported.
func describeZFS(ctx context.Context) string {
	tools, err := execute.Resolve(execute.ZFS)
	if err != nil {
		return err.Error()
	}
	v, err := zfs.DetectVersion(ctx, execute.NewRunner(tools))
	if err != nil {
		return err.Error()
	}
	line := fmt.Sprintf("%s (userland), %s (kernel)",
		termtext.New(v.Userland).Display(), termtext.New(v.Kernel).Display())
	if v.Mismatched() {
		line += "; these differ, reboot or reload the zfs module so they match"
	}
	return line
}

// zfsScreens opens the ZFS backend: it resolves and checks the tools,
// refuses OpenZFS older than 2.3, and returns the ZFS views.
func zfsScreens(cfg config.Config) (opened, error) {
	// Optional: without systemctl, scrub timers are not shown; without
	// tee, cp and mv, ARC limits cannot be changed.
	tools, err := execute.ResolveOptional([]execute.Tool{execute.ZFS, execute.Zpool},
		[]execute.Tool{execute.Systemctl, execute.Tee, execute.Cp, execute.Chmod, execute.Mv, execute.Lsblk, execute.RcUpdate, execute.RcService})
	if err != nil {
		return opened{}, fmt.Errorf("not running the ZFS tools: %w\n"+
			"fstui runs zfs and zpool only from /usr/sbin, /usr/bin, /sbin or /bin, and only when "+
			"they and every directory above them are owned by root and writable by no one else", err)
	}
	run := execute.NewRunner(tools)
	run.ReadTimeout = cfg.Limits.ReadTimeout
	v, err := zfs.DetectVersion(context.Background(), run)
	if err != nil {
		return opened{}, err
	}
	reader := newReader(run, cfg)
	o := zfsViews(cfg, zfsSource{reader: reader, version: v, root: os.Geteuid() == 0, arc: zfs.ReadARCStats, hosts: hostLister(config.LocalHost)})
	o.write = zfsWrite(reader, tools, cfg)
	o.scheduleTasks = func(ctx context.Context) ([]schedule.Task, []schedule.Job, error) {
		zpool, _ := tools.Path(execute.Zpool)
		return reader.ScheduleTasks(ctx, zpool)
	}
	o.notifyInfo = func() []string { return []string{check.DetectZED(procDir, check.ZEDConfig).Describe()} }
	return o, nil
}

// checkSource opens the ZFS backend for fstui check: its problems, by the
// thresholds in cfg, and its kernel events.
func checkSource(cfg config.Config) (check.Source, error) {
	tools, err := execute.Resolve(execute.ZFS, execute.Zpool)
	if err != nil {
		return nil, fmt.Errorf("not running the ZFS tools: %w", err)
	}
	run := execute.NewRunner(tools)
	run.ReadTimeout = cfg.Limits.ReadTimeout
	v, err := zfs.DetectVersion(context.Background(), run)
	if err != nil {
		return nil, err
	}
	return health.Source{Reader: newReader(run, cfg), Options: health.Options{Thresholds: cfg.Thresholds, Version: v}}, nil
}

// newReader is a ZFS reader with the limits in cfg.
func newReader(run zfs.Commands, cfg config.Config) *zfs.Reader {
	r := zfs.NewReader(run)
	r.HistoryKeep, r.DiffMax, r.HistoryTimeout = cfg.Limits.HistoryEntries, cfg.Limits.DiffEntries, cfg.Limits.HistoryTimeout
	return r
}

// checkSending is how fstui check and watch send, and where they keep
// what they sent: for real, in dir.
func checkSending(dir string) (func(context.Context, notify.Channel, notify.Message) error, string) {
	return notify.Send, dir
}

// zfsWrite gives the write module the ZFS changes: none, unless
// module_zfs_write.go, built with the write module, sets it.
var zfsWrite = func(*zfs.Reader, *execute.Tools, config.Config) writeHooks { return writeHooks{} }

// remoteWrite gives the write module the ZFS changes on another host:
// none, unless module_remote_write.go, built with the write module, sets it.
var remoteWrite = func(*zfs.Reader, *execute.Remote, execute.Probe, string, config.Config) writeHooks {
	return writeHooks{}
}

// remoteZFS are the ZFS views of a host shown over ssh, with the changes
// the write module offers there.
func remoteZFS(ctx context.Context, rem *execute.Remote, p execute.Probe, host string, cfg config.Config) (opened, error) {
	v, err := hostZFS(ctx, rem, p)
	if err != nil {
		return opened{}, err
	}
	reader := remoteReader(rem, cfg)
	o := zfsViews(cfg, zfsSource{reader: reader, version: v, root: p.UID == 0, remote: true, arc: reader.ARCStats, hosts: hostLister(host)})
	o.write = remoteWrite(reader, rem, p, host, cfg)
	o.hasZFS = len(o.poolNames()) > 0
	return o, nil
}

// remoteReader reads the pools of a host over ssh, and its kstats and
// module parameters too.
func remoteReader(rem *execute.Remote, cfg config.Config) *zfs.Reader {
	reader := newReader(rem, cfg)
	reader.ReadFile, reader.ReadDir = rem.ReadFile, rem.ReadDir
	return reader
}

// hostZFS checks that the host has the ZFS tools, and reads their
// version.
func hostZFS(ctx context.Context, rem *execute.Remote, p execute.Probe) (zfs.Version, error) {
	if err := p.Require(execute.RemoteEnv, execute.ZFS, execute.Zpool); err != nil {
		return zfs.Version{}, err
	}
	return zfs.DetectVersionOn(ctx, rem)
}

// localZFSSummary is the host list's few words on this machine's pools;
// "" where ZFS is not installed.
func localZFSSummary(ctx context.Context) string {
	tools, err := execute.Resolve(execute.ZFS, execute.Zpool)
	switch {
	case errors.Is(err, execute.ErrNotFound):
		return ""
	case err != nil:
		return "pools not read: " + err.Error()
	}
	return poolSummary(ctx, zfs.NewReader(execute.NewRunner(tools)))
}

// hostZFSSummary is the same for a host over ssh, after its probe p.
func hostZFSSummary(ctx context.Context, rem *execute.Remote, p execute.Probe) string {
	_, err := hostZFS(ctx, rem, p)
	switch {
	case errors.Is(err, execute.ErrToolMissing):
		return ""
	case err != nil:
		return "pools not read: " + err.Error()
	}
	return poolSummary(ctx, zfs.NewReader(rem))
}

// remoteZFSCheck is fstui check on the pools of a host over ssh, after
// its probe p, with whether ZED sends its kernel events there.
func remoteZFSCheck(ctx context.Context, rem *execute.Remote, p execute.Probe, cfg config.Config) (check.Source, check.ZED, error) {
	v, err := hostZFS(ctx, rem, p)
	if err != nil {
		return nil, check.ZED{}, err
	}
	_, zedErr := rem.Read(ctx, execute.Argv{Tool: execute.Systemctl, Options: []string{"is-active", "--quiet", "zfs-zed.service"}})
	rc, _ := rem.ReadFile(check.ZEDConfig) // none: ZED sends nothing
	src := health.Source{Reader: remoteReader(rem, cfg), Options: health.Options{Thresholds: cfg.Thresholds, Version: v}}
	return src, check.ZEDFrom(zedErr == nil, rc), nil
}
