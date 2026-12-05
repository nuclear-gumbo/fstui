// SPDX-License-Identifier: GPL-3.0-or-later

package statedir

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// A second taker is refused with the holder's PID until the first
// releases the lock.
func TestLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "watch.lock")
	l, err := TakeLock(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = TakeLock(path)
	if !errors.Is(err, ErrLocked) || !strings.Contains(err.Error(), strconv.Itoa(os.Getpid())) {
		t.Fatalf("second lock: %v", err)
	}
	l.Release()
	l2, err := TakeLock(path)
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	l2.Release()
	l2.Release() // twice is harmless
}

// A lock file others can open is replaced while no one holds it, so a
// descriptor kept open by someone else no longer counts; while someone
// holds it, fstui says so instead of naming a PID.
func TestLockOpenToOthers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fstui.lock")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	kept, err := os.Open(path) // another user's descriptor
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = kept.Close() }()
	l, err := TakeLock(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("after taking it: %v, %v", fi.Mode(), err)
	}
	if err := syscall.Flock(int(kept.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("the old file should be free (no longer the lock): %v", err)
	}
	if _, err := TakeLock(path); !errors.Is(err, ErrLocked) {
		t.Fatalf("second fstui: %v", err)
	}
	l.Release()

	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	held, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	if err := syscall.Flock(int(held.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if _, err := TakeLock(path); !errors.Is(err, ErrOpenToOthers) {
		t.Fatalf("held by someone who could be anyone: %v", err)
	}
}
