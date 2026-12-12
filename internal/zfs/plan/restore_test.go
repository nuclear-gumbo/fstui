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

	"github.com/nuclear-gumbo/fstui/internal/mutate"
)

// restoreTree is a mountpoint holding docs/now.txt, with snapshot s1
// holding docs/now.txt and docs/gone.txt and the folder old/.
func restoreTree(t *testing.T) string {
	t.Helper()
	mnt := filepath.Join(t.TempDir(), "tank")
	for p, body := range map[string]string{
		"docs/now.txt":                    "now",
		".zfs/snapshot/s1/docs/now.txt":   "then",
		".zfs/snapshot/s1/docs/gone.txt":  "gone",
		".zfs/snapshot/s1/old/letter.txt": "dear",
	} {
		full := filepath.Join(mnt, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return mnt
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
	mnt := restoreTree(t)
	snap := filepath.Join(mnt, ".zfs/snapshot/s1")
	ctx := context.Background()
	p, err := Builder{}.RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "docs/gone.txt"}, restoreNow)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"cp " + snap + "/docs/gone.txt " + mnt + "/docs/gone.txt"}; !slices.Equal(ops(p), want) || p.Op != mutate.FileRestore || len(p.Blocked) > 0 {
		t.Errorf("deleted: %q, op %v, blocked %q", ops(p), p.Op, p.Blocked)
	}
	if as := p.Steps[0].As; as == nil || as.UID != uint32(os.Getuid()) {
		t.Errorf("runs as %+v, want the folder's owner %d", as, os.Getuid())
	}
	if !slices.Equal(p.Steps[0].Options, restoreCopy) {
		t.Errorf("cp options %q", p.Steps[0].Options)
	}
	p, _ = Builder{}.RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "docs/now.txt"}, restoreNow)
	if want := []string{"cp " + snap + "/docs/now.txt " + mnt + "/docs/now.txt.restored-s1"}; !slices.Equal(ops(p), want) {
		t.Errorf("beside: %q", ops(p))
	}
	p, _ = Builder{}.RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "docs/now.txt", Replace: true}, restoreNow)
	want := []string{
		"mv " + mnt + "/docs/now.txt " + mnt + "/docs/now.txt.before-restore-20261212-093000",
		"cp " + snap + "/docs/now.txt " + mnt + "/docs/now.txt",
	}
	if !slices.Equal(ops(p), want) || p.Op != mutate.FileRestoreReplace || len(p.Blocked) > 0 {
		t.Errorf("replace: %q, op %v, blocked %q", ops(p), p.Op, p.Blocked)
	}
	if _, err := (Builder{}).RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "docs/gone.txt", Replace: true}, restoreNow); err == nil {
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
	mnt := restoreTree(t)
	ctx := context.Background()
	p, _ := Builder{}.RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "old/letter.txt"}, restoreNow)
	if len(p.Blocked) == 0 || !strings.Contains(p.Blocked[0], "restore it first") {
		t.Errorf("folder gone: %q", p.Blocked)
	}
	if err := os.WriteFile(filepath.Join(mnt, "docs/now.txt.restored-s1"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	p, _ = Builder{}.RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "docs/now.txt"}, restoreNow)
	if len(p.Blocked) != 1 || !strings.Contains(p.Blocked[0], "already exists") {
		t.Errorf("name taken: %q", p.Blocked)
	}
	old := Builder{CopyVersion: func(context.Context) (bool, string) { return false, "9.1" }}
	p, _ = old.RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "docs/gone.txt"}, restoreNow)
	if len(p.Blocked) != 1 || !strings.Contains(p.Blocked[0], "this system has 9.1") {
		t.Errorf("old cp: %q", p.Blocked)
	}
	if err := os.WriteFile(filepath.Join(mnt, "docs/gone.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	now, _ := p.Recheck(ctx)
	if d := p.Baseline.Diff(now); len(d) == 0 {
		t.Error("the re-check missed a file appearing where the restore goes")
	}
	if _, err := (Builder{}).RestoreFile(ctx, FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "../etc/passwd"}, restoreNow); err == nil {
		t.Error("a path out of the filesystem was planned")
	}
}

// As root, a restore into a folder root owns runs as root only when no
// directory on the way can be changed by anyone else: /tmp can.
func TestRestoreAsRoot(t *testing.T) {
	p := &mutate.Plan{}
	if id := (Builder{}).restoreAs(context.Background(), p, "/", "/tmp", ""); id != nil {
		t.Fatalf("copies into /tmp as %+v", id)
	}
	if len(p.Blocked) == 0 || !strings.Contains(p.Blocked[0], "/tmp is writable by users other than root") {
		t.Errorf("blocked: %q", p.Blocked)
	}
	p = &mutate.Plan{}
	if id := (Builder{Unprivileged: true}).restoreAs(context.Background(), p, "/", "/tmp", ""); id != nil || len(p.Blocked) > 0 {
		t.Errorf("unprivileged: %+v, %q", id, p.Blocked)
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
	mnt := restoreTree(t)
	for _, r := range []FileRestore{
		{Mountpoint: mnt, Snapshot: "..", Rel: "docs/gone.txt"},
		{Mountpoint: mnt, Snapshot: "s1/../..", Rel: "docs/gone.txt"},
		{Mountpoint: mnt, Snapshot: "", Rel: "docs/gone.txt"},
		{Mountpoint: "tank", Snapshot: "s1", Rel: "docs/gone.txt"},
	} {
		if _, err := (Builder{}).RestoreFile(context.Background(), r, restoreNow); err == nil {
			t.Errorf("%+v was planned", r)
		}
	}
}
