// SPDX-License-Identifier: GPL-3.0-or-later

// Package statedir is where fstui keeps what it must remember between
// runs (saved plans, what was notified): /var/lib/fstui for root,
// $XDG_STATE_HOME/fstui for others, in directories no one else can open.
package statedir

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/nuclear-gumbo/fstui/internal/userns"
)

// rootDir is root's state directory.
const rootDir = "/var/lib/fstui"

// Dir is the effective user's state directory; it is not created.
func Dir() (string, error) {
	if os.Geteuid() == 0 {
		return rootDir, nil
	}
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("no state directory: %w", err)
		}
		state = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(state, "fstui"), nil
}

// rootRuntime is root's runtime directory.
const rootRuntime = "/run/fstui"

// ErrNoRuntimeDir is returned by RuntimeDir for a user without
// XDG_RUNTIME_DIR, which systemd-logind and elogind set at login.
var ErrNoRuntimeDir = errors.New("XDG_RUNTIME_DIR is not set to an absolute path; log in through a session that sets it")

// RuntimeDir is where fstui keeps what lasts only while it runs, such as
// ssh's connection sockets: /run/fstui for root, $XDG_RUNTIME_DIR/fstui
// for others. It is not created.
func RuntimeDir() (string, error) {
	if os.Geteuid() == 0 {
		return rootRuntime, nil
	}
	run := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(run) {
		return "", ErrNoRuntimeDir
	}
	return filepath.Join(run, "fstui"), nil
}

// Private creates dir (mode 0700) if it is missing and refuses it unless
// it is a real directory owned by the effective user with no access for
// anyone else. A directory another user created first, for example under
// /tmp, is refused, not used.
func Private(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err //nolint:wrapcheck // callers say what the directory is for
	}
	return Check(dir)
}

// Check is Private without creating the directory.
func Check(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err //nolint:wrapcheck // as above
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || !ok || int(st.Uid) != os.Geteuid() || fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s must be a directory owned by uid %d with no access for others", dir, os.Geteuid())
	}
	for d := filepath.Dir(filepath.Clean(dir)); ; d = filepath.Dir(d) {
		if err := checkAbove(d); err != nil {
			return fmt.Errorf("%s: %w", dir, err)
		}
		if d == filepath.Dir(d) {
			return nil
		}
	}
}

// checkAbove checks one directory above a private one: it must belong
// to the user, root or no one in fstui's user namespace, and be writable
// by no one else, unless it is sticky (as /tmp), where others cannot
// move what is the user's. Otherwise another user could put a directory
// of theirs in its place.
func checkAbove(d string) error {
	fi, err := os.Stat(d)
	if err != nil {
		return err //nolint:wrapcheck // the caller names the directory
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	switch {
	case !ok:
		return fmt.Errorf("cannot read the owner of %s", d)
	case int(st.Uid) != os.Geteuid() && st.Uid != 0 && !userns.Unmapped(st.Uid):
		return fmt.Errorf("%s above it belongs to uid %d", d, st.Uid)
	case fi.Mode().Perm()&0o002 != 0 && fi.Mode()&fs.ModeSticky == 0:
		return fmt.Errorf("%s above it can be written by others (mode %v)", d, fi.Mode().Perm())
	case fi.Mode().Perm()&0o020 != 0 && fi.Mode()&fs.ModeSticky == 0 && !privateGroup(st.Gid):
		return fmt.Errorf("%s above it can be written by its group (mode %v)", d, fi.Mode().Perm())
	}
	return nil
}

// privateGroup reports whether gid is the user's own group: the primary
// group named after the user, as Debian and Ubuntu give each user (with
// umask 002, so the user's directories are group-writable). No one else
// is in it.
func privateGroup(gid uint32) bool {
	if int(gid) != os.Getegid() {
		return false
	}
	u, err := user.Current()
	if err != nil {
		return false
	}
	g, err := user.LookupGroupId(strconv.FormatUint(uint64(gid), 10))
	return err == nil && g.Name == u.Username && u.Uid != "0"
}

// WriteFile writes data to name in the private directory dir, atomically:
// a temporary file (mode 0600) renamed into place.
func WriteFile(dir, name string, data []byte) error {
	if err := Private(dir); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err //nolint:wrapcheck // callers say what the file is
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		_ = os.Remove(tmp.Name())
		return err //nolint:wrapcheck // as above
	}
	return nil
}
