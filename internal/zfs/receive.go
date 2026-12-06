// SPDX-License-Identifier: GPL-3.0-or-later

package zfs

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// Target is what fstui reads of a dataset before receiving into it
// (testdata/zfs/2.3.9/receive, scripts/capture-receive.sh).
type Target struct {
	// Exists is false for a dataset that is not there yet: a full
	// stream creates it.
	Exists bool
	Name   string
	Type   string // filesystem or volume
	GUID   uint64
	// ResumeToken is set while a receive cut off with -s waits to be
	// resumed or aborted; "" otherwise.
	ResumeToken string
	// Written is what changed since the newest snapshot. With a resume
	// token it includes the partly received data.
	Written    uint64
	Mountpoint termtext.Text
	CanMount   string
	// Points are its snapshots and bookmarks, oldest first.
	Points []GUIDPoint
}

// GUIDPoint is a snapshot or bookmark with its GUID: a snapshot and its
// received copy share one, whatever their names.
type GUIDPoint struct {
	Name      string
	Bookmark  bool
	GUID      uint64
	CreateTXG uint64
}

// Short is the part after @ or #.
func (p GUIDPoint) Short() string {
	if i := strings.IndexAny(p.Name, "@#"); i >= 0 {
		return p.Name[i+1:]
	}
	return p.Name
}

const (
	targetColumns = "name,type,guid,createtxg,receive_resume_token,written,mountpoint,canmount"
	pointColumns  = "name,type,guid,createtxg"
)

// ParseTarget reads one line of zfs list -H -p -o targetColumns.
func ParseTarget(data []byte) (Target, error) {
	rows, err := tabFields(data, 8, "zfs list")
	if err != nil {
		return Target{}, err
	}
	if len(rows) != 1 {
		return Target{}, fmt.Errorf("zfs list: %d lines for one dataset", len(rows))
	}
	f := rows[0]
	t := Target{Exists: true, Name: f[0], Type: f[1], Mountpoint: termtext.New(f[6]), CanMount: f[7]}
	if t.GUID, err = strconv.ParseUint(f[2], 10, 64); err != nil {
		return Target{}, fmt.Errorf("zfs list: guid %q: %w", f[2], err)
	}
	if f[4] != "-" {
		if !validToken(f[4]) {
			return Target{}, fmt.Errorf("zfs list: receive_resume_token %q", f[4])
		}
		t.ResumeToken = f[4]
	}
	if t.Written, err = strconv.ParseUint(f[5], 10, 64); err != nil {
		return Target{}, fmt.Errorf("zfs list: written %q: %w", f[5], err)
	}
	return t, nil
}

// ParseGUIDPoints reads zfs list -H -p -o pointColumns.
func ParseGUIDPoints(data []byte) ([]GUIDPoint, error) {
	rows, err := tabFields(data, 4, "zfs list")
	if err != nil {
		return nil, err
	}
	out := make([]GUIDPoint, 0, len(rows))
	for _, f := range rows {
		p := GUIDPoint{Name: f[0], Bookmark: f[1] == "bookmark"}
		if f[1] != "snapshot" && f[1] != "bookmark" {
			return nil, fmt.Errorf("zfs list: %s is a %s", f[0], f[1])
		}
		if p.GUID, err = strconv.ParseUint(f[2], 10, 64); err != nil {
			return nil, fmt.Errorf("zfs list: guid %q: %w", f[2], err)
		}
		if p.CreateTXG, err = strconv.ParseUint(f[3], 10, 64); err != nil {
			return nil, fmt.Errorf("zfs list: createtxg %q: %w", f[3], err)
		}
		out = append(out, p)
	}
	return out, nil
}

// tokenPattern is a resume token as zfs prints it: version, checksum,
// length and compressed data, in hexadecimal.
var tokenPattern = regexp.MustCompile(`^[0-9]+-[0-9a-f]+-[0-9a-f]+-[0-9a-f]+$`)

func validToken(s string) bool { return len(s) < 1<<16 && tokenPattern.MatchString(s) }

// Target reads ds as a receiving side. A dataset that does not exist is
// an answer (Exists false), not an error.
func (r *Reader) Target(ctx context.Context, ds string) (Target, error) {
	res, err := r.run.Read(ctx, execute.Argv{
		Tool: execute.ZFS, Options: []string{"list", "-H", "-p", "-t", "filesystem,volume", "-o", targetColumns}, Operands: []string{ds},
	})
	var cmdErr *execute.CommandError
	if err != nil {
		if errors.As(err, &cmdErr) && onlyMissing(cmdErr.Stderr.Raw()) {
			return Target{Name: ds}, nil
		}
		return Target{}, fmt.Errorf("reading ZFS state: %w", err)
	}
	t, err := ParseTarget(res.Stdout)
	if err != nil {
		return Target{}, err
	}
	if t.Points, err = r.GUIDPoints(ctx, ds); err != nil {
		return Target{}, err
	}
	return t, nil
}

// GUIDPoints lists the snapshots and bookmarks of ds (not of its
// children) with their GUIDs, oldest first.
func (r *Reader) GUIDPoints(ctx context.Context, ds string) ([]GUIDPoint, error) {
	data, err := r.read(ctx, execute.Argv{
		Tool:     execute.ZFS,
		Options:  []string{"list", "-H", "-p", "-d", "1", "-t", "snapshot,bookmark", "-s", "createtxg", "-o", pointColumns},
		Operands: []string{ds},
	})
	if err != nil {
		return nil, err
	}
	return ParseGUIDPoints(data)
}

// Resume is what a resume token continues, as zfs send -t -n -v -P
// reads it on the sending side.
type Resume struct {
	// ToName is the snapshot the stream sends; FromGUID is the source of
	// an incremental stream, 0 for a full one.
	ToName           string
	ToGUID, FromGUID uint64
	// Size is the estimate of what is left to send.
	Size uint64
	// Raw is set when the stream was raw (rawok): zfs send -t takes its
	// options from the token, not from the command line.
	Raw bool
}

// ParseResume reads zfs send -t TOKEN -n -v -P: the token's contents,
// then the stream's line and its size.
func ParseResume(data []byte) (Resume, error) {
	var r Resume
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := sc.Text()
		key, value, ok := strings.Cut(strings.TrimSpace(line), " = ")
		switch {
		case ok && key == "toname":
			r.ToName = value
		case ok && key == "rawok":
			r.Raw = value == "1"
		case ok && (key == "toguid" || key == "fromguid"):
			n, err := strconv.ParseUint(strings.TrimPrefix(value, "0x"), 16, 64)
			if err != nil {
				return Resume{}, fmt.Errorf("resume token: %s %q: %w", key, value, err)
			}
			if key == "toguid" {
				r.ToGUID = n
			} else {
				r.FromGUID = n
			}
		case strings.HasPrefix(line, "size\t"):
			n, err := strconv.ParseUint(strings.TrimPrefix(line, "size\t"), 10, 64)
			if err != nil {
				return Resume{}, fmt.Errorf("zfs send: size %q: %w", line, err)
			}
			r.Size = n
		}
	}
	if r.ToName == "" || r.ToGUID == 0 {
		return Resume{}, errors.New("zfs send: no snapshot named by the resume token")
	}
	return r, nil
}

// Resume asks the sending side what token continues. The token comes
// from the receiving side, so it is checked before it is passed on.
func (r *Reader) Resume(ctx context.Context, token string) (Resume, error) {
	if !validToken(token) {
		return Resume{}, fmt.Errorf("resume token %q is not one zfs prints", token)
	}
	data, err := r.read(ctx, execute.Argv{Tool: execute.ZFS, Options: []string{"send", "-n", "-v", "-P", "-t", token}})
	if err != nil {
		return Resume{}, err
	}
	return ParseResume(data)
}
