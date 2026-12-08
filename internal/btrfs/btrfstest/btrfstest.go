// SPDX-License-Identifier: GPL-3.0-or-later

// Package btrfstest reads the filesystems recorded by
// scripts/capture-btrfs.sh, for tests of what is built on package btrfs.
package btrfstest

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
)

// Version is the btrfs-progs version the recordings were made with, and
// their directory's name (Linux 6.12).
const Version = "6.14"

// Dir is the recordings' directory, found from the test's own directory
// (go test runs in the package's): the nearest one above with go.mod.
func Dir(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, "testdata", "btrfs", Version)
		}
		up := filepath.Dir(dir)
		if up == dir {
			t.Fatal("no go.mod above the test's directory")
		}
		dir = up
	}
}

// File is one recorded file of a scenario.
func File(t testing.TB, scenario, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(Dir(t), scenario, name)) //nolint:gosec // test data
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Reader reads the scenarios' filesystems together, as one machine with
// each mounted at /mnt/<scenario>. Their device nodes must differ.
// Subvolumes are not listed (List is nil).
func Reader(t testing.TB, scenarios ...string) *btrfs.Reader {
	t.Helper()
	sys := fstest.MapFS{"features/raid1c34": &fstest.MapFile{Data: []byte("0\n")}}
	var mountinfo strings.Builder
	for _, s := range scenarios {
		uuid := strings.TrimSpace(File(t, s, "uuid.txt"))
		root := filepath.Join(Dir(t), s, "sysfs")
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			sys[uuid+"/"+filepath.ToSlash(rel)] = &fstest.MapFile{Data: []byte(File(t, s, filepath.Join("sysfs", rel)))}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(strings.TrimSpace(File(t, s, "sysfs-devices.txt")), "\n") {
			node, _, _ := strings.Cut(line, " ")
			sys[uuid+"/devices/"+node] = &fstest.MapFile{Mode: fs.ModeSymlink}
		}
		mountinfo.WriteString(strings.ReplaceAll(File(t, s, "mountinfo.txt"), " MNT ", " /mnt/"+s+" "))
	}
	info := mountinfo.String()
	return &btrfs.Reader{Sys: sys, Mountinfo: func() ([]byte, error) { return []byte(info), nil }}
}
