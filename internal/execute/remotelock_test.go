// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package execute

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// lockRemote is fakeRemote with flock and cat checked, as a probe of a
// Linux host finds them.
func lockRemote(t *testing.T) *Remote { return lockRemoteTo(t, "pve1") }

func lockRemoteTo(t *testing.T, dest string) *Remote {
	t.Helper()
	r := fakeRemote(t, dest)
	for tool, p := range map[Tool]string{Flock: "/usr/bin/flock", Cat: "/usr/bin/cat", Logger: "/usr/bin/logger", Ls: "/usr/bin/ls"} {
		if _, err := os.Stat(p); err != nil {
			t.Skipf("needs %s", p)
		}
		r.host.Paths[tool] = p
	}
	return r
}

// The host's lock is held while the session lasts, refused to a second
// fstui, conflicts with a local fstui's flock(2) on the same file, and
// is free again once released.
func TestRemoteLock(t *testing.T) {
	r := lockRemote(t)
	path := filepath.Join(t.TempDir(), "fstui.lock")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	l, err := r.Lock(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Lock(ctx, path); !errors.Is(err, ErrRemoteLockHeld) {
		t.Errorf("second lock: %v", err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }() // read-only in the test; nothing to lose
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Errorf("a local flock got the lock: %v", err)
	}
	l.Release()
	select {
	case <-l.Lost():
	case <-time.After(5 * time.Second):
		t.Fatal("the session did not end after Release")
	}
	again, err := r.Lock(ctx, path)
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	again.Release()
}

// A local fstui holding the file keeps the remote one out.
func TestRemoteLockAgainstLocal(t *testing.T) {
	r := lockRemote(t)
	path := filepath.Join(t.TempDir(), "fstui.lock")
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) // as a local fstui makes it
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }() // read-only in the test; nothing to lose
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := r.Lock(ctx, path); !errors.Is(err, ErrRemoteLockHeld) {
		t.Errorf("lock against a local fstui: %v", err)
	}
}

// Output of the login's start files before cat's echo is skipped.
func TestRemoteLockNoisyLogin(t *testing.T) {
	r := lockRemoteTo(t, "noisy")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	l, err := r.Lock(ctx, filepath.Join(t.TempDir(), "fstui.lock"))
	if err != nil {
		t.Fatal(err)
	}
	l.Release()
}

// The lock file is created private on the host, and one others can open
// is refused before flock takes it.
func TestRemoteLockFilePrivate(t *testing.T) {
	r := lockRemote(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "fstui.lock")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	l, err := r.Lock(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	l.Release()
	<-l.Lost()
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("created %v, %v", fi.Mode(), err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Lock(ctx, path); !errors.Is(err, ErrLockOpenToOthers) {
		t.Fatalf("a lock file others can open: %v", err)
	}
}

// A host that never echoes and never ends the session does not hold
// fstui past the context.
func TestRemoteLockSilentHost(t *testing.T) {
	r := lockRemote(t)
	r.host.Destination = "silent" // probed as pve1; now answers nothing
	r.run.ReadTimeout = time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	if _, err := r.Lock(ctx, filepath.Join(t.TempDir(), "fstui.lock")); err == nil {
		t.Fatal("locked on a host that said nothing")
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("took %v", d)
	}
}
