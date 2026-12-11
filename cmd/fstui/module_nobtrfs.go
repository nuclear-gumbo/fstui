// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_nobtrfs

package main

import (
	"context"

	"github.com/nuclear-gumbo/fstui/internal/check"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/registry"
	"github.com/nuclear-gumbo/fstui/internal/ui"
)

// registerBtrfs is empty in builds that leave out the Btrfs backend.
func registerBtrfs(*registry.Registry) {}

// remoteBtrfs has nothing to show without the Btrfs backend. It is
// used by the remote module, which some builds leave out.
//
//lint:ignore U1000 used where the remote module is built in
func remoteBtrfs(context.Context, *execute.Remote, execute.Probe, config.Config) ([]ui.Screen, bool) {
	return nil, false
}

// remoteBtrfsCheck has nothing to check without the Btrfs backend.
//
//lint:ignore U1000 used where the remote module is built in
func remoteBtrfsCheck(*execute.Remote, execute.Probe) check.Source { return nil }

// btrfsCheckSource has nothing to check without the Btrfs backend.
func btrfsCheckSource(config.Config) check.Source { return nil }

// btrfsScreens has nothing to open in builds without the Btrfs backend.
func btrfsScreens(config.Config) ([]ui.Screen, bool, func(writeHooks) writeHooks) {
	return nil, false, nil
}

// localBtrfsSummary: no Btrfs is read without the Btrfs backend.
func localBtrfsSummary(context.Context) string { return "" }

// hostBtrfsSummary: no Btrfs is read without the Btrfs backend.
func hostBtrfsSummary(context.Context, *execute.Remote, execute.Probe) string { return "" }
