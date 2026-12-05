// SPDX-License-Identifier: GPL-3.0-or-later

package statedir

import (
	"errors"
	"os"
	"path/filepath"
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
