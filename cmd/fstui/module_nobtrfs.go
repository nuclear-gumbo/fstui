// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_nobtrfs || fstui_demo

package main

import (
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/registry"
	"github.com/nuclear-gumbo/fstui/internal/ui"
)

// registerBtrfs is empty in builds that leave out the Btrfs backend.
func registerBtrfs(*registry.Registry) {}

// btrfsScreens has nothing to open in builds without the Btrfs backend.
func btrfsScreens(config.Config) ([]ui.Screen, bool) { return nil, false }
