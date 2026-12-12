// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// Mount is one mount of a Btrfs filesystem, as /proc/self/mountinfo
// gives it (proc_pid_mountinfo(5)).
type Mount struct {
	Point termtext.Text // where it is mounted
	// Subvolume is the subvolume mounted there ("/", "/home"), and
	// SubvolumeID its ID (5 is the top level).
	Subvolume   termtext.Text
	SubvolumeID uint64
	Source      string // the device mount was given ("/dev/sda2")
	Degraded    bool   // mounted -o degraded: a device is missing
}

// ParseMountinfo reads the Btrfs mounts of /proc/self/mountinfo.
// Paths are octal-escaped there (a space is \040); a line that does not
// have the format is an error, not skipped.
func ParseMountinfo(data string) ([]Mount, error) {
	var out []Mount
	for n, line := range strings.Split(strings.TrimRight(data, "\n"), "\n") {
		if line == "" {
			continue
		}
		// Single spaces only: the kernel escapes space, tab, newline and
		// backslash in paths, not other whitespace (proc_namespace.c,
		// show_mountinfo), which strings.Fields would split on.
		f := strings.Split(line, " ")
		sep := -1
		if len(f) >= 7 {
			if i := slices.Index(f[6:], "-"); i >= 0 {
				sep = 6 + i
			}
		}
		if sep < 0 || len(f) < sep+4 {
			return nil, fmt.Errorf("mountinfo line %d: unexpected format", n+1)
		}
		if f[sep+1] != "btrfs" {
			continue
		}
		m := Mount{Point: termtext.New(unescape(f[4])), Source: unescape(f[sep+2])}
		if err := m.superOptions(f[sep+3]); err != nil {
			return nil, fmt.Errorf("mountinfo line %d: %w", n+1, err)
		}
		out = append(out, m)
	}
	return out, nil
}

// superOptions reads the filesystem's own options: degraded, and which
// subvolume is mounted.
func (m *Mount) superOptions(opts string) error {
	for _, o := range strings.Split(opts, ",") {
		k, v, _ := strings.Cut(o, "=")
		switch k {
		case "degraded":
			m.Degraded = true
		case "subvol":
			m.Subvolume = termtext.New(unescape(v))
		case "subvolid":
			id, err := strconv.ParseUint(v, 10, 64)
			if err != nil {
				return fmt.Errorf("subvolid %q", v)
			}
			m.SubvolumeID = id
		}
	}
	return nil
}

// unescape undoes mountinfo's octal escapes (\040 space, \011 tab, \012
// newline, \134 backslash).
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// AttachMounts gives each filesystem its mounts: a mount belongs to the
// filesystem whose sysfs devices/ holds its source device's kernel name.
// resolve turns a source ("/dev/mapper/x") into that name ("dm-0"); a
// source it cannot resolve is matched by its own base name.
func AttachMounts(fss []Filesystem, mounts []Mount, resolve func(string) (string, error)) {
	for _, m := range mounts {
		node := filepath.Base(m.Source)
		if resolve != nil {
			if r, err := resolve(m.Source); err == nil {
				node = filepath.Base(r)
			}
		}
		for i := range fss {
			if slices.Contains(fss[i].Nodes, node) {
				fss[i].Mounts = append(fss[i].Mounts, m)
				break
			}
		}
	}
}

// Degraded reports whether any mount of f is degraded.
func (f Filesystem) Degraded() bool {
	return slices.ContainsFunc(f.Mounts, func(m Mount) bool { return m.Degraded })
}
