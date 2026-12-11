// SPDX-License-Identifier: GPL-3.0-or-later

// Package recordings reads a recorded scenario: a directory of files, or,
// where the directory holds base.txt, the files of the base scenario it
// names with the directory's own over them and those listed in
// removed.txt left out (scripts/dedupe-recordings.sh).
package recordings

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// Scenario returns every file of the scenario in directory dir of fsys,
// by path relative to dir ("sysfs/label").
func Scenario(fsys fs.FS, dir string) (map[string][]byte, error) {
	files, err := base(fsys, dir)
	if err != nil {
		return nil, err
	}
	return files, own(fsys, dir, files)
}

// own adds the files of directory dir itself to files.
func own(fsys fs.FS, dir string, files map[string][]byte) error {
	err := fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(p, dir+"/")
		if rel == "base.txt" || rel == "removed.txt" {
			return nil
		}
		data, err := fs.ReadFile(fsys, p)
		files[rel] = data
		return err //nolint:wrapcheck // fs names the file
	})
	if err != nil {
		return fmt.Errorf("recording %s: %w", dir, err)
	}
	return nil
}

// base is the files of the scenario dir is based on, less those it
// removed; none if it names no base. A base is a whole recording, never
// itself based on another.
func base(fsys fs.FS, dir string) (map[string][]byte, error) {
	b, err := fs.ReadFile(fsys, path.Join(dir, "base.txt"))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string][]byte{}, nil
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // fs names the file
	}
	name := strings.TrimSpace(string(b))
	if name == "" || strings.Contains(name, "/") || name == "." || name == ".." {
		return nil, fmt.Errorf("%s/base.txt: %q is not a scenario", dir, name)
	}
	from := path.Join(path.Dir(dir), name)
	if _, err := fs.Stat(fsys, path.Join(from, "base.txt")); err == nil {
		return nil, fmt.Errorf("%s/base.txt: %s is itself based on another", dir, name)
	}
	files := map[string][]byte{}
	if err := own(fsys, from, files); err != nil {
		return nil, err
	}
	removed, err := fs.ReadFile(fsys, path.Join(dir, "removed.txt"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err //nolint:wrapcheck // fs names the file
	}
	for _, n := range strings.Fields(string(removed)) {
		delete(files, n)
	}
	return files, nil
}
