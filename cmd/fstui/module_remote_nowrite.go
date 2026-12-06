// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_noremote && !fstui_nozfs && !fstui_demo && fstui_nowrite

package main

import (
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
)

// remoteWrite has nothing to give in builds without the write module.
func remoteWrite(*zfs.Reader, *execute.Remote, execute.Probe, string, config.Config) writeHooks {
	return writeHooks{}
}
