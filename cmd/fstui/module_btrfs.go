// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nobtrfs && !fstui_demo

package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/check"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/format"
	"github.com/nuclear-gumbo/fstui/internal/registry"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/btrfsview"
)

func registerBtrfs(r *registry.Registry) {
	r.Add(registry.Module{Name: "btrfs", Kind: registry.Backend, Describe: describeBtrfs})
}

// describeBtrfs says whether the kernel has Btrfs and how many
// filesystems are mounted.
func describeBtrfs(ctx context.Context) string {
	r := btrfs.NewReader()
	if !r.Supported() {
		return "the kernel has no Btrfs loaded (no /sys/fs/btrfs)"
	}
	fss, err := r.Filesystems(ctx)
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("%d %s mounted", len(fss), format.Plural(len(fss), "filesystem", "filesystems"))
}

// btrfsCheckSource is fstui check on this machine's Btrfs filesystems;
// nil when the kernel has no Btrfs.
func btrfsCheckSource(cfg config.Config) check.Source {
	r := btrfs.NewReader()
	if !r.Supported() {
		return nil
	}
	src := btrfs.CheckSource{Reader: r}
	if st, _, ok := btrfsStatus(cfg); ok && st.Root {
		src.Scrubs = st
	}
	return src
}

// btrfsScreens are the Btrfs views of this machine, whether it has a
// filesystem to show, and what adds its changes to the write module's;
// none when the kernel has no Btrfs.
func btrfsScreens(cfg config.Config) ([]ui.Screen, bool, func(writeHooks) writeHooks) {
	r := btrfs.NewReader()
	if !r.Supported() {
		return nil, false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Limits.ReadTimeout)
	defer cancel()
	fss, _ := r.Filesystems(ctx) // the views report a read that fails
	settings := &cfg             // shared by the views, updated when the Config view saves
	o := btrfsview.Options{Settings: settings, Now: time.Now}
	st, tools, ok := btrfsStatus(cfg)
	if ok {
		o.Status = st
	}
	addWrite := func(h writeHooks) writeHooks {
		if !ok {
			return h // without the btrfs command, no changes
		}
		return withBtrfsWrite(h, r, st, tools, settings)
	}
	return btrfsview.Views(r, o), len(fss) > 0, addWrite
}

// remoteBtrfs are the Btrfs views of a host shown over ssh, from its
// sysfs and mount table (subvolumes, scrub status and changes need the
// kernel's ioctls there), and whether it has a filesystem to show; none
// when it has no Btrfs, or lacks grep, ls or cat where fstui trusts
// tools to be.
func remoteBtrfs(ctx context.Context, rem *execute.Remote, p execute.Probe, cfg config.Config) ([]ui.Screen, bool) {
	if p.Require(execute.Grep, execute.Ls, execute.Cat) != nil {
		return nil, false
	}
	if _, err := rem.ReadDir(btrfs.SysRoot); err != nil {
		return nil, false
	}
	r := btrfs.HostReader(rem.GrepBtrfs, rem.ReadDir, func() ([]byte, error) { return rem.ReadFile("/proc/self/mountinfo") })
	fss, _ := r.Filesystems(ctx) // the views report a read that fails
	settings := &cfg
	return btrfsview.Views(r, btrfsview.Options{Settings: settings, Now: time.Now, OtherHost: true}), len(fss) > 0
}

// remoteBtrfsCheck is fstui check on a host's Btrfs filesystems, from
// its sysfs; nil when it has none, or lacks grep, ls or cat.
func remoteBtrfsCheck(rem *execute.Remote, p execute.Probe) check.Source {
	if p.Require(execute.Grep, execute.Ls, execute.Cat) != nil {
		return nil
	}
	if _, err := rem.ReadDir(btrfs.SysRoot); err != nil {
		return nil
	}
	return btrfs.CheckSource{Reader: btrfs.HostReader(rem.GrepBtrfs, rem.ReadDir, func() ([]byte, error) { return rem.ReadFile("/proc/self/mountinfo") })}
}

// btrfsStatus reads scrub and balance status with the btrfs command, if
// fstui found it where it trusts tools to be.
func btrfsStatus(cfg config.Config) (btrfs.StatusReader, *execute.Tools, bool) {
	tools, err := execute.Resolve(execute.Btrfs)
	if err != nil {
		return btrfs.StatusReader{}, nil, false
	}
	run := execute.NewRunner(tools)
	run.ReadTimeout = cfg.Limits.ReadTimeout
	return btrfs.StatusReader{Run: run, Root: os.Geteuid() == 0, Loc: time.Local}, tools, true
}

// withBtrfsWrite adds the Btrfs changes to the write module's: none,
// unless module_btrfs_write.go, built with the write module, sets it.
var withBtrfsWrite = func(h writeHooks, _ *btrfs.Reader, _ btrfs.StatusReader, _ *execute.Tools, _ *config.Config) writeHooks {
	return h
}

// localBtrfsSummary is the host list's few words on this machine's
// Btrfs filesystems; "" without any.
func localBtrfsSummary(ctx context.Context) string {
	r := btrfs.NewReader()
	if !r.Supported() {
		return ""
	}
	return btrfsSummary(ctx, r)
}

// hostBtrfsSummary is the same for a host over ssh, after its probe p.
func hostBtrfsSummary(ctx context.Context, rem *execute.Remote, p execute.Probe) string {
	if p.Require(execute.Grep, execute.Ls, execute.Cat) != nil {
		return ""
	}
	if _, err := rem.ReadDir(btrfs.SysRoot); err != nil {
		return ""
	}
	return btrfsSummary(ctx, btrfs.HostReader(rem.GrepBtrfs, rem.ReadDir, func() ([]byte, error) { return rem.ReadFile("/proc/self/mountinfo") }))
}

// btrfsSummary is "2 Btrfs filesystems"; "" with none.
func btrfsSummary(ctx context.Context, r *btrfs.Reader) string {
	fss, err := r.Filesystems(ctx)
	switch {
	case err != nil:
		return "Btrfs not read: " + err.Error()
	case len(fss) == 0:
		return ""
	}
	return fmt.Sprintf("%d Btrfs %s", len(fss), format.Plural(len(fss), "filesystem", "filesystems"))
}
