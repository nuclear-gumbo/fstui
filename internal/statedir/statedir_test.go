// SPDX-License-Identifier: GPL-3.0-or-later

package statedir

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"testing"
)

func TestRuntimeDir(t *testing.T) {
	if os.Geteuid() == 0 {
		if d, err := RuntimeDir(); err != nil || d != rootRuntime {
			t.Errorf("root: %q %v", d, err)
		}
		return
	}
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	if d, err := RuntimeDir(); err != nil || d != "/run/user/1000/fstui" {
		t.Errorf("%q %v", d, err)
	}
	for _, v := range []string{"", "run/user/1000"} {
		t.Setenv("XDG_RUNTIME_DIR", v)
		if _, err := RuntimeDir(); !errors.Is(err, ErrNoRuntimeDir) {
			t.Errorf("XDG_RUNTIME_DIR=%q: %v", v, err)
		}
	}
}

// A directory someone else could open is refused, not used.
func TestPrivate(t *testing.T) {
	d := t.TempDir() + "/fstui"
	if err := Private(d); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Private(d); err == nil {
		t.Error("a directory others can open was accepted")
	}
}

// A private directory under one others can write (not sticky) is
// refused: they could move it away and put theirs in its place.
func TestPrivateUnderAnOpenParent(t *testing.T) {
	open := filepath.Join(t.TempDir(), "open")
	if err := os.Mkdir(open, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := Private(filepath.Join(open, "state")); err == nil {
		t.Error("accepted under a directory anyone can write")
	}
	if err := os.Chmod(open, 0o777|os.ModeSticky); err != nil { // as /tmp
		t.Fatal(err)
	}
	if err := Private(filepath.Join(open, "state2")); err != nil {
		t.Errorf("under a sticky directory: %v", err)
	}
}

// A parent writable by the user's own private group (umask 002 on Debian
// and Ubuntu) is accepted; one writable by a group others share is not.
func TestPrivateUnderAGroupWritableParent(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "home")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, 0o775); err != nil {
		t.Fatal(err)
	}
	if !privateGroup(uint32(os.Getegid())) {
		t.Skip("the user's primary group is not a private group here")
	}
	if err := Private(filepath.Join(parent, "state")); err != nil {
		t.Errorf("under the user's private group: %v", err)
	}
	shared, err := user.LookupGroup("users")
	if err != nil {
		t.Skip("no users group")
	}
	gid, _ := strconv.Atoi(shared.Gid)
	if err := os.Chown(parent, -1, gid); err != nil {
		t.Skipf("cannot give the directory to group users: %v", err)
	}
	if err := Private(filepath.Join(parent, "state2")); err == nil {
		t.Error("accepted under a directory a shared group can write")
	}
}
