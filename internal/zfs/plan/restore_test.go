// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package plan

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/zfs/snapfiles"
)

// restoreTree is the mountpoint /tank holding docs/now.txt, with
// snapshot s1 holding docs/now.txt and docs/gone.txt and the folder
// old/, in a folder of the test's own that the builder takes for / (as
// the demo's), so the checks on the way up end there, whoever runs it.
func restoreTree(t *testing.T) (b Builder, mnt, root string) {
	t.Helper()
	root = t.TempDir()
	if err := os.Chmod(root, 0o755); err != nil { // whatever the umask
		t.Fatal(err)
	}
	b, mnt = Builder{FileRoot: root}, "/tank"
	for p, body := range map[string]string{
		"docs/now.txt":                    "now",
		".zfs/snapshot/s1/docs/now.txt":   "then",
		".zfs/snapshot/s1/docs/gone.txt":  "gone",
		".zfs/snapshot/s1/old/letter.txt": "dear",
	} {
		full := filepath.Join(root, mnt, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return b, mnt, root
}

// folderOwner is who a restore into the test's folders runs as: the
// user running the test, or no one else when that is root.
func folderOwner(t *testing.T, as *execute.Identity) bool {
	t.Helper()
	if os.Geteuid() == 0 {
		return as == nil
	}
	return as != nil && as.UID == uint32(os.Getuid())
}

var restoreNow = time.Date(2026, 12, 12, 9, 30, 0, 0, time.UTC)

func ops(p *mutate.Plan) []string {
	var out []string
	for _, a := range p.Steps {
		out = append(out, string(a.Tool)+" "+strings.Join(a.Operands, " "))
	}
	return out
}

// A deleted file goes back to its own path; one still there is restored
// beside it, or in its place once it is moved aside. Nothing is
// replaced, and the copy runs as the folder's owner.
func TestRestoreFile(t *testing.T) {
	b, mnt, _ := restoreTree(t)
	snap := filepath.Join(mnt, ".zfs/snapshot/s1")
	ctx := context.Background()
	p, err := b.RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "docs/gone.txt"}, restoreNow)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"cp " + snap + "/docs/gone.txt " + mnt + "/docs/gone.txt"}; !slices.Equal(ops(p), want) || p.Op != mutate.FileRestore || len(p.Blocked) > 0 {
		t.Errorf("deleted: %q, op %v, blocked %q", ops(p), p.Op, p.Blocked)
	}
	if as := p.Steps[0].As; !folderOwner(t, as) {
		t.Errorf("runs as %+v, want the folder's owner", as)
	}
	if !slices.Equal(p.Steps[0].Options, restoreCopy) {
		t.Errorf("cp options %q", p.Steps[0].Options)
	}
	p, _ = b.RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "docs/now.txt"}, restoreNow)
	if want := []string{"cp " + snap + "/docs/now.txt " + mnt + "/docs/now.txt.restored-s1"}; !slices.Equal(ops(p), want) {
		t.Errorf("beside: %q", ops(p))
	}
	p, _ = b.RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "docs/now.txt", Replace: true}, restoreNow)
	want := []string{
		"mv " + mnt + "/docs/now.txt " + mnt + "/docs/now.txt.before-restore-20261212-093000",
		"cp " + snap + "/docs/now.txt " + mnt + "/docs/now.txt",
	}
	if !slices.Equal(ops(p), want) || p.Op != mutate.FileRestoreReplace || len(p.Blocked) > 0 {
		t.Errorf("replace: %q, op %v, blocked %q", ops(p), p.Op, p.Blocked)
	}
	if _, err := b.RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "docs/gone.txt", Replace: true}, restoreNow); err == nil {
		t.Error("replacing what is not there was planned")
	}
	if p.Params != nil {
		t.Errorf("a restore carries params, so it could be saved: %v", p.Params)
	}
}

// A restore is blocked when its folder is gone, when the name it would
// create exists, and when cp could replace a file; the re-check sees a
// name appear.
func TestRestoreBlocked(t *testing.T) {
	b, mnt, root := restoreTree(t)
	ctx := context.Background()
	p, _ := b.RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "old/letter.txt"}, restoreNow)
	if len(p.Blocked) == 0 || !strings.Contains(p.Blocked[0], "restore it first") {
		t.Errorf("folder gone: %q", p.Blocked)
	}
	if err := os.WriteFile(filepath.Join(root, mnt, "docs/now.txt.restored-s1"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	p, _ = b.RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "docs/now.txt"}, restoreNow)
	if len(p.Blocked) != 1 || !strings.Contains(p.Blocked[0], "already exists") {
		t.Errorf("name taken: %q", p.Blocked)
	}
	old := b
	old.CopyVersion = func(context.Context) (bool, string) { return false, "9.1" }
	p, _ = old.RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "docs/gone.txt"}, restoreNow)
	if len(p.Blocked) != 1 || !strings.Contains(p.Blocked[0], "this system has 9.1") {
		t.Errorf("old cp: %q", p.Blocked)
	}
	if err := os.WriteFile(filepath.Join(root, mnt, "docs/gone.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	now, _ := p.Recheck(ctx)
	if d := p.Baseline.Diff(now); len(d) == 0 {
		t.Error("the re-check missed a file appearing where the restore goes")
	}
	if _, err := b.RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "../etc/passwd"}, restoreNow); err == nil {
		t.Error("a path out of the filesystem was planned")
	}
}

// lsHost is a host whose ls -di describes the paths it has: mode, uid
// and gid by path.
type lsHost map[string]string

func (h lsHost) Read(_ context.Context, a execute.Argv) (execute.Result, error) {
	p := a.Operands[len(a.Operands)-1]
	st, ok := h[p]
	if !ok {
		msg := termtext.New("ls: cannot access '" + p + "': No such file or directory\n")
		return execute.Result{ExitCode: 2, Stderr: msg}, &execute.CommandError{Argv: a, ExitCode: 2, Stderr: msg}
	}
	mode, ids, _ := strings.Cut(st, " ")
	uid, gid, _ := strings.Cut(ids, " ")
	return execute.Result{Stdout: []byte("7 " + mode + " 2 " + uid + " " + gid + " 4096 1797102571.0 " + p + "\n")}, nil
}

// A restore into a folder someone else owns runs as them, with their
// own primary group, not the folder's. Into one root owns it runs as root only when no folder on the
// way can be changed by anyone else.
func TestRestoreAs(t *testing.T) {
	host := snapfiles.Remote{Run: lsHost{
		"/": "drwxr-xr-x 0 0", "/srv": "drwxrwxrwt 0 0", "/srv/a": "drwxr-xr-x 0 0",
		"/data": "drwxr-xr-x 0 0", "/data/b": "drwxr-x--- 1000 100", "/data/c": "drwxr-xr-x 0 0",
		"/link": "lrwxrwxrwx 0 0", "/link/d": "drwxr-xr-x 0 0", "/data/e": "drwxr-xr-x 2000 2000",
	}}
	passwd := func(context.Context) ([]byte, error) {
		return []byte("root:x:0:0:root:/root:/bin/sh\nalice:x:1000:1000::/home/alice:/bin/sh\n"), nil
	}
	ctx := context.Background()
	for _, c := range []struct {
		dir     string
		as      *execute.Identity
		blocked string
	}{
		{"/srv/a", nil, "/srv is writable by users other than root"},
		{"/data/b", &execute.Identity{UID: 1000, GID: 1000}, ""},
		{"/data/e", nil, "belongs to user 2000, who has no account here"},
		{"/data/c", nil, ""},
		{"/link/d", nil, "/link is a symbolic link"},
	} {
		p := &mutate.Plan{}
		id := Builder{Files: host, Passwd: passwd}.restoreAs(ctx, p, "/", c.dir, "")
		blocked := strings.Join(p.Blocked, "; ")
		sameAs := id == nil && c.as == nil || id != nil && c.as != nil && *id == *c.as
		if !sameAs || c.blocked == "" && blocked != "" || !strings.Contains(blocked, c.blocked) {
			t.Errorf("%s: as %+v, blocked %q", c.dir, id, p.Blocked)
		}
	}
	p := &mutate.Plan{}
	if id := (Builder{Files: host, Unprivileged: true}).restoreAs(ctx, p, "/", "/srv/a", ""); id != nil || len(p.Blocked) > 0 {
		t.Errorf("unprivileged: %+v, %q", id, p.Blocked)
	}
}

func TestPasswdGroup(t *testing.T) {
	passwd := []byte("root:x:0:0:root:/root:/bin/sh\nbad:x:7\nbob:x:1001:1001::/home/bob:/bin/sh\nodd:x:1002:x::/:/bin/sh")
	for uid, want := range map[uint32]int{0: 0, 1001: 1001, 1002: -1, 7: -1, 4242: -1} {
		gid, ok := PasswdGroup(passwd, uid)
		if want < 0 && ok || want >= 0 && (!ok || gid != uint32(want)) {
			t.Errorf("uid %d: %d, %v", uid, gid, ok)
		}
	}
}

func TestCopyNoClobber(t *testing.T) {
	for out, want := range map[string]bool{
		"cp (GNU coreutils) 9.7\nCopyright": true,
		"cp (GNU coreutils) 9.5\n":          true,
		"cp (GNU coreutils) 10.0\n":         true,
		"cp (GNU coreutils) 9.1\n":          false,
		"BusyBox v1.36.1":                   false,
	} {
		if got, v := CopyNoClobber([]byte(out)); got != want {
			t.Errorf("%q: %v (%s), want %v", out, got, v, want)
		}
	}
}

// Snapshot names that are not one name, and a relative mountpoint, are
// refused before any path is made of them.
func TestRestoreBadNames(t *testing.T) {
	b, mnt, _ := restoreTree(t)
	for _, r := range []FileRestore{
		{Mountpoint: mnt, Snapshot: "..", Rel: "docs/gone.txt"},
		{Mountpoint: mnt, Snapshot: "s1/../..", Rel: "docs/gone.txt"},
		{Mountpoint: mnt, Snapshot: "", Rel: "docs/gone.txt"},
		{Mountpoint: "tank", Snapshot: "s1", Rel: "docs/gone.txt"},
	} {
		if _, err := b.RestoreFile(context.Background(), r, restoreNow); err == nil {
			t.Errorf("%+v was planned", r)
		}
	}
}
