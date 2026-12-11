// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nobtrfs && !fstui_nowrite && !fstui_demo

package main

import (
	"os"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/btrfs/plan"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/execute"
)

func init() { withBtrfsWrite = btrfsChanges }

// btrfsChanges adds the Btrfs changes (scrubs, balances) to the write
// module's, or makes them its only ones without ZFS. settings are the
// ones the Btrfs views share, for the scrub and balance settings.
func btrfsChanges(h writeHooks, r *btrfs.Reader, st btrfs.StatusReader, tools *execute.Tools, settings *config.Config) writeHooks {
	b := plan.Builder{Read: r.Filesystems, Status: st, CheckMount: btrfs.CheckMount, Unprivileged: os.Geteuid() != 0}
	return addBtrfsChanges(h, b, tools, settings)
}
