// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nobtrfs && !fstui_nowrite

package main

import (
	"context"
	"slices"

	"github.com/nuclear-gumbo/fstui/internal/btrfs/plan"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/actions"
	"github.com/nuclear-gumbo/fstui/internal/ui/btrfsactions"
)

// addBtrfsChanges adds the Btrfs changes b plans to the write module's,
// or makes them its only ones without ZFS; tools are the btrfs command
// (nil in the demo, whose changes are simulated). settings are the ones
// the Btrfs views share, for the scrub and balance settings.
func addBtrfsChanges(h writeHooks, b plan.Builder, tools *execute.Tools, settings *config.Config) writeHooks {
	offers := btrfsactions.Offers(b, settings)
	if h.offers == nil {
		h.offers, h.rebuild, h.tools = offers, b.Build, tools
		return h
	}
	zfsRebuild, zfsPerms := h.rebuild, h.perms
	h.offers = actions.Either(offers, h.offers)
	h.rebuild = func(ctx context.Context, op mutate.Op, params map[string]string) (*mutate.Plan, error) {
		if slices.Contains(plan.Ops, op) {
			return b.Build(ctx, op, params)
		}
		return zfsRebuild(ctx, op, params)
	}
	if tools != nil {
		h.tools = h.tools.With(tools)
	}
	if zfsPerms != nil { // delegated ZFS permissions mean nothing to Btrfs: its plans need root
		h.perms = func(t ui.Target) actions.Permissions {
			if t.Backend == btrfsactions.Backend {
				return nil
			}
			return zfsPerms(t)
		}
	}
	return h
}
