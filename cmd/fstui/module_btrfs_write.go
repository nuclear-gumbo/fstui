// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nobtrfs && !fstui_nowrite && !fstui_demo

package main

import (
	"context"
	"os"
	"slices"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/btrfs/plan"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/actions"
	"github.com/nuclear-gumbo/fstui/internal/ui/btrfsactions"
)

// withBtrfsWrite adds the Btrfs changes (scrubs, balances) to the write
// module's, or makes them its only ones without ZFS. settings are the
// ones the Btrfs views share, for the scrub and balance settings.
func withBtrfsWrite(h writeHooks, r *btrfs.Reader, st btrfs.StatusReader, tools *execute.Tools, settings *config.Config) writeHooks {
	b := plan.Builder{Read: r.Filesystems, Status: st, Unprivileged: os.Geteuid() != 0}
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
	h.tools = h.tools.With(tools)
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
