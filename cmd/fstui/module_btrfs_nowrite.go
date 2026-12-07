// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nobtrfs && fstui_nowrite && !fstui_demo

package main

import (
	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/execute"
)

// withBtrfsWrite: without the write module, Btrfs is only shown.
func withBtrfsWrite(h writeHooks, _ *btrfs.Reader, _ btrfs.StatusReader, _ *execute.Tools, _ *config.Config) writeHooks {
	return h
}
