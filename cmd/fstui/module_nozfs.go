// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_nozfs && !fstui_demo

package main

import (
	"context"

	"github.com/nuclear-gumbo/fstui/internal/check"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/registry"
)

// registerZFS is empty in builds that leave out the ZFS backend.
func registerZFS(*registry.Registry) {}

// zfsScreens has nothing to open in builds without the ZFS backend.
func zfsScreens(config.Config) (opened, error) { return opened{}, nil }

// checkSource has no pools to look at in builds without the ZFS backend.
func checkSource(config.Config) (check.Source, error) { return nil, nil }

// checkStateDir is where fstui check keeps the last kernel event it saw.
func checkStateDir(dir string) string { return dir }

// remoteZFS shows no pools of another host without the ZFS backend.
func remoteZFS(context.Context, *execute.Remote, execute.Probe, string, config.Config) (opened, error) {
	return opened{}, nil
}

// localZFSSummary: no pools are read without the ZFS backend.
func localZFSSummary(context.Context) string { return "" }

// hostZFSSummary: no pools are read without the ZFS backend.
func hostZFSSummary(context.Context, *execute.Remote, execute.Probe) string { return "" }

// remoteZFSCheck checks no pools without the ZFS backend.
func remoteZFSCheck(context.Context, *execute.Remote, execute.Probe, config.Config) (check.Source, check.ZED, error) {
	return nil, check.ZED{}, nil
}
