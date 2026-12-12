// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_integration && !fstui_nowrite

package zfs_test

import (
	"context"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/testpool"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/plan"
	"github.com/nuclear-gumbo/fstui/internal/zfs/snapfiles"
)

// restoreFixture is a filesystem with snapshot s1, since which
// alice/report.txt, in a folder nobody owns, was deleted and
// etc/app.conf, root's, was changed. It returns the mountpoint and
// nobody's uid and gid.
func restoreFixture(t *testing.T) (mnt string, uid, gid int) {
	t.Helper()
	nobody, err := user.Lookup("nobody")
	if err != nil {
		t.Skip("no user nobody to own a folder")
	}
	uid, _ = strconv.Atoi(nobody.Uid)
	gid, _ = strconv.Atoi(nobody.Gid)
	tp := testpool.New(t, "", 1)
	tp.CreateFilesystem("home")
	mnt = filepath.Join(testpool.Dir, "mnt", tp.Name, "home")
	reachable(t, testpool.Dir, filepath.Join(testpool.Dir, "mnt"), filepath.Join(testpool.Dir, "mnt", tp.Name), mnt)
	writeOwned(t, filepath.Join(mnt, "alice/report.txt"), "first", uid, gid)
	writeOwned(t, filepath.Join(mnt, "etc/app.conf"), "a=1", 0, gid)
	// The folder's group is root's, not its owner's: a restore must run
	// with the owner's own group.
	if err := os.Chown(filepath.Join(mnt, "alice"), uid, 0); err != nil {
		t.Fatal(err)
	}
	tp.Snapshot("home", "s1")
	if err := os.Remove(filepath.Join(mnt, "alice/report.txt")); err != nil {
		t.Fatal(err)
	}
	writeOwned(t, filepath.Join(mnt, "etc/app.conf"), "a=22", 0, gid)
	return mnt, uid, gid
}

// What a snapshot holds is found deleted or changed through
// .zfs/snapshot on a real filesystem.
func TestIntegrationSnapfiles(t *testing.T) {
	mnt, _, _ := restoreFixture(t)
	tree := snapfiles.Tree{Mountpoint: mnt, Snapshots: []snapfiles.Snapshot{{Name: "s1"}}}
	for dir, want := range map[string]snapfiles.State{"alice": snapfiles.Deleted, "etc": snapfiles.Changed} {
		d, err := tree.Read(t.Context(), dir)
		if err != nil || len(d.Entries) != 1 || d.Entries[0].State() != want {
			t.Errorf("%s: %+v, %v", dir, d, err)
		}
	}
}

// A file in a folder another user owns is restored as that user,
// beside nothing and then in place of the current one moved aside; a
// folder root owns below /var/tmp, which others can write, is refused.
func TestIntegrationRestoreFile(t *testing.T) {
	mnt, uid, gid := restoreFixture(t)
	alice := filepath.Join(mnt, "alice")
	write := func(p, body string, owner int) { writeOwned(t, p, body, owner, gid) }
	tools, err := execute.Resolve(execute.ZFS, execute.Zpool, execute.Cp, execute.Mv, execute.Setpriv)
	if err != nil {
		t.Fatal(err)
	}
	run := execute.NewRunner(tools)
	version, err := run.Read(t.Context(), execute.Argv{Tool: execute.Cp, Options: []string{"--version"}})
	if err != nil {
		t.Fatal(err)
	}
	if ok, v := plan.CopyNoClobber(version.Stdout); !ok {
		t.Skipf("cp %s cannot refuse to replace a file", v)
	}
	mode := new(execute.Switch)
	mode.Set(execute.Write)
	pl := &mutate.Pipeline{Mode: mode, Mutator: execute.NewMutator(tools, mode, discard{})}
	b := plan.Builder{R: zfs.NewReader(run)}
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	restore := func(rel string, replace bool) *mutate.Plan {
		t.Helper()
		p, err := b.RestoreFile(t.Context(), plan.FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: rel, Replace: replace}, now)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	ownedBy := func(p string) int {
		t.Helper()
		fi, err := os.Lstat(p)
		if err != nil {
			t.Fatal(err)
		}
		return int(fi.Sys().(*syscall.Stat_t).Uid) //nolint:forcetypeassert // Linux
	}

	p := restore("alice/report.txt", false)
	if len(p.Blocked) > 0 || p.Steps[0].As == nil || int(p.Steps[0].As.UID) != uid || int(p.Steps[0].As.GID) != gid {
		t.Fatalf("plan: blocked %q, steps %+v", p.Blocked, p.Steps)
	}
	if _, err := pl.Run(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	if body, _ := os.ReadFile(filepath.Join(alice, "report.txt")); string(body) != "first" || ownedBy(filepath.Join(alice, "report.txt")) != uid {
		t.Errorf("restored %q, owner %d", body, ownedBy(filepath.Join(alice, "report.txt")))
	}

	write(filepath.Join(alice, "report.txt"), "second", uid)
	if _, err := pl.Run(t.Context(), restore("alice/report.txt", true)); err != nil {
		t.Fatal(err)
	}
	aside := filepath.Join(alice, "report.txt.before-restore-20261212-100000")
	if body, _ := os.ReadFile(aside); string(body) != "second" {
		t.Errorf("moved aside: %q", body)
	}
	if body, _ := os.ReadFile(filepath.Join(alice, "report.txt")); string(body) != "first" {
		t.Errorf("in its place: %q", body)
	}

	p = restore("etc/app.conf", false)
	if len(p.Blocked) == 0 || !strings.Contains(strings.Join(p.Blocked, "\n"), "/var/tmp is writable by users other than root") {
		t.Errorf("root through /var/tmp: blocked %q", p.Blocked)
	}
}

// Over ssh, to this machine as root: the remote reader finds what the
// local one does, and a restore into a folder nobody owns runs there as
// nobody, through setpriv by the host's own path.
func TestIntegrationRestoreRemote(t *testing.T) {
	rem := remoteTo(t, "FSTUI_TEST_SSH_HOST")
	p, err := rem.Probe(t.Context())
	if err != nil || p.UID != 0 {
		t.Fatalf("probe: uid %d, %v", p.UID, err)
	}
	if err := p.Require(execute.Ls, execute.Cp, execute.Setpriv); err != nil {
		t.Skip(err)
	}
	mnt, uid, gid := restoreFixture(t)
	snaps := []snapfiles.Snapshot{{Name: "s1"}}
	ctx := t.Context()
	local, err1 := snapfiles.Tree{Mountpoint: mnt, Snapshots: snaps}.Read(ctx, "alice")
	remote, err2 := snapfiles.Tree{Mountpoint: mnt, Snapshots: snaps, FS: snapfiles.Remote{Run: rem}}.Read(ctx, "alice")
	if err := errors.Join(err1, err2); err != nil || len(remote.Entries) != 1 || remote.Entries[0].State() != snapfiles.Deleted || len(local.Entries) != 1 {
		t.Fatalf("remote %+v, local %+v, %v", remote, local, err)
	}
	version, err := rem.Read(ctx, execute.Argv{Tool: execute.Cp, Options: []string{"--version"}})
	if ok, v := plan.CopyNoClobber(version.Stdout); err != nil || !ok {
		t.Skipf("cp %s, %v", v, err)
	}
	mode := new(execute.Switch)
	mode.Set(execute.Write)
	pl := &mutate.Pipeline{Mode: mode, Mutator: execute.NewRemoteMutator(rem, mode, discard{})}
	b := plan.Builder{
		R: zfs.NewReader(rem), Files: snapfiles.Remote{Run: rem},
		Passwd: func(context.Context) ([]byte, error) { return rem.ReadFile("/etc/passwd") },
	}
	pn, err := b.RestoreFile(ctx, plan.FileRestore{Mountpoint: mnt, Snapshot: "s1", Rel: "alice/report.txt"}, time.Now())
	if err != nil || len(pn.Blocked) > 0 || pn.Steps[0].As == nil || int(pn.Steps[0].As.UID) != uid || int(pn.Steps[0].As.GID) != gid {
		t.Fatalf("plan: %+v, %v", pn, err)
	}
	if _, err := pl.Run(ctx, pn); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(mnt, "alice/report.txt")
	fi, err := os.Lstat(f)
	if body, _ := os.ReadFile(f); err != nil || string(body) != "first" || int(fi.Sys().(*syscall.Stat_t).Uid) != uid { //nolint:forcetypeassert // Linux
		t.Errorf("restored %q, %v", body, err)
	}
}

// reachable lets other users through dirs (0751) for the test, so a
// copy run as nobody can reach its folder.
func reachable(t *testing.T, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if err := os.Chmod(d, 0o751); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(d, 0o750) })
	}
}

// writeOwned writes p, its folders made, owned by owner and gid.
func writeOwned(t *testing.T, p, body string, owner, gid int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(p, owner, gid); err != nil {
		t.Fatal(err)
	}
}

// discard is an audit log that keeps nothing.
type discard struct{}

func (discard) Record(execute.StepEvent) error { return nil }
