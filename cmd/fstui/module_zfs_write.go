// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nozfs && !fstui_nowrite && !fstui_demo

package main

import (
	"context"
	"fmt"
	"os"
	"os/user"
	"strings"
	"sync"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/config"

	"github.com/nuclear-gumbo/fstui/internal/disks"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/actions"
	"github.com/nuclear-gumbo/fstui/internal/ui/zfsactions"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/name"
	"github.com/nuclear-gumbo/fstui/internal/zfs/plan"
	"github.com/nuclear-gumbo/fstui/internal/zfs/snapfiles"
)

func init() { zfsWrite = zfsChanges }

// zfsChanges gives the write module the ZFS changes. As root every change
// is offered; otherwise the menu checks the delegated permissions.
func zfsChanges(r *zfs.Reader, tools *execute.Tools, cfg config.Config) writeHooks {
	peers := newPeerHosts(cfg, "")
	b := plan.Builder{R: r, Unprivileged: os.Geteuid() != 0, Hosts: peers.reader}
	if _, ok := tools.Path(execute.Lsblk); ok {
		src := disks.Source{
			Run: execute.NewRunner(tools), ByIDDir: disks.ByIDDir, SysBlock: disks.SysBlock, PoolDevices: r.PoolDevices,
		}
		b.Devices = src.Devices
	}
	if b.Unprivileged {
		b.Permits = permits(r, currentUser)
	}
	b.CopyVersion = copyVersion(execute.NewRunner(tools))
	h := writeHooks{tools: tools, offers: zfsactions.ZFSOffers(b, time.Now), rebuild: b.Build, hosts: peers.remote}
	if b.Unprivileged {
		h.perms = delegated(r, currentUser)
	}
	return h
}

// currentUser is who runs fstui here, and their groups: without groups,
// only user and everyone grants count.
func currentUser() (string, []string, error) {
	u, err := user.Current()
	if err != nil {
		return "", nil, fmt.Errorf("who is running fstui: %w", err)
	}
	var groups []string
	ids, _ := u.GroupIds() // see above
	for _, id := range ids {
		if g, err := user.LookupGroupId(id); err == nil {
			groups = append(groups, g.Name)
		}
	}
	return u.Username, groups, nil
}

// who names the user changes run as, and their groups.
type who func() (user string, groups []string, err error)

// permits reads what zfs allow grants the user on one dataset, for the
// planners' checks of a change's target parent.
func permits(r *zfs.Reader, as who) func(context.Context, string) (map[string]bool, error) {
	return func(ctx context.Context, ds string) (map[string]bool, error) {
		return delegated(r, as)(ui.Target{Names: []string{ds}})(ctx)
	}
}

// delegated reads, for a selection, what zfs allow grants the user as,
// directly, through a group, or to everyone.
func delegated(r *zfs.Reader, as who) func(ui.Target) actions.Permissions {
	return func(t ui.Target) actions.Permissions {
		return func(ctx context.Context) (map[string]bool, error) {
			dsName, _, _ := strings.Cut(t.Names[0], "@")
			ds, err := name.ParseDataset(dsName)
			if err != nil {
				return nil, fmt.Errorf("dataset %q: %w", dsName, err)
			}
			dels, err := r.Allow(ctx, ds)
			if err != nil {
				return nil, err
			}
			name, groups, err := as()
			if err != nil {
				return nil, err
			}
			return zfs.Effective(dels, ds.String(), name, groups), nil
		}
	}
}

func init() { remoteWrite = remoteChanges }

// remoteChanges gives the write module the ZFS changes on a host shown
// over ssh, run as the login the probe found there. The host's disks
// are not listed, so changes that pick disks are disabled.
func remoteChanges(r *zfs.Reader, rem *execute.Remote, p execute.Probe, name string, cfg config.Config) writeHooks {
	as := func() (string, []string, error) { return p.User, p.Groups, nil }
	peers := newPeerHosts(cfg, name)
	b := plan.Builder{
		R: r, Unprivileged: p.UID != 0, NoDevices: remoteNoDevices, Hosts: peers.reader,
		Files: snapfiles.Remote{Run: rem}, CopyVersion: copyVersion(rem),
		Passwd: func(context.Context) ([]byte, error) { return rem.ReadFile("/etc/passwd") },
	}
	if b.Unprivileged {
		b.Permits = permits(r, as)
	}
	h := writeHooks{
		offers: zfsactions.ZFSOffers(b, time.Now), rebuild: b.Build,
		remote: rem, remoteLock: remoteLock(p.UID), host: viaSSH(name, rem.Destination()),
		hosts: peers.remote,
	}
	if b.Unprivileged {
		h.perms = delegated(r, as)
	}
	return h
}

// remoteLock is where a local fstui of the same user on the host keeps
// write mode's lock: /run/fstui.lock for root, the runtime directory
// (XDG_RUNTIME_DIR) otherwise.
func remoteLock(uid int) string {
	if uid == 0 {
		return "/run/fstui.lock"
	}
	return fmt.Sprintf("/run/user/%d/fstui.lock", uid)
}

// copyVersion reads cp --version once, here or on a host, when a
// restore first asks, for whether cp refuses to replace a file.
func copyVersion(run snapfiles.Reader) func(context.Context) (bool, string) {
	var (
		once    sync.Once
		ok      bool
		version = "no cp"
	)
	return func(ctx context.Context) (bool, string) {
		once.Do(func() {
			res, err := run.Read(ctx, execute.Argv{Tool: execute.Cp, Options: []string{"--version"}})
			if err != nil {
				return
			}
			ok, version = plan.CopyNoClobber(res.Stdout)
		})
		return ok, version
	}
}
