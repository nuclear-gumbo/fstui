// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo && !fstui_nobtrfs

package main

import (
	"context"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/check"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/demo"
	"github.com/nuclear-gumbo/fstui/internal/registry"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/btrfsview"
)

// demoBtrfs is the demo's Btrfs machine, shared by its views, its
// changes and fstui check.
var demoBtrfs = demo.NewBtrfs(time.Now)

func registerBtrfs(r *registry.Registry) {
	r.Add(registry.Module{Name: "btrfs", Kind: registry.Backend, Describe: func(context.Context) string {
		return "the demo's four recorded filesystems (Linux 6.12)"
	}})
}

// btrfsScreens are the Btrfs views of the demo's filesystems.
func btrfsScreens(cfg config.Config) ([]ui.Screen, bool, func(writeHooks) writeHooks) {
	settings := &cfg // shared by the views, updated when the Config view saves
	o := btrfsview.Options{Settings: settings, Now: time.Now, Status: demoBtrfs}
	return btrfsview.Views(demoBtrfs.Reader(), o), true, func(h writeHooks) writeHooks {
		return demoBtrfsWrite(h, demoBtrfs, settings)
	}
}

// btrfsCheckSource is fstui check on the demo's filesystems.
func btrfsCheckSource(config.Config) check.Source {
	return btrfs.CheckSource{Reader: demoBtrfs.Reader(), Scrubs: demoBtrfs}
}

// demoBtrfsWrite adds the Btrfs changes to the demo's: none, unless
// module_demo_btrfs_write.go, built with the write module, sets it.
var demoBtrfsWrite = func(h writeHooks, _ *demo.Btrfs, _ *config.Config) writeHooks { return h }
