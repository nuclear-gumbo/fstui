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
	"strings"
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
		want, err1 := Local{}.List(ctx, c.root, c.rel, 1000)
		got, err2 := remote.List(ctx, c.root, c.rel, 1000)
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
	if _, err := remote.List(ctx, tr.Mountpoint, "link", 1000); !errors.Is(err, ErrBadPath) {
		t.Errorf("a live folder that is a symlink was listed: %v", err)
	}
}

func sameInfo(a, b Info) bool {
	return a.Dir == b.Dir && a.Mode == b.Mode && (a.Dir || a.Size == b.Size) && a.ModTime.Equal(b.ModTime)
}

// Over ssh as here: a folder that is a file now is not here, and a
// symlink anywhere on the live path is refused.
func TestRemoteFileAndSymlinkOnTheWay(t *testing.T) {
	remote, tr := remoteHere(t)
	ctx := context.Background()
	if _, err := remote.List(ctx, tr.Mountpoint, "a b", 10); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file listed as a folder: %v", err)
	}
	if _, err := remote.List(ctx, tr.SnapshotRoot("s1"), "gone", 10); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file in a snapshot listed as a folder: %v", err)
	}
	if err := os.Symlink(filepath.Join(tr.Mountpoint, "sub"), filepath.Join(tr.Mountpoint, "via")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(tr.Mountpoint, "sub", "deeper"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := remote.List(ctx, tr.Mountpoint, "via/deeper", 10); !errors.Is(err, ErrBadPath) {
		t.Errorf("listed through a symlink on the way: %v", err)
	}
}

// Whatever a host prints, parsing never panics, and a name accepted is
// one name.
func FuzzParseLs(f *testing.F) {
	for _, l := range []string{
		"drwxr-xr-x 2 0 0 4096 1797102571.123 sub",
		"lrwxrwxrwx 1 0 0 4 1797102571.0 link -> /etc",
		"brw-rw---- 1 0 6 8, 0 1797102571.0 sda",
		`-rw-r--r-- 1 0 0 0 1797102571.0 a\ b\057..\000`,
		"-rw-r--r--. 1 0 0 0 1797102571.0 selinux",
	} {
		f.Add(l)
	}
	f.Fuzz(func(t *testing.T, line string) {
		name, _, ok := parseLs(line)
		if ok && oneName(name) && (strings.Contains(name, "/") || name == "..") {
			t.Errorf("%q: name %q", line, name)
		}
	})
}

// A host that sends a name with a slash, or . and .., has it dropped.
func TestRemoteDropsPathNames(t *testing.T) {
	out := "-rw-r--r-- 1 0 0 1 1797102571.0 good\n" +
		"-rw-r--r-- 1 0 0 1 1797102571.0 ..\n" +
		"-rw-r--r-- 1 0 0 1 1797102571.0 \\056\\056\\057etc\n" +
		"-rw-r--r-- 1 0 0 1 1797102571.0 a/b\n"
	got, err := Remote{Run: printer(out)}.List(context.Background(), "/m/.zfs/snapshot/s", "", 10)
	if err != nil || len(got) != 1 || got["good"].Size != 1 {
		t.Errorf("%v, %v", got, err)
	}
}

// printer is a host whose ls prints out.
type printer string

func (p printer) Read(context.Context, execute.Argv) (execute.Result, error) {
	return execute.Result{Stdout: []byte(p)}, nil
}
