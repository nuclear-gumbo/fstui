// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"fmt"
	"path"

	"go.yaml.in/yaml/v3"
)

// Recovery holds the settings of file recovery from ZFS snapshots.
type Recovery struct {
	// Snapshots bounds how many of the newest snapshots are read for
	// each folder: reading one mounts it.
	Snapshots int
	// Hide are patterns (path.Match) of names hidden as temporary:
	// editor swap and backup files, locks, partial downloads, caches.
	Hide []string
}

// DefaultHide are the names file recovery hides until asked.
var DefaultHide = []string{
	"*.swp", "*.swo", "*.swx", "*~", ".#*", "#*#",
	"*.tmp", "*.temp", "*.part", "*.partial", "*.crdownload", "*.download",
	".~lock.*#", "~$*", ".nfs*", ".Trash-*", ".cache", "__pycache__", "*.pyc",
}

// setRecoveryHide reads recovery.hide: a pattern or a list of them.
func setRecoveryHide(_ *applier, c *Config, n *yaml.Node) error {
	ps, err := stringList(n)
	if err != nil {
		return err
	}
	for _, p := range ps {
		if _, err := path.Match(p, ""); err != nil {
			return fmt.Errorf("%q: not a pattern (* ? [abc] as in a shell): %w", p, err)
		}
	}
	c.Recovery.Hide = ps
	return nil
}
