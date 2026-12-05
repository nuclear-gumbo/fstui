// SPDX-License-Identifier: GPL-3.0-or-later

package statedir

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"syscall"
)

// ErrLocked is returned by TakeLock when another process holds the lock.
var ErrLocked = errors.New("locked")

// ErrOpenToOthers is returned for a lock file that is not a regular file
// of the user's alone, while it is held: another user could be the one
// holding it, and would keep every fstui out until it let go.
var ErrOpenToOthers = errors.New("other users can open it, so any of them could hold it; remove it when no fstui is in write mode")

// Lock is a single-instance lock: flock(2) on a file holding the PID of
// the holder. The kernel releases it when the process exits, however it
// exits.
type Lock struct{ f *os.File }

// TakeLock takes the lock at path without waiting. If another process
// holds it, the error wraps ErrLocked and names that process's PID.
func TakeLock(path string) (*Lock, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600) //nolint:gosec // a fixed path chosen by fstui
	if err != nil {
		return nil, fmt.Errorf("instance lock: %w", err)
	}
	private, err := ownedPrivate(f)
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("instance lock %s: %w", path, err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		holder := make([]byte, 32)
		n, _ := f.ReadAt(holder, 0)
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			pid := string(bytes.TrimSpace(holder[:n]))
			if _, perr := strconv.Atoi(pid); perr != nil {
				pid = "unknown"
			}
			if !private {
				return nil, fmt.Errorf("%s: %w", path, ErrOpenToOthers)
			}
			return nil, fmt.Errorf("%s is held by PID %s: %w", path, pid, ErrLocked)
		}
		return nil, fmt.Errorf("instance lock %s: %w", path, err)
	}
	if !private {
		// No one holds it now, but someone may keep it open to take it
		// later: hold it while a private file takes its place, so that
		// descriptor points at a file no fstui uses again.
		fresh, err := replace(path)
		_ = f.Close()
		if err != nil {
			return nil, fmt.Errorf("instance lock %s: %w", path, err)
		}
		f = fresh
	}
	if err := f.Truncate(0); err == nil {
		_, _ = f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	}
	return &Lock{f: f}, nil
}

// Release gives the lock up.
func (l *Lock) Release() {
	if l == nil || l.f == nil {
		return
	}
	_ = l.f.Truncate(0)
	_ = l.f.Close() // closing releases the flock
	l.f = nil
}

// ownedPrivate reports whether f is a regular file of the effective user
// that no one else can open. Anything but a regular file is refused.
func ownedPrivate(f *os.File) (bool, error) {
	fi, err := f.Stat()
	if err != nil {
		return false, fmt.Errorf("checking it: %w", err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.Mode().IsRegular() || !ok {
		return false, errors.New("not a regular file")
	}
	return int(st.Uid) == os.Geteuid() && fi.Mode().Perm()&0o077 == 0, nil
}

// replace removes path and takes a lock on a new private file there.
// Creating it exclusively means a file someone else put there in
// between is refused, not used.
func replace(path string) (*os.File, error) {
	if err := os.Remove(path); err != nil {
		return nil, fmt.Errorf("replacing a file others could open: %w", err)
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600) //nolint:gosec // as in TakeLock
	if err != nil {
		return nil, fmt.Errorf("replacing a file others could open: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("locking its replacement: %w", err)
	}
	return f, nil
}
