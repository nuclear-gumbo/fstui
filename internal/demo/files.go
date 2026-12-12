// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo

package demo

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/zfs/snapfiles"
)

// Files is a made-up home folder and its snapshots under Root, for file
// recovery: what a mountpoint holds now, and under .zfs/snapshot what
// each snapshot held.
type Files struct{ Root string }

// fileVersion is one file's contents from a snapshot on (by index,
// oldest first), until a later version or until deleted.
type fileVersion struct {
	from    int
	body    string
	deleted bool // gone from this snapshot on, and now
}

// homeFiles are the home folder's files and their history over the two
// recorded snapshots (0 the older, 1 the newer); a from of -1 is now
// only.
var homeFiles = map[string][]fileVersion{
	"documents/plan.odt":                 {{0, "plan, first draft", false}, {1, "plan, second draft, longer", false}, {-1, "plan, final, much longer than before", false}},
	"documents/report.odt":               {{0, "quarterly report", false}, {-1, "", true}},
	"documents/.~lock.report.odt#":       {{1, "lock", false}, {-1, "", true}},
	"documents/notes.txt":                {{0, "notes", false}},
	"documents/.notes.txt.swp":           {{1, "swap", false}, {-1, "", true}},
	"photos/2025/beach.jpg":              {{0, "a beach, in JPEG", false}, {-1, "", true}},
	"photos/2025/harbour.jpg":            {{0, "a harbour, in JPEG", false}, {-1, "", true}},
	"photos/2026/mountain.jpg":           {{1, "a mountain, in JPEG", false}},
	"photos/2026/mountain.jpg.part":      {{1, "half a download", false}, {-1, "", true}},
	".config/app/settings.conf":          {{0, "theme=light", false}, {1, "theme=dark\nfont=large", false}, {-1, "theme=dark", false}},
	"downloads/installer.iso.crdownload": {{1, "partial", false}, {-1, "", true}},
}

// MakeFiles writes the home folder at mountpoint below root, now and in
// snaps (short names, oldest first), and returns the Files that restore
// into it.
func MakeFiles(root, mountpoint string, snaps []string) (Files, error) {
	f := Files{Root: root}
	base := time.Date(2026, 11, 2, 9, 0, 0, 0, time.Local)
	mnt := filepath.Join(root, mountpoint)
	for path, versions := range homeFiles {
		for i, s := range snaps {
			if v, ok := versionAt(versions, i); ok {
				if err := writeFile(filepath.Join(snapfiles.Tree{Mountpoint: mnt}.SnapshotRoot(s), path), v, base); err != nil {
					return f, err
				}
			}
		}
		if v, ok := versionAt(versions, -1); ok {
			if err := writeFile(filepath.Join(mnt, path), v, base); err != nil {
				return f, err
			}
		}
	}
	for _, s := range snaps { // a snapshot of an empty folder is still a folder
		if err := os.MkdirAll(snapfiles.Tree{Mountpoint: mnt}.SnapshotRoot(s), 0o750); err != nil {
			return f, fmt.Errorf("demo files: %w", err)
		}
	}
	return f, nil
}

// versionAt is the version snapshot i (or now, -1) holds, if any.
func versionAt(versions []fileVersion, i int) (fileVersion, bool) {
	var held fileVersion
	ok := false
	for _, v := range versions {
		switch {
		case v.from == -1 && i == -1, v.from >= 0 && (i == -1 || v.from <= i):
			held, ok = v, !v.deleted
		}
	}
	return held, ok
}

// writeFile writes v, its time set by its first snapshot.
func writeFile(path string, v fileVersion, base time.Time) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("demo files: %w", err)
	}
	if err := os.WriteFile(path, []byte(v.body), 0o600); err != nil {
		return fmt.Errorf("demo files: %w", err)
	}
	t := base.Add(time.Duration(v.from+1) * 9 * 24 * time.Hour)
	if v.from < 0 {
		t = base.Add(35 * 24 * time.Hour)
	}
	if err := os.Chtimes(path, t, t); err != nil {
		return fmt.Errorf("demo files: %w", err)
	}
	return nil
}

// Handles reports whether a is a restore's step: cp or mv refusing to
// replace anything.
func (f Files) Handles(a execute.Argv) bool {
	return f.Root != "" && (a.Tool == execute.Cp || a.Tool == execute.Mv) && slices.Contains(a.Options, "--update=none-fail")
}

// Apply carries out a restore's step in the demo's folder, never
// outside it.
func (f Files) Apply(a execute.Argv, _ []byte) (execute.Result, error) {
	if len(a.Operands) != 2 {
		return failed(a, fmt.Errorf("%w: %s", errUnsupported, a))
	}
	root, err := os.OpenRoot(f.Root)
	if err != nil {
		return failed(a, fmt.Errorf("demo files: %w", err))
	}
	defer func() { _ = root.Close() }() // the files written are closed
	src, dst := strings.TrimPrefix(a.Operands[0], "/"), strings.TrimPrefix(a.Operands[1], "/")
	if _, err := root.Lstat(dst); err == nil {
		return failed(a, fmt.Errorf("not replacing '%s'", a.Operands[1]))
	}
	if a.Tool == execute.Mv {
		err = root.Rename(src, dst)
	} else {
		err = copyTree(root, src, dst)
	}
	if err != nil {
		return failed(a, err)
	}
	return execute.Result{Duration: 2 * time.Millisecond}, nil
}

// copyTree copies a file or folder within root, keeping modes and times.
func copyTree(root *os.Root, src, dst string) error {
	err := fs.WalkDir(root.FS(), src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		to := filepath.Join(dst, strings.TrimPrefix(p, src))
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		if d.IsDir() {
			err = root.Mkdir(to, info.Mode().Perm())
		} else {
			var body []byte
			if body, err = root.ReadFile(p); err == nil {
				err = root.WriteFile(to, body, info.Mode().Perm())
			}
		}
		if err != nil {
			return fmt.Errorf("cannot create '/%s': %w", to, err)
		}
		return root.Chtimes(to, info.ModTime(), info.ModTime())
	})
	if err != nil {
		return fmt.Errorf("copying /%s: %w", src, err)
	}
	return nil
}
