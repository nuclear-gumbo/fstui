// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_integration

package btrfs_test

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/testbtrfs"
)

// forged is a subvolume name that makes a false row in the text of
// btrfs subvolume list: the kernel's records keep it one
// subvolume with that exact name.
const forged = "evil\n999\t1\t1\t5\t5\t-\t-\t11111111-2222-3333-4444-555555555555\tforged"

func subvolumeTree(t *testing.T) *testbtrfs.FS {
	t.Helper()
	fs := testbtrfs.New(t, "single", 1)
	fs.Subvolume("home")
	fs.Subvolume("home/user")
	if err := os.Mkdir(fs.Path("srv"), 0o755); err != nil {
		t.Fatal(err)
	}
	fs.Subvolume("srv/data")
	fs.Subvolume("srv/" + forged)
	fs.Write("home/user/f", 1<<20)
	fs.Snapshot("home", "home-snap", true)
	return fs
}

func byPath(subs []btrfs.Subvolume) map[string]btrfs.Subvolume {
	m := map[string]btrfs.Subvolume{}
	for _, s := range subs {
		m[s.Path.Raw()] = s
	}
	return m
}

// As root: every subvolume from the tree of tree roots, with its parent,
// flags and snapshot origin; the forged name is one subvolume.
func TestIntegrationSubvolumesAsRoot(t *testing.T) {
	fs := subvolumeTree(t)
	subs, err := btrfs.ListSubvolumes(fs.UUID(), fs.Mount, "/")
	if err != nil {
		t.Fatal(err)
	}
	m := byPath(subs)
	want := []string{"home", "home/user", "home-snap", "srv/data", "srv/" + forged}
	if len(subs) != len(want) {
		t.Fatalf("%d subvolumes: %v", len(subs), subs)
	}
	for _, p := range want {
		if _, ok := m[p]; !ok {
			t.Errorf("%q missing", p)
		}
	}
	home, user, snap := m["home"], m["home/user"], m["home-snap"]
	if user.UUID == "" || user.Snapshot() || !snap.ReadOnly || home.ReadOnly ||
		!snap.Snapshot() || snap.ParentUUID != home.UUID || home.UUID == "" || snap.Created.IsZero() {
		t.Errorf("home %+v, user %+v, snap %+v", home, user, snap)
	}
}

// As another user: the same subvolumes, reached from the mount through
// directories every user may open.
func TestIntegrationSubvolumesAsUser(t *testing.T) {
	fs := subvolumeTree(t)
	open := fs.OpenToAll()
	out, err := testbtrfs.AsNobody(t, "^TestHelperListAsUser$", "FSTUI_LIST_MOUNT="+open, "FSTUI_LIST_UUID="+fs.UUID())
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var rows []userRow
	if err := json.Unmarshal(jsonLine(out), &rows); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	subs := make([]btrfs.Subvolume, len(rows))
	for i, r := range rows {
		subs[i] = r.Sub
		subs[i].Path = termtext.New(r.Path)
	}
	root, err := btrfs.ListSubvolumes(fs.UUID(), fs.Mount, "/")
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != len(root) {
		t.Fatalf("as a user %d, as root %d: %+v", len(subs), len(root), subs)
	}
	want := byPath(root)
	for _, s := range subs {
		r := want[s.Path.Raw()]
		if r.ID != s.ID || r.UUID != s.UUID || r.ReadOnly != s.ReadOnly || r.ParentUUID != s.ParentUUID {
			t.Errorf("%q: as a user %+v, as root %+v", s.Path.Raw(), s, r)
		}
	}
}

// TestHelperListAsUser runs only in the child TestIntegrationSubvolumesAsUser
// starts as nobody, and prints what it lists.
func TestHelperListAsUser(t *testing.T) {
	mount := os.Getenv("FSTUI_LIST_MOUNT")
	if mount == "" {
		t.Skip("a helper")
	}
	subs, err := btrfs.ListSubvolumes(os.Getenv("FSTUI_LIST_UUID"), mount, cmp.Or(os.Getenv("FSTUI_LIST_SUBVOL"), "/"))
	if err != nil && !errors.Is(err, btrfs.ErrPartial) {
		t.Fatal(err)
	}
	rows := make([]userRow, len(subs))
	for i, s := range subs {
		rows[i] = userRow{Sub: s, Path: s.Path.Raw()}
	}
	b, _ := json.Marshal(rows)
	_, _ = os.Stdout.Write(append([]byte("\n"), append(b, '\n')...))
}

// userRow carries a subvolume from the child: termtext.Text keeps its
// text unexported, so the path travels as a string.
type userRow struct {
	Sub  btrfs.Subvolume
	Path string
}

// jsonLine is the child's JSON line: the test framework prints its own
// lines around it.
func jsonLine(b []byte) []byte {
	for _, l := range bytes.Split(b, []byte("\n")) {
		if bytes.HasPrefix(l, []byte("[")) || bytes.HasPrefix(l, []byte("{")) || bytes.Equal(l, []byte("null")) {
			return l
		}
	}
	return nil
}

// As another user, through a mount of a subvolume below the top level:
// that subvolume, and those in it, with paths from the top level.
func TestIntegrationSubvolumesAsUserBelowTop(t *testing.T) {
	fs := subvolumeTree(t)
	sub := fs.MountSubvolume("home")
	out, err := testbtrfs.AsNobody(t, "^TestHelperListAsUser$", "FSTUI_LIST_MOUNT="+sub, "FSTUI_LIST_UUID="+fs.UUID(), "FSTUI_LIST_SUBVOL=/home")
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var rows []userRow
	if err := json.Unmarshal(jsonLine(out), &rows); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var paths []string
	for _, r := range rows {
		paths = append(paths, r.Path)
	}
	if strings.Join(paths, ",") != "home,home/user" {
		t.Errorf("%q", paths)
	}
}
