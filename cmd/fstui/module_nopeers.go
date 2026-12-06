// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_noremote && !fstui_nozfs && !fstui_nowrite && !fstui_demo

package main

import (
	"context"
	"errors"

	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
)

// peerHosts reaches no other host in a build without remote hosts.
type peerHosts struct{}

func newPeerHosts(config.Config, string) *peerHosts { return &peerHosts{} }

var errNoPeers = errors.New("this fstui reaches no other hosts")

func (*peerHosts) reader(context.Context, string) (zfs.TransferTarget, error) { return nil, errNoPeers }

func (*peerHosts) remote(context.Context, string) (*execute.Remote, string, error) {
	return nil, "", errNoPeers
}
