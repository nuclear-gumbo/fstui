// SPDX-License-Identifier: GPL-3.0-or-later

package snapfiles

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/execute"
)

// remoteHere is the remote reader run on this machine with the real ls,
// and a tree of names with spaces, tabs, newlines, arrows, quotes and
// backslashes, a symlink, and a snapshot.
func remoteHere(t *testing.T) (Remote, Tree) {
	t.Helper()
	tools, err := execute.Resolve(execute.Ls)
	if err != nil {
		t.Skip("no ls:", err)
	}
	now := map[string]string{"sub/": ""}
	for _, n := range []string{"a b", "tab\tx", "new\nline", "arrow -> x", `quo"te`, `back\slash`, "ünï", "-dash"} {
		now[n] = n
	}
	tr := tree(t, now, map[string]string{"gone": "g", "sub/in": "i"})
	if err := os.Symlink("/etc", filepath.Join(tr.Mountpoint, "link")); err != nil {
		t.Fatal(err)
	}
	return Remote{Run: execute.NewRunner(tools)}, tr
}

// The remote reader lists what the local one does: every name, its type,
// mode, size and time.
func TestRemoteListMatchesLocal(t *testing.T) {
	remote, tr := remoteHere(t)
	ctx := context.Background()
	for _, c := range []struct{ root, rel string }{{tr.Mountpoint, ""}, {tr.SnapshotRoot("s1"), ""}, {tr.SnapshotRoot("s1"), "sub"}} {
		want, err1 := Local{}.List(ctx, c.root, c.rel)
		got, err2 := remote.List(ctx, c.root, c.rel)
		if err := errors.Join(err1, err2); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want))) {
			t.Fatalf("%s/%s: names %q, want %q", c.root, c.rel, slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
		}
		for n, w := range want {
			if g := got[n]; !sameInfo(g, w) {
				t.Errorf("%q: remote %+v, local %+v", n, g, w)
			}
		}
	}
	d, err := Tree{Mountpoint: tr.Mountpoint, Snapshots: tr.Snapshots, FS: remote}.Read(ctx, "")
	if err != nil || entry(t, d, "gone").State() != Deleted || entry(t, d, "new\nline").State() != New {
		t.Errorf("remote tree: %+v, %v", d, err)
	}
}

// Stat describes a path as Local does, a symlink itself and not where it
// leads; a missing path is fs.ErrNotExist, and a live folder that is a
// symlink is not listed.
func TestRemoteStat(t *testing.T) {
	remote, tr := remoteHere(t)
	ctx := context.Background()
	for _, n := range []string{"a b", "link", "sub"} {
		p := filepath.Join(tr.Mountpoint, n)
		want, _ := Local{}.Stat(ctx, p)
		got, err := remote.Stat(ctx, p)
		if err != nil || !sameInfo(got.Info, want.Info) || got.UID != want.UID || got.GID != want.GID || got.Ino != want.Ino {
			t.Errorf("%s: remote %+v, %v; local %+v", n, got, err, want)
		}
	}
	if _, err := remote.Stat(ctx, filepath.Join(tr.Mountpoint, "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	if _, err := remote.List(ctx, tr.Mountpoint, "link"); !errors.Is(err, ErrBadPath) {
		t.Errorf("a live folder that is a symlink was listed: %v", err)
	}
}

func sameInfo(a, b Info) bool {
	return a.Dir == b.Dir && a.Mode == b.Mode && (a.Dir || a.Size == b.Size) && a.ModTime.Equal(b.ModTime)
}
