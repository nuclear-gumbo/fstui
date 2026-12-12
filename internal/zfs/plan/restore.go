// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package plan

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/zfs/snapfiles"
)

// FileRestore is a file or directory to restore from a snapshot of a
// mounted filesystem.
type FileRestore struct {
	Mountpoint string
	Snapshot   string // the short name, after @
	Rel        string // below the mountpoint
	// Replace moves what is at Rel now aside, in the same directory,
	// and restores in its place; without it, a restore never touches
	// what is there.
	Replace bool
}

// restoreCopy are cp's options for a restore: owners, modes, times,
// links and ACLs kept, DEST taken as the name to create, and a failure
// rather than replacing anything there (coreutils 9.5).
var restoreCopy = []string{"--archive", "--no-target-directory", "--update=none-fail"}

// MinCopyVersion is the first GNU cp with --update=none-fail.
const MinCopyVersion = "9.5"

// cpVersion matches GNU cp's --version line.
var cpVersion = regexp.MustCompile(`^cp \(GNU coreutils\) (\d+)\.(\d+)`)

// CopyNoClobber reports whether cp, from its --version output, fails
// rather than replace a file (GNU coreutils 9.5 or later), and the
// version found, or what it is.
func CopyNoClobber(version []byte) (bool, string) {
	line, _, _ := strings.Cut(string(version), "\n")
	m := cpVersion.FindStringSubmatch(line)
	if m == nil {
		return false, "not GNU cp"
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	return major > 9 || major == 9 && minor >= 5, m[1] + "." + m[2]
}

// RestoreFile plans copying r.Rel out of snapshot r.Snapshot: to its
// own path when nothing is there, else beside it as
// NAME.restored-SNAPSHOT, or, with r.Replace, in its place once what is
// there is moved aside as NAME.before-restore-TIME.
func (b Builder) RestoreFile(ctx context.Context, r FileRestore, now time.Time) (*mutate.Plan, error) {
	rel, err := snapfiles.Clean(r.Rel)
	if err != nil || rel == "" {
		return nil, fmt.Errorf("%s: %w", termtext.New(r.Rel).Display(), snapfiles.ErrBadPath)
	}
	// Files are looked at under fsMnt; the commands name r.Mountpoint.
	fsMnt := filepath.Join(cmp.Or(b.FileRoot, "/"), r.Mountpoint)
	tree := snapfiles.Tree{Mountpoint: r.Mountpoint}
	src := filepath.Join(tree.SnapshotRoot(r.Snapshot), rel)
	srcInfo, err := lstatIn(snapfiles.Tree{Mountpoint: fsMnt}.SnapshotRoot(r.Snapshot), rel)
	if err != nil {
		return nil, fmt.Errorf("%s is not in @%s: %w", termtext.New(rel).Display(), termtext.New(r.Snapshot).Display(), err)
	}
	dir, base := path.Split(rel)
	dir = strings.TrimSuffix(dir, "/")
	there, _ := lstatIn(fsMnt, rel)
	dest, aside := rel, ""
	switch {
	case there != nil && r.Replace:
		aside = path.Join(dir, base+".before-restore-"+now.Format("20060102-150405"))
	case there != nil:
		dest = path.Join(dir, base+".restored-"+r.Snapshot)
	case r.Replace:
		return nil, errors.New("there is nothing to replace: restore it to its place")
	}
	abs := func(p string) string { return filepath.Join(r.Mountpoint, p) }
	p := &mutate.Plan{
		ID: mutate.NewID(), Op: mutate.FileRestore, Targets: []string{abs(dest)},
		Summary: "Restore " + abs(rel) + " from @" + r.Snapshot,
		Steps:   []execute.Argv{{Tool: execute.Cp, Options: restoreCopy, Operands: []string{src, abs(dest)}}},
	}
	if aside != "" {
		p.Op = mutate.FileRestoreReplace
		p.Steps = append([]execute.Argv{{Tool: execute.Mv, Options: []string{"--no-target-directory", "--update=none-fail"}, Operands: []string{abs(rel), abs(aside)}}}, p.Steps...)
		p.Preview.Affects = append(p.Preview.Affects, termtext.New("moves what is there now to "+abs(aside)))
	}
	p.Preview.Affects = append(p.Preview.Affects, termtext.New("creates "+abs(dest)))
	b.restoreBlocks(ctx, p, fsMnt, dir)
	id := b.restoreAs(p, fsMnt, dir)
	if id != nil {
		for i := range p.Steps {
			p.Steps[i].As = id
		}
		if owner(srcInfo) != id.UID {
			p.Preview.Affects = append(p.Preview.Affects, termtext.New("the copy belongs to "+userName(id.UID)+", who owns the folder, not to "+userName(owner(srcInfo))))
		}
	}
	// The names the restore creates must not be there; with Replace,
	// that is the aside name, the current one being moved first.
	names := []string{dest}
	if aside != "" {
		names = []string{aside}
	}
	p.Recheck = func(context.Context) (mutate.Fingerprint, error) {
		return restoreFingerprint(fsMnt, dir, rel, names), nil
	}
	p.Baseline = restoreFingerprint(fsMnt, dir, rel, names)
	for _, n := range names {
		if p.Baseline["name "+n] != "absent" {
			p.Blocked = append(p.Blocked, termtext.New(abs(n)).Display()+" already exists")
		}
	}
	return p, nil
}

// restoreBlocks blocks p when cp cannot refuse to replace a file, or
// the directory to restore into is not there now.
func (b Builder) restoreBlocks(ctx context.Context, p *mutate.Plan, mountpoint, dir string) {
	if b.CopyVersion != nil {
		ok, v := b.CopyVersion(ctx)
		if !ok {
			p.Blocked = append(p.Blocked, "restoring needs cp from GNU coreutils "+MinCopyVersion+" or later; this system has "+v)
		}
	}
	if fi, err := lstatIn(mountpoint, dir); err != nil || !fi.IsDir() {
		p.Blocked = append(p.Blocked, "the folder "+termtext.New(filepath.Join(mountpoint, dir)).Display()+" is not here now; restore it first")
	}
}

// restoreAs is who copies: the owner of the directory restored into,
// unless fstui runs unprivileged (then the user) or root owns it. As
// root, every directory from / down must then be root's and writable by
// no one else, or p is blocked: cp opens the path by name, and a
// directory someone else can change could lead it elsewhere.
func (b Builder) restoreAs(p *mutate.Plan, mountpoint, dir string) *execute.Identity {
	if b.Unprivileged {
		return nil
	}
	target := filepath.Join(mountpoint, dir)
	fi, err := os.Lstat(target)
	if err != nil {
		return nil // blocked already
	}
	if uid := owner(fi); uid != 0 {
		u, err := user.LookupId(strconv.FormatUint(uint64(uid), 10))
		if err != nil {
			p.Blocked = append(p.Blocked, termtext.New(target).Display()+" belongs to user "+strconv.FormatUint(uint64(uid), 10)+", who has no account here to copy as")
			return nil
		}
		gid, _ := strconv.ParseUint(u.Gid, 10, 32)
		return &execute.Identity{UID: uid, GID: uint32(gid)}
	}
	for d := target; ; d = filepath.Dir(d) {
		fi, err := os.Lstat(d)
		switch {
		case err != nil:
			p.Blocked = append(p.Blocked, termtext.New(d).Display()+": "+err.Error())
		case fi.Mode()&fs.ModeSymlink != 0:
			p.Blocked = append(p.Blocked, termtext.New(d).Display()+" is a symbolic link")
		case owner(fi) != 0 || fi.Mode().Perm()&0o022 != 0:
			p.Blocked = append(p.Blocked, termtext.New(d).Display()+" can be changed by users other than root, so root does not restore through it")
		}
		if d == "/" || d == "." {
			return nil
		}
	}
}

// restoreFingerprint is what a restore depends on: every directory from
// / to the one restored into, by owner, mode and inode, and whether the
// names it creates or moves are there.
func restoreFingerprint(mountpoint, dir, rel string, names []string) mutate.Fingerprint {
	f := mutate.Fingerprint{}
	for d := filepath.Join(mountpoint, dir); ; d = filepath.Dir(d) {
		f["dir "+d] = statKey(os.Lstat(d))
		if d == "/" || d == "." {
			break
		}
	}
	f["name "+rel] = presence(lstatIn(mountpoint, rel))
	for _, n := range names {
		f["name "+n] = presence(lstatIn(mountpoint, n))
	}
	return f
}

func statKey(fi fs.FileInfo, err error) string {
	if err != nil {
		return "absent"
	}
	st, _ := fi.Sys().(*syscall.Stat_t)
	if st == nil {
		return fi.Mode().String()
	}
	return fmt.Sprintf("%s uid %d gid %d ino %d", fi.Mode(), st.Uid, st.Gid, st.Ino)
}

func presence(_ fs.FileInfo, err error) string {
	if errors.Is(err, fs.ErrNotExist) {
		return "absent"
	}
	if err != nil {
		return "unknown: " + err.Error()
	}
	return "present"
}

// lstatIn describes rel below root without following a symlink out of
// it; "" is root itself.
func lstatIn(root, rel string) (fs.FileInfo, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", root, err)
	}
	defer func() { _ = r.Close() }() // read only
	if rel == "" {
		rel = "."
	}
	fi, err := r.Lstat(rel)
	if err != nil {
		return nil, fmt.Errorf("%s in %s: %w", rel, root, err)
	}
	return fi, nil
}

// owner is the user owning what fi describes; 0 when unknown.
func owner(fi fs.FileInfo) uint32 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Uid
	}
	return 0
}

// userName is the login name of uid, or the number.
func userName(uid uint32) string {
	id := strconv.FormatUint(uint64(uid), 10)
	if u, err := user.LookupId(id); err == nil {
		return u.Username
	}
	return "user " + id
}
