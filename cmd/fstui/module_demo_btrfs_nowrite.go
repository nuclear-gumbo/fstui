// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo && !fstui_nobtrfs && fstui_nowrite

package main

import (
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/demo"
)

// demoBtrfsWrite: without the write module, the demo's Btrfs is shown only.
func demoBtrfsWrite(h writeHooks, _ *demo.Btrfs, _ *config.Config) writeHooks { return h }
