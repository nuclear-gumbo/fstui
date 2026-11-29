// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_integration && !fstui_nowrite

package zfs_test

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/audit"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/statedir"
	"github.com/nuclear-gumbo/fstui/internal/testpool"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/actions"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/plan"
)

// remoteSession is write mode on FSTUI_TEST_SSH_HOST (this machine over
// ssh), with its lock at lock and its audit log in a temporary
// directory, kept out of this machine's syslog so that the host's copy
// is the only one there.
func remoteSession(t *testing.T, lock string) (*actions.Session, *execute.Remote, string) {
	t.Helper()
	rem := remoteTo(t, "FSTUI_TEST_SSH_HOST")
	if _, err := rem.Probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s := actions.NewSession(actions.Config{
		Paths: actions.Paths{AuditDir: filepath.Join(dir, "audit"), Plans: filepath.Join(dir, "plans"), NoSyslog: true},
		Host:  "lo via ssh", Version: "test", Now: time.Now, Remote: rem, RemoteLock: lock,
	})
	t.Cleanup(s.Close)
	return s, rem, filepath.Join(dir, "audit", audit.DefaultFile)
}

// A change on a host over ssh: write mode holds the host's lock against
// a local fstui and another remote one, the step runs there, the record
// names the host in the local audit log and reaches the host's journal.
func TestIntegrationRemoteWrite(t *testing.T) {
	p := testpool.New(t, "", 1)
	fs := p.CreateFilesystem("a")
	lock := filepath.Join(t.TempDir(), "fstui.lock") // this machine is the host
	s, rem, auditFile := remoteSession(t, lock)
	start := time.Now()
	if err := s.EnableWrite(); err != nil {
		t.Fatal(err)
	}
	if _, err := statedir.TakeLock(lock); !errors.Is(err, statedir.ErrLocked) {
		t.Fatalf("a local fstui took the host's lock: %v", err)
	}
	other, _, _ := remoteSession(t, lock)
	if err := other.EnableWrite(); !errors.Is(err, execute.ErrRemoteLockHeld) {
		t.Fatalf("a second remote fstui: %v", err)
	}

	r := zfs.NewReader(rem)
	pn, err := plan.Builder{R: r}.SnapshotCreate(t.Context(), []string{fs}, "remote", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pipeline().Run(t.Context(), pn); err != nil {
		t.Fatal(err)
	}
	if ids, err := r.Identify(t.Context(), []string{fs + "@remote"}); err != nil || len(ids) != 1 {
		t.Fatalf("the snapshot: %v, %v", ids, err)
	}
	recs := auditRecords(t, auditFile)
	if len(recs) != 2 || recs[0].Host != rem.Destination() || recs[1].Host != rem.Destination() {
		t.Fatalf("audit records %+v", recs)
	}
	testpool.WaitJournal(t, start, `"plan_id":"`+strconv.FormatUint(pn.ID, 16)+`"`, 2)

	s.DisableWrite() // the host lets go once the session's cat sees its input close
	waitLockFree(t, lock)
}

// The ssh session holding the lock ends: fstui leaves write mode, says
// so, and the lock is free on the host.
func TestIntegrationRemoteLockLost(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "fstui.lock")
	s, _, _ := remoteSession(t, lock)
	if err := s.EnableWrite(); err != nil {
		t.Fatal(err)
	}
	killLockSession(t, lock)
	got := make(chan any, 1)
	go func() { got <- s.Watch()() }()
	select {
	case msg := <-got:
		if _, ok := msg.(ui.WatchMsg); !ok || s.ModeWord() != "READ-ONLY" {
			t.Fatalf("after the session ended: %T, mode %s", msg, s.ModeWord())
		}
	case <-time.After(20 * time.Second):
		t.Fatal("write mode did not end with the session")
	}
	waitLockFree(t, lock)
}

// waitLockFree waits for the host to let go of the lock at path, as a
// local fstui would find it.
func waitLockFree(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		l, err := statedir.TakeLock(path)
		if err == nil {
			l.Release()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the host's lock is still held: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// killLockSession kills this process's ssh holding the lock at path, as
// a dropped connection would end it.
func killLockSession(t *testing.T, path string) {
	t.Helper()
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, d := range dirs {
		cmd, err := os.ReadFile(filepath.Join(d, "cmdline"))
		if err != nil || !strings.Contains(string(cmd), path) || !strings.HasSuffix(strings.SplitN(string(cmd), "\x00", 2)[0], "/ssh") {
			continue
		}
		stat, err := os.ReadFile(filepath.Join(d, "stat"))
		if f := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:])); err != nil || len(f) < 2 || f[1] != strconv.Itoa(os.Getpid()) {
			continue
		}
		pid, _ := strconv.Atoi(filepath.Base(d))
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatal("no ssh session holds the lock")
}

func auditRecords(t *testing.T, path string) []audit.Record {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var out []audit.Record
	for sc := bufio.NewScanner(f); sc.Scan(); {
		var r audit.Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}
