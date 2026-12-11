// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_noremote && !fstui_nozfs && !fstui_demo && !fstui_nowrite

package main

import (
	"fmt"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/config"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/ui/zfsactions"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/plan"
)

func init() { remoteWrite = remoteChanges }

// remoteChanges gives the write module the ZFS changes on a host shown
// over ssh, run as the login the probe found there. The host's disks
// are not listed, so changes that pick disks are disabled.
func remoteChanges(r *zfs.Reader, rem *execute.Remote, p execute.Probe, name string, cfg config.Config) writeHooks {
	as := func() (string, []string, error) { return p.User, p.Groups, nil }
	peers := newPeerHosts(cfg, name)
	b := plan.Builder{R: r, Unprivileged: p.UID != 0, NoDevices: remoteNoDevices, Hosts: peers.reader}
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
