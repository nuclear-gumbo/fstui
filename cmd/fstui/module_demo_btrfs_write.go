// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo && !fstui_nobtrfs && !fstui_nowrite

package main

import (
	"github.com/nuclear-gumbo/fstui/internal/btrfs/plan"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/demo"
	"github.com/nuclear-gumbo/fstui/internal/execute"
)

func init() { demoBtrfsWrite = demoBtrfsChanges }

// demoBtrfsChanges adds the Btrfs changes to the demo's, carried out on
// its Btrfs machine as the rest are on its pools.
func demoBtrfsChanges(h writeHooks, d *demo.Btrfs, settings *config.Config) writeHooks {
	zfs := h.simulate
	h.simulate = func(a execute.Argv, stdin []byte) (execute.Result, error) {
		if a.Tool == execute.Btrfs {
			return d.Apply(a)
		}
		return zfs(a, stdin)
	}
	return addBtrfsChanges(h, plan.Builder{Read: d.Reader().Filesystems, Status: d}, nil, settings)
}
