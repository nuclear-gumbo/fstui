// SPDX-License-Identifier: GPL-3.0-or-later

// Package snapfiles reads a ZFS filesystem's files as they are now and
// as its snapshots hold them, one directory at a time, for recovering
// what was deleted or changed. It reads through the snapshot directory
// (MOUNTPOINT/.zfs/snapshot) with fstui's own credentials, so the kernel
// decides what a user may list and read; it never uses zfs diff, which
// names files whatever their permissions.
package snapfiles

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"
)

// SnapDir is where a mounted ZFS filesystem shows its snapshots.
const SnapDir = ".zfs/snapshot"

// Snapshot is one snapshot of the filesystem: its short name (after @)
// and when it was taken.
type Snapshot struct {
	Name    string
	Created time.Time
}

// Info is what a directory entry is: its type, size and modification
// time, by which versions are told apart, and its mode.
type Info struct {
	Dir     bool
	Mode    fs.FileMode
	Size    int64
	ModTime time.Time
}

// same reports whether two infos are the same version: size and
// modification time, as httm tells versions apart by default.
func (i Info) same(o Info) bool {
	return i.Dir == o.Dir && i.Mode.Type() == o.Mode.Type() && i.Size == o.Size && i.ModTime.Equal(o.ModTime)
}

// Version is one distinct version of an entry, in the newest snapshot
// that holds it.
type Version struct {
	Snapshot string
	Info
	// Held is how many of the snapshots read hold this version.
	Held int
}

// State is what became of an entry since the snapshots.
type State int

// States, as the recovery window marks them.
const (
	// Unchanged: here now, and every snapshot holding it holds this version.
	Unchanged State = iota
	// New: here now, in none of the snapshots read.
	New
	// Changed: here now, and a snapshot holds another version.
	Changed
	// Deleted: in a snapshot, not here now.
	Deleted
)

// Entry is one name in a directory, now or in a snapshot.
type Entry struct {
	Name string
	// Now is the entry as it is now; nil when it is not here.
	Now *Info
	// Versions are its distinct versions in the snapshots, other than
	// the one here now, newest snapshot first. A directory has at most
	// one: the newest snapshot holding it.
	Versions []Version
	// Hidden is set when the name matches a noise pattern.
	Hidden bool
	held   bool // some snapshot read holds it
}

// State is what became of the entry.
func (e Entry) State() State {
	switch {
	case e.Now == nil:
		return Deleted
	case len(e.Versions) > 0 && !e.Now.Dir:
		return Changed
	case len(e.Versions) > 0 || e.held:
		return Unchanged
	}
	return New
}

// Dir is one directory as now and as the snapshots hold it.
type Dir struct {
	// Rel is the directory's path below the mountpoint, "" for the top.
	Rel     string
	Entries []Entry
	// Hidden counts the entries matching a noise pattern.
	Hidden int
	// Read counts the snapshots read; Skipped those left out past the
	// limit, the oldest.
	Read, Skipped int
	// Unreadable counts the snapshots whose copy of this directory
	// fstui may not list.
	Unreadable int
	// Truncated is set when the directory had more names than the limit.
	Truncated bool
}

// Tree is a mounted ZFS filesystem and its snapshots.
type Tree struct {
	Mountpoint string
	// Snapshots, newest first.
	Snapshots []Snapshot
	// Limit bounds the snapshots read per directory: reading one mounts
	// it. 0 reads them all.
	Limit int
	// Hide are noise patterns (path.Match) for names.
	Hide []string
	// MaxEntries bounds the names kept per directory; 0 is DefaultMaxEntries.
	MaxEntries int
	// FS reads the files; nil reads this machine's.
	FS FS
}

// files is t's FS.
func (t Tree) files() FS {
	if t.FS == nil {
		return Local{}
	}
	return t.FS
}

// DefaultMaxEntries bounds the names kept for one directory.
const DefaultMaxEntries = 20000

// ErrBadPath is returned for a path that leaves the filesystem.
var ErrBadPath = errors.New("not a path inside the filesystem")

// Clean checks rel, a slash-separated path below the mountpoint, and
// returns it cleaned; "" is the top.
func Clean(rel string) (string, error) {
	c := path.Clean("/" + rel)[1:]
	if strings.Contains(rel, "\x00") || slices.Contains(strings.Split(rel, "/"), "..") {
		return "", ErrBadPath
	}
	return c, nil
}

// SnapshotRoot is the directory holding snapshot s of the filesystem.
func (t Tree) SnapshotRoot(s string) string {
	return path.Join(t.Mountpoint, SnapDir, s)
}

// Read reads directory rel now and in the snapshots.
func (t Tree) Read(ctx context.Context, rel string) (Dir, error) {
	rel, err := Clean(rel)
	if err != nil {
		return Dir{}, err
	}
	c := collector{d: Dir{Rel: rel}, byName: map[string]*Entry{}, limit: cmp.Or(t.MaxEntries, DefaultMaxEntries)}
	now, err := t.files().List(ctx, t.Mountpoint, rel, c.limit+1)
	if err != nil && !errors.Is(err, fs.ErrNotExist) { // not here: a deleted directory
		return Dir{}, err
	}
	for name, info := range now {
		if e := c.add(name); e != nil {
			e.Now = &info
		}
	}
	snaps := t.Snapshots
	if t.Limit > 0 && len(snaps) > t.Limit {
		c.d.Skipped = len(snaps) - t.Limit
		snaps = snaps[:t.Limit]
	}
	for _, s := range snaps {
		if err := ctx.Err(); err != nil {
			return Dir{}, fmt.Errorf("reading %s: %w", rel, err)
		}
		if err := c.snapshot(ctx, t.files(), t.SnapshotRoot(s.Name), s.Name, c.limit+1); err != nil {
			return Dir{}, err
		}
	}
	return c.done(t.Hide), nil
}

// collector gathers a directory's names from now and the snapshots.
type collector struct {
	d      Dir
	byName map[string]*Entry
	limit  int
}

// add is the entry for name, new if need be; nil past the limit.
func (c *collector) add(name string) *Entry {
	if e, ok := c.byName[name]; ok {
		return e
	}
	if len(c.byName) >= c.limit {
		c.d.Truncated = true
		return nil
	}
	e := &Entry{Name: name}
	c.byName[name] = e
	return e
}

// snapshot adds what snapshot snap, at root, holds of the directory.
func (c *collector) snapshot(ctx context.Context, files FS, root, snap string, limit int) error {
	held, err := files.List(ctx, root, c.d.Rel, limit)
	switch {
	case errors.Is(err, fs.ErrPermission):
		c.d.Unreadable++
		return nil
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	}
	c.d.Read++
	for name, info := range held {
		if e := c.add(name); e != nil {
			e.addVersion(snap, info)
		}
	}
	return nil
}

// done marks the noise and sorts the entries by name.
func (c *collector) done(hide []string) Dir {
	for _, e := range c.byName {
		e.Hidden = hidden(e.Name, hide)
		if e.Hidden {
			c.d.Hidden++
		}
		c.d.Entries = append(c.d.Entries, *e)
	}
	slices.SortFunc(c.d.Entries, func(a, b Entry) int { return strings.Compare(a.Name, b.Name) })
	return c.d
}

// addVersion records info from snapshot snap, read newest first.
func (e *Entry) addVersion(snap string, info Info) {
	e.held = true
	if e.Now != nil && e.Now.same(info) {
		return
	}
	if info.Dir {
		if len(e.Versions) == 0 && (e.Now == nil || !e.Now.Dir) {
			e.Versions = append(e.Versions, Version{Snapshot: snap, Info: info, Held: 1})
		} else if len(e.Versions) > 0 {
			e.Versions[0].Held++
		}
		return
	}
	for i := range e.Versions {
		if e.Versions[i].same(info) {
			e.Versions[i].Held++
			return
		}
	}
	e.Versions = append(e.Versions, Version{Snapshot: snap, Info: info, Held: 1})
}

// list reads directory rel below root, without following a symlink out
// of root: name to what it is, at most limit names. A path that is not
// a directory now is fs.ErrNotExist: not here as a directory.
func list(root, rel string, limit int) (map[string]Info, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", root, err)
	}
	defer func() { _ = r.Close() }() // read only
	dir := "."
	if rel != "" {
		dir = rel
	}
	// O_DIRECTORY and O_NONBLOCK: a FIFO put in its place would block.
	f, err := r.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, syscall.ENOTDIR) {
		err = fs.ErrNotExist
	}
	if err != nil {
		return nil, fmt.Errorf("opening %s in %s: %w", dir, root, err)
	}
	defer func() { _ = f.Close() }() // read only
	out, err := names(f, rel == "", limit)
	if err != nil {
		return nil, fmt.Errorf("listing %s in %s: %w", dir, root, err)
	}
	return out, nil
}

// names reads the open directory f in batches, so a directory of
// millions of names costs no more than limit of them.
func names(f *os.File, top bool, limit int) (map[string]Info, error) {
	out := map[string]Info{}
	for len(out) < limit {
		des, err := f.ReadDir(1024)
		if errors.Is(err, syscall.ENOTDIR) {
			return nil, fs.ErrNotExist
		}
		for _, de := range des {
			if top && de.Name() == ".zfs" {
				continue // the snapshot directory, listed with snapdir=visible
			}
			if fi, err := de.Info(); err == nil { // else gone since the listing
				out[de.Name()] = Info{Dir: fi.IsDir(), Mode: fi.Mode(), Size: fi.Size(), ModTime: fi.ModTime()}
			}
		}
		if errors.Is(err, io.EOF) || len(des) == 0 {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("reading the directory: %w", err)
		}
	}
	return out, nil
}

// hidden reports whether name matches a noise pattern.
func hidden(name string, patterns []string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool {
		ok, err := path.Match(p, name)
		return err == nil && ok
	})
}
