// SPDX-License-Identifier: GPL-3.0-or-later

package snapfiles

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/execute"
)

// FS reads folders and what files are: on this machine (Local), or on
// another host over SSH (Remote).
type FS interface {
	// List reads folder rel below root, without following a symlink out
	// of root where it can tell: name to what it is, at most limit names.
	// A path that is not a folder now is fs.ErrNotExist.
	List(ctx context.Context, root, rel string, limit int) (map[string]Info, error)
	// Stat describes p without following it, if it is a symlink.
	Stat(ctx context.Context, p string) (Stat, error)
}

// Stat is what restoring needs to know of a path: what it is, who owns
// it, and its inode, by which a path swapped for another is told apart.
type Stat struct {
	Info
	UID, GID uint32
	Ino      uint64
}

// Local reads this machine's files.
type Local struct{}

// List implements FS through os.Root, which no symlink leaves.
func (Local) List(_ context.Context, root, rel string, limit int) (map[string]Info, error) {
	return list(root, rel, limit)
}

// Stat implements FS.
func (Local) Stat(_ context.Context, p string) (Stat, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return Stat{}, fmt.Errorf("%s: %w", p, err)
	}
	st := Stat{Info: Info{Dir: fi.IsDir(), Mode: fi.Mode(), Size: fi.Size(), ModTime: fi.ModTime()}}
	if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
		st.UID, st.GID, st.Ino = sys.Uid, sys.Gid, sys.Ino
	}
	return st, nil
}

// Reader runs a command that reads; *execute.Remote is one.
type Reader interface {
	Read(ctx context.Context, a execute.Argv) (execute.Result, error)
}

// Remote reads another host's files with ls, run over SSH.
type Remote struct{ Run Reader }

// lsOptions list numerically, with C escapes for every character a
// name could hide behind, and times in seconds and nanoseconds.
var lsOptions = []string{"-lnb", "--time-style=+%s.%N"}

// List implements FS. A snapshot cannot change, but the live tree can:
// each folder on the way is checked to be a folder, not a symlink, which
// would lead ls elsewhere.
func (r Remote) List(ctx context.Context, root, rel string, limit int) (map[string]Info, error) {
	dir := path.Join(root, rel)
	if !isSnapshotRoot(root) {
		if err := r.folders(ctx, root, rel); err != nil {
			return nil, err
		}
	}
	// The trailing slash makes ls refuse a file rather than describe it.
	res, err := r.Run.Read(ctx, execute.Argv{Tool: execute.Ls, Options: append([]string{"-a"}, lsOptions...), Operands: []string{dir + "/"}})
	if err != nil {
		return nil, lsError(dir, err)
	}
	out := map[string]Info{}
	// Line by line: a host may print millions of lines.
	for rest := res.Stdout; len(rest) > 0; {
		var line []byte
		line, rest, _ = bytes.Cut(rest, []byte("\n"))
		name, st, ok := parseLs(string(line))
		if !ok || !oneName(name) || rel == "" && name == ".zfs" {
			continue
		}
		if len(out) == limit {
			break
		}
		out[name] = st.Info
	}
	return out, nil
}

// folders checks every folder from root down to rel is one, not a
// symlink: a symlink is ErrBadPath, anything else fs.ErrNotExist.
func (r Remote) folders(ctx context.Context, root, rel string) error {
	p := root
	for _, part := range append([]string{""}, strings.Split(rel, "/")...) {
		p = path.Join(p, part)
		st, err := r.Stat(ctx, p)
		switch {
		case err != nil:
			return err
		case st.Mode&fs.ModeSymlink != 0:
			return fmt.Errorf("%s: %w", p, ErrBadPath)
		case !st.Dir:
			return fmt.Errorf("%s: %w", p, fs.ErrNotExist)
		}
		if rel == "" {
			break
		}
	}
	return nil
}

// oneName reports whether name, as a host sent it, is one name in a
// folder: not empty, . or .., and without a slash or NUL, so no path is
// made of it that leads elsewhere.
func oneName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00")
}

// isSnapshotRoot reports whether root is MOUNTPOINT/.zfs/snapshot/NAME.
func isSnapshotRoot(root string) bool {
	return path.Base(path.Dir(root)) == "snapshot" && path.Base(path.Dir(path.Dir(root))) == ".zfs"
}

// Stat implements FS with ls -d, which describes a symlink, not where it
// leads, and -i for the inode.
func (r Remote) Stat(ctx context.Context, p string) (Stat, error) {
	res, err := r.Run.Read(ctx, execute.Argv{Tool: execute.Ls, Options: append([]string{"-di"}, lsOptions...), Operands: []string{p}})
	if err != nil {
		return Stat{}, lsError(p, err)
	}
	line, _, _ := strings.Cut(string(res.Stdout), "\n")
	ino, rest, _ := strings.Cut(strings.TrimLeft(line, " "), " ")
	_, st, ok := parseLs(rest)
	if !ok {
		return Stat{}, fmt.Errorf("%s: ls printed %q", p, line)
	}
	st.Ino, _ = strconv.ParseUint(ino, 10, 64)
	return st, nil
}

// lsError tells a missing path and a refused one apart, by ls's own
// words in the C locale execute runs it in.
func lsError(p string, err error) error {
	var ce *execute.CommandError
	if errors.As(err, &ce) {
		switch msg := ce.Stderr.Raw(); {
		case strings.Contains(msg, "No such file or directory"), strings.Contains(msg, "Not a directory"):
			return fmt.Errorf("%s: %w", p, fs.ErrNotExist)
		case strings.Contains(msg, "Permission denied"):
			return fmt.Errorf("%s: %w", p, fs.ErrPermission)
		}
	}
	return fmt.Errorf("listing %s: %w", p, err)
}

// parseLs reads one line of ls -lnb --time-style=+%s.%N: mode, links,
// uid, gid, size (or major, minor), time, name, and for a symlink
// " -> " and its target, which the escapes keep apart from the name.
func parseLs(line string) (string, Stat, bool) {
	f := strings.Fields(line)
	if len(f) < 7 || len(f[0]) < 10 {
		return "", Stat{}, false
	}
	typ := f[0][0]
	n := 6 // fields before the name
	if typ == 'b' || typ == 'c' {
		n = 7 // "major, minor" in place of the size
	}
	if len(f) <= n {
		return "", Stat{}, false
	}
	uid, err1 := strconv.ParseUint(f[2], 10, 32)
	gid, err2 := strconv.ParseUint(f[3], 10, 32)
	secs, nanos, _ := strings.Cut(f[n-1], ".")
	sec, err3 := strconv.ParseInt(secs, 10, 64)
	nsec, _ := strconv.ParseInt(nanos, 10, 64)
	if err := errors.Join(err1, err2, err3); err != nil {
		return "", Stat{}, false
	}
	size, _ := strconv.ParseInt(f[4], 10, 64)
	// The name is the rest of the line after the n-th field: escaped, it
	// holds no unescaped space but those of " -> ".
	rest := line
	for range n {
		rest = strings.TrimLeft(rest, " ")
		_, rest, _ = strings.Cut(rest, " ")
	}
	name := strings.TrimLeft(rest, " ")
	if typ == 'l' {
		name, _, _ = strings.Cut(name, " -> ")
	}
	st := Stat{Info: Info{Dir: typ == 'd', Mode: lsMode(f[0]), Size: size, ModTime: time.Unix(sec, nsec)}, UID: uint32(uid), GID: uint32(gid)}
	return unescape(name), st, true
}

// lsMode is the type and permissions ls shows, as an fs.FileMode.
func lsMode(s string) fs.FileMode {
	var m fs.FileMode
	switch s[0] {
	case 'd':
		m = fs.ModeDir
	case 'l':
		m = fs.ModeSymlink
	case 'p':
		m = fs.ModeNamedPipe
	case 's':
		m = fs.ModeSocket
	case 'b':
		m = fs.ModeDevice
	case 'c':
		m = fs.ModeDevice | fs.ModeCharDevice
	}
	for i, c := range s[1:10] {
		if c != '-' {
			m |= 1 << (8 - i)
		}
	}
	return m
}

// unescape reverses ls -b: \ooo octal, \t \n and the like, and a
// backslash before any other character stands for that character.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch c := s[i]; {
		case c >= '0' && c <= '7' && i+2 < len(s):
			v, err := strconv.ParseUint(s[i:i+3], 8, 8)
			if err == nil {
				b.WriteByte(byte(v))
				i += 2
				continue
			}
			b.WriteByte(c)
		case strings.IndexByte("abfnrtv", c) >= 0:
			b.WriteByte("\a\b\f\n\r\t\v"[strings.IndexByte("abfnrtv", c)])
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
