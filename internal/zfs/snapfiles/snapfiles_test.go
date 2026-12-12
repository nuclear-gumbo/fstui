// SPDX-License-Identifier: GPL-3.0-or-later

package snapfiles

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// tree makes a mountpoint with snapshots, newest first (the last is s1),
// each a map of relative path to contents ("/" ends a directory).
func tree(t *testing.T, now map[string]string, snaps ...map[string]string) Tree {
	t.Helper()
	tr := Tree{Mountpoint: filepath.Join(t.TempDir(), "tank")}
	write(t, tr.Mountpoint, now)
	for i, files := range snaps {
		name := "s" + string(rune('0'+len(snaps)-i))
		write(t, tr.SnapshotRoot(name), files)
		tr.Snapshots = append(tr.Snapshots, Snapshot{Name: name})
	}
	return tr
}

// write makes files below root; a file's time follows its length, so
// equal contents are the same version.
func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, body := range files {
		p := filepath.Join(root, rel)
		if strings.HasSuffix(rel, "/") {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, time.Unix(1e9, 0), time.Unix(1e9+int64(len(body)), 0)); err != nil {
			t.Fatal(err)
		}
	}
}

func entry(t *testing.T, d Dir, name string) Entry {
	t.Helper()
	for _, e := range d.Entries {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("%s not listed in %+v", name, d.Entries)
	return Entry{}
}

// Each name gets its state: deleted, changed, unchanged or new, and the
// distinct versions the snapshots hold, newest first.
func TestStates(t *testing.T) {
	tr := tree(
		t,
		map[string]string{"same": "a", "changed": "now!", "new": "n"},
		map[string]string{"same": "a", "changed": "v2", "gone": "x"},
		map[string]string{"same": "a", "changed": "v2", "gone": "x"},
		map[string]string{"same": "a", "changed": "v_1", "gone": "old"},
	)
	d, err := tr.Read(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]State{"same": Unchanged, "changed": Changed, "new": New, "gone": Deleted} {
		if got := entry(t, d, name).State(); got != want {
			t.Errorf("%s: state %d, want %d", name, got, want)
		}
	}
	if vs := entry(t, d, "changed").Versions; len(vs) != 2 || vs[0].Snapshot != "s3" || vs[0].Held != 2 || vs[1].Snapshot != "s1" {
		t.Errorf("changed: versions %+v", vs)
	}
	if vs := entry(t, d, "gone").Versions; len(vs) != 2 || vs[0].Size != 1 || vs[1].Size != 3 {
		t.Errorf("gone: versions %+v", vs)
	}
	if len(entry(t, d, "same").Versions) != 0 || d.Read != 3 {
		t.Errorf("same: %+v; read %d", entry(t, d, "same"), d.Read)
	}
	for _, e := range d.Entries {
		if e.Name == ".zfs" {
			t.Error("the snapshot directory is listed as an entry")
		}
	}
}

// A directory deleted since the snapshots is read from them; one that
// leaves the filesystem is refused.
func TestDeletedDirectoryAndBadPaths(t *testing.T) {
	tr := tree(t, map[string]string{"keep": "k"}, map[string]string{"photos/a.jpg": "jpg", "keep": "k"})
	d, err := tr.Read(context.Background(), "photos")
	if err != nil || entry(t, d, "a.jpg").State() != Deleted {
		t.Fatalf("photos: %+v, %v", d, err)
	}
	top, _ := tr.Read(context.Background(), "")
	if e := entry(t, top, "photos"); e.State() != Deleted || !e.Versions[0].Dir {
		t.Errorf("photos at the top: %+v", e)
	}
	for _, bad := range []string{"../etc", "photos/../../x", "a\x00b"} {
		if _, err := tr.Read(context.Background(), bad); !errors.Is(err, ErrBadPath) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// A symlink in the tree cannot lead the reader out of it.
func TestSymlinkStaysInside(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}
	tr := tree(t, map[string]string{"x": "x"}, map[string]string{"x": "x"})
	if err := os.Symlink(outside, filepath.Join(tr.Mountpoint, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(tr.SnapshotRoot("s1"), "out")); err != nil {
		t.Fatal(err)
	}
	d, err := tr.Read(context.Background(), "out")
	if err == nil && len(d.Entries) > 0 {
		t.Errorf("read through a symlink out of the tree: %+v", d.Entries)
	}
}

// Noise is marked and counted; the snapshots past the limit, the
// oldest, are not read.
func TestHiddenAndLimit(t *testing.T) {
	tr := tree(
		t, map[string]string{},
		map[string]string{"report.odt": "r", ".report.odt.swp": "s", "#x#": "e"},
		map[string]string{"old": "o"},
	)
	tr.Hide = []string{"*.swp", ".*.swp", "#*#"}
	tr.Limit = 1
	d, err := tr.Read(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if d.Hidden != 2 || entry(t, d, "report.odt").Hidden || !entry(t, d, "#x#").Hidden {
		t.Errorf("hidden %d: %+v", d.Hidden, d.Entries)
	}
	if d.Read != 1 || d.Skipped != 1 || len(d.Entries) != 3 {
		t.Errorf("read %d, skipped %d, entries %+v", d.Read, d.Skipped, d.Entries)
	}
}

// A snapshot's copy of a directory the user may not list is counted,
// and nothing in it is shown.
func TestUnreadableSnapshot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can list any directory")
	}
	tr := tree(t, map[string]string{"private/": ""}, map[string]string{"private/diary": "d"})
	p := filepath.Join(tr.SnapshotRoot("s1"), "private")
	if err := os.Chmod(p, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o755) })
	d, err := tr.Read(context.Background(), "private")
	if err != nil || d.Unreadable != 1 || len(d.Entries) != 0 {
		t.Errorf("private: %+v, %v", d, err)
	}
}

// A folder that is a file now is read from the snapshots that hold it
// as a folder; a folder of many names costs at most the limit.
func TestFileNowFolderBefore(t *testing.T) {
	tr := tree(t, map[string]string{"docs": "a file now"}, map[string]string{"docs/a": "a"})
	d, err := tr.Read(context.Background(), "docs")
	if err != nil || len(d.Entries) != 1 || entry(t, d, "a").State() != Deleted {
		t.Fatalf("docs: %+v, %v", d, err)
	}
	many := map[string]string{}
	for i := range 3000 {
		many[fmt.Sprintf("f%04d", i)] = "x"
	}
	big := tree(t, many)
	big.MaxEntries = 10
	d, err = big.Read(context.Background(), "")
	if err != nil || !d.Truncated || len(d.Entries) != 10 {
		t.Errorf("big: truncated %v, %d entries, %v", d.Truncated, len(d.Entries), err)
	}
}

// A FIFO where a folder was is not a folder now; reading it does not
// wait for a writer.
func TestFIFONotFolder(t *testing.T) {
	tr := tree(t, map[string]string{}, map[string]string{"docs/a": "a"})
	if err := syscall.Mkfifo(filepath.Join(tr.Mountpoint, "docs"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := tr.Read(context.Background(), "docs")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("read: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reading a FIFO blocked")
	}
}
