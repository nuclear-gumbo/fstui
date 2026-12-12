// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package plan

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/user"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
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
	rel, err := r.check()
	if err != nil {
		return nil, err
	}
	// Files are looked at under fsMnt; the commands name r.Mountpoint.
	fsMnt := filepath.Join(cmp.Or(b.FileRoot, "/"), r.Mountpoint)
	tree := snapfiles.Tree{Mountpoint: r.Mountpoint}
	src := filepath.Join(tree.SnapshotRoot(r.Snapshot), rel)
	files := b.files()
	srcInfo, err := files.Stat(ctx, path.Join(snapfiles.Tree{Mountpoint: fsMnt}.SnapshotRoot(r.Snapshot), rel))
	if err != nil {
		return nil, fmt.Errorf("%s is not in @%s: %w", termtext.New(rel).Display(), termtext.New(r.Snapshot).Display(), err)
	}
	dir, base := path.Split(rel)
	dir = strings.TrimSuffix(dir, "/")
	_, err = files.Stat(ctx, path.Join(fsMnt, rel))
	there := err == nil
	dest, aside := rel, ""
	switch {
	case there && r.Replace:
		aside = path.Join(dir, base+".before-restore-"+now.Format("20060102-150405"))
	case there:
		dest = path.Join(dir, base+".restored-"+r.Snapshot)
	case r.Replace:
		return nil, errors.New("nothing to replace")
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
	top := cmp.Or(b.FileRoot, "/") // the demo's folder stands for /
	id := b.restoreAs(ctx, p, top, fsMnt, dir)
	if id != nil {
		for i := range p.Steps {
			p.Steps[i].As = id
		}
		if srcInfo.UID != id.UID {
			p.Preview.Affects = append(p.Preview.Affects, termtext.New("the copy belongs to "+b.userName(id.UID)+", who owns the folder, not to "+b.userName(srcInfo.UID)))
		}
	}
	// The names the restore creates must not be there; with Replace,
	// that is the aside name, the current one being moved first.
	created := dest
	if aside != "" {
		created = aside
	}
	restoreRecheck(ctx, p, files, top, fsMnt, dir, rel, created)
	switch v := p.Baseline["name "+created]; {
	case strings.HasPrefix(v, "unknown: "):
		p.Blocked = append(p.Blocked, "cannot tell whether "+termtext.New(abs(created)).Display()+" exists: "+strings.TrimPrefix(v, "unknown: "))
	case v != "absent":
		p.Blocked = append(p.Blocked, termtext.New(abs(created)).Display()+" already exists")
	}
	return p, nil
}

// check returns r's path cleaned, or why no path may be made of r: the
// mountpoint is not absolute, the path leaves it, or the snapshot is
// not one name.
func (r FileRestore) check() (string, error) {
	rel, err := snapfiles.Clean(r.Rel)
	if err != nil || rel == "" || !path.IsAbs(r.Mountpoint) {
		return "", fmt.Errorf("%s: %w", termtext.New(r.Rel).Display(), snapfiles.ErrBadPath)
	}
	if r.Snapshot == "" || r.Snapshot == "." || r.Snapshot == ".." || strings.ContainsAny(r.Snapshot, "/\x00") {
		return "", fmt.Errorf("snapshot %s: %w", termtext.New(r.Snapshot).Display(), snapfiles.ErrBadPath)
	}
	return rel, nil
}

// restoreRecheck sets what p depends on, and how to read it again.
func restoreRecheck(ctx context.Context, p *mutate.Plan, files snapfiles.FS, top, mountpoint, dir, rel, created string) {
	p.Recheck = func(ctx context.Context) (mutate.Fingerprint, error) {
		return restoreFingerprint(ctx, files, top, mountpoint, dir, rel, []string{created}), nil
	}
	p.Baseline = restoreFingerprint(ctx, files, top, mountpoint, dir, rel, []string{created})
}

// Present reports whether rel is there now below mountpoint, where the
// filesystem's files are: on its host, or in the demo's folder.
func (b Builder) Present(ctx context.Context, mountpoint, rel string) bool {
	_, err := b.files().Stat(ctx, path.Join(cmp.Or(b.FileRoot, "/"), mountpoint, rel))
	return err == nil
}

// files is what restores read files with: b.Files, or this machine's.
func (b Builder) files() snapfiles.FS {
	if b.Files == nil {
		return snapfiles.Local{}
	}
	return b.Files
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
	if st, err := b.files().Stat(ctx, path.Join(mountpoint, dir)); err != nil || !st.Dir {
		p.Blocked = append(p.Blocked, "the folder "+termtext.New(path.Join(mountpoint, dir)).Display()+" is not here now; restore it first")
	}
}

// restoreAs is who copies: the owner of the directory restored into,
// with its group, unless fstui runs unprivileged (then the user) or root
// owns it. As root, every directory from / down must then be root's and
// writable by no one else, or p is blocked: cp opens the path by name,
// and a directory someone else can change could lead it elsewhere.
func (b Builder) restoreAs(ctx context.Context, p *mutate.Plan, top, mountpoint, dir string) *execute.Identity {
	if b.Unprivileged {
		return nil
	}
	files := b.files()
	target := path.Join(mountpoint, dir)
	st, err := files.Stat(ctx, target)
	if err != nil {
		return nil // blocked already
	}
	if st.UID != 0 {
		// The owner's own primary group, not the folder's: they may not
		// be in that one.
		gid, ok := b.primaryGroup(ctx, st.UID)
		if !ok {
			p.Blocked = append(p.Blocked, termtext.New(target).Display()+" belongs to user "+strconv.FormatUint(uint64(st.UID), 10)+", who has no account here")
			return nil
		}
		return &execute.Identity{UID: st.UID, GID: gid}
	}
	for d := target; ; d = path.Dir(d) {
		st, err := files.Stat(ctx, d)
		switch {
		case err != nil:
			p.Blocked = append(p.Blocked, termtext.New(d).Display()+": "+err.Error())
		case st.Mode&fs.ModeSymlink != 0:
			p.Blocked = append(p.Blocked, termtext.New(d).Display()+" is a symbolic link")
		case st.UID != 0 || st.Mode.Perm()&0o022 != 0:
			p.Blocked = append(p.Blocked, termtext.New(d).Display()+" is writable by users other than root; restore refused")
		}
		if d == top || d == "/" || d == "." {
			return nil
		}
	}
}

// primaryGroup is uid's primary group: from the host's /etc/passwd
// (b.Passwd), or as this machine knows the user.
func (b Builder) primaryGroup(ctx context.Context, uid uint32) (uint32, bool) {
	id := strconv.FormatUint(uint64(uid), 10)
	if b.Passwd == nil {
		u, err := user.LookupId(id)
		if err != nil {
			return 0, false
		}
		gid, err := strconv.ParseUint(u.Gid, 10, 32)
		return uint32(gid), err == nil
	}
	data, err := b.Passwd(ctx)
	if err != nil {
		return 0, false
	}
	return PasswdGroup(data, uid)
}

// PasswdGroup finds uid in passwd(5) text and returns its group ID.
func PasswdGroup(passwd []byte, uid uint32) (uint32, bool) {
	want := strconv.FormatUint(uint64(uid), 10)
	for line := range strings.Lines(string(passwd)) {
		f := strings.Split(strings.TrimRight(line, "\n"), ":")
		if len(f) < 4 || f[2] != want {
			continue
		}
		gid, err := strconv.ParseUint(f[3], 10, 32)
		return uint32(gid), err == nil
	}
	return 0, false
}

// restoreFingerprint is what a restore depends on: every directory from
// / to the one restored into, by owner, mode and inode, and whether the
// names it creates or moves are there.
func restoreFingerprint(ctx context.Context, files snapfiles.FS, top, mountpoint, dir, rel string, names []string) mutate.Fingerprint {
	f := mutate.Fingerprint{}
	for d := path.Join(mountpoint, dir); ; d = path.Dir(d) {
		st, err := files.Stat(ctx, d)
		f["dir "+d] = "absent"
		if err == nil {
			f["dir "+d] = fmt.Sprintf("%s uid %d gid %d ino %d", st.Mode, st.UID, st.GID, st.Ino)
		}
		if d == top || d == "/" || d == "." {
			break
		}
	}
	for _, n := range append([]string{rel}, names...) {
		_, err := files.Stat(ctx, path.Join(mountpoint, n))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			f["name "+n] = "absent"
		case err != nil:
			f["name "+n] = "unknown: " + err.Error()
		default:
			f["name "+n] = "present"
		}
	}
	return f
}

// userName is the login name of uid here, or the number; on another
// host always the number.
func (b Builder) userName(uid uint32) string {
	id := strconv.FormatUint(uint64(uid), 10)
	if _, remote := b.files().(snapfiles.Remote); !remote {
		if u, err := user.LookupId(id); err == nil {
			return u.Username
		}
	}
	return "user " + id
}
