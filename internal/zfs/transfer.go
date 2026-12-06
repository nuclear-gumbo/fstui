// SPDX-License-Identifier: GPL-3.0-or-later

package zfs

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/nuclear-gumbo/fstui/internal/format"
)

// TransferInput is what PlanTransfer decides from: the marked snapshots
// of one source dataset, everything the source has, and the target as
// read on its host.
type TransferInput struct {
	Marked       []GUIDPoint // snapshots of the source, in any order
	SourcePoints []GUIDPoint // the source's snapshots and bookmarks
	Target       Target
	// Common and WrittenSince: the common point CommonPoint found, and
	// what the target wrote since its copy of it (written@ there).
	WrittenSince uint64
	// Resume is what the target's resume token continues, as the source
	// read it; nil if it could not (ResumeErr says why).
	Resume    *Resume
	ResumeErr error
	Options   SendOptions
}

// Transfer is a planned send into a target: its streams in order, or why
// it cannot run.
type Transfer struct {
	Steps []SendStep
	// ResumeToken is set when Steps[0] resumes a receive cut off before.
	ResumeToken string
	// Common is the snapshot both sides have, on the source (a snapshot
	// or bookmark) and on the target; empty for a full stream.
	CommonSource, CommonTarget string
	// Skipped are marked snapshots the target already has; Kept are the
	// target's own snapshots after the common one, which ZFS keeps.
	Skipped, Kept []string
	Blocked       []string
	// Abort is set when the target's partial receive cannot be resumed
	// from this source: aborting it (zfs receive -A) is its own change.
	Abort bool
	// RollbackTo is set when the target changed since the common
	// snapshot: rolling back to it (its own change) makes the transfer
	// possible, destroying Lost.
	RollbackTo string
	Lost       []string
}

// CommonPoint is the newest snapshot of the target whose GUID the source
// has, as a snapshot or else a bookmark: where an incremental stream
// starts. ok is false when they share none.
func CommonPoint(source []GUIDPoint, target Target) (src, dst GUIDPoint, ok bool) {
	for i := len(target.Points) - 1; i >= 0; i-- {
		t := target.Points[i]
		if t.Bookmark {
			continue
		}
		var mark *GUIDPoint
		for j := range source {
			if source[j].GUID != t.GUID {
				continue
			}
			if !source[j].Bookmark {
				return source[j], t, true
			}
			mark = &source[j]
		}
		if mark != nil {
			return *mark, t, true
		}
	}
	return GUIDPoint{}, GUIDPoint{}, false
}

// PlanTransfer decides the streams of a transfer. It never plans a
// receive that overwrites the target (receive -F): a target that shares
// no snapshot with the source, or changed since the one it shares, is
// refused with what would make it possible.
func PlanTransfer(in TransferInput) Transfer {
	var t Transfer
	marked := slices.Clone(in.Marked)
	slices.SortFunc(marked, func(a, b GUIDPoint) int { return cmp.Compare(a.CreateTXG, b.CreateTXG) })
	if len(marked) == 0 {
		t.Blocked = append(t.Blocked, "no snapshot is marked to send")
		return t
	}
	tg := in.Target
	if tg.ResumeToken != "" {
		if !t.resumeFirst(in, &tg) {
			return t
		}
		in.WrittenSince = 0
	}
	if !tg.Exists {
		t.Steps = append(t.Steps, chain(SendStep{To: marked[0].Name}, marked, in.Options)...)
		return t
	}
	src, dst, ok := CommonPoint(in.SourcePoints, tg)
	if !ok {
		t.Blocked = append(t.Blocked, fmt.Sprintf("%s exists and has no snapshot in common with the source; fstui does not overwrite a dataset", tg.Name))
		return t
	}
	t.CommonSource, t.CommonTarget = src.Name, dst.Name
	t.Kept = snapshotsAfter(tg.Points, dst.Name)
	if in.WrittenSince > 0 {
		t.Blocked = append(t.Blocked, fmt.Sprintf("%s changed since %s (%s written): ZFS refuses the stream", tg.Name, dst.Name, format.Size(in.WrittenSince, false)))
		t.RollbackTo, t.Lost = dst.Name, t.Kept
		t.Kept = nil
		return t
	}
	var rest []GUIDPoint
	t.Skipped, rest = splitAt(marked, src.CreateTXG)
	if len(rest) == 0 {
		if t.ResumeToken == "" {
			t.Blocked = append(t.Blocked, fmt.Sprintf("%s already has every marked snapshot", tg.Name))
		}
		return t
	}
	t.Steps = append(t.Steps, chain(SendStep{From: src.Name, To: rest[0].Name}, rest, in.Options)...)
	return t
}

// resumeFirst plans resuming the target's partial receive as the first
// step, and gives tg the snapshot it brings; false, with the reason
// blocked, when it cannot be resumed from this source.
func (t *Transfer) resumeFirst(in TransferInput, tg *Target) bool {
	r, ok := resumable(in)
	if !ok || in.Options.Raw && !in.Resume.Raw {
		why := "it continues a snapshot this source does not have"
		switch {
		case in.ResumeErr != nil:
			why = in.ResumeErr.Error()
		case ok:
			// zfs send -t takes its options from the token: a stream that
			// was not raw would carry the data decrypted.
			why = "it was not sent raw, and resuming it would send the data decrypted"
		}
		t.Blocked = append(t.Blocked, fmt.Sprintf("%s holds a partly received stream that cannot be resumed from here: %s", tg.Name, why))
		t.Abort = true
		return false
	}
	t.ResumeToken = tg.ResumeToken
	// From is the source of an incremental stream cut off: zfs send -t
	// does not name it, but it was held for the resume, and is released
	// with the rest once the stream is received.
	t.Steps = append(t.Steps, SendStep{Token: tg.ResumeToken, From: snapshotByGUID(in.SourcePoints, in.Resume.FromGUID), To: r.Name})
	tg.Points = append(slices.Clone(tg.Points), GUIDPoint{Name: tg.Name + "@" + r.Short(), GUID: r.GUID, CreateTXG: maxTXG})
	tg.Exists = true
	return true
}

// snapshotByGUID names the snapshot of points with guid, or "".
func snapshotByGUID(points []GUIDPoint, guid uint64) string {
	if guid == 0 {
		return ""
	}
	for _, p := range points {
		if !p.Bookmark && p.GUID == guid {
			return p.Name
		}
	}
	return ""
}

// snapshotsAfter names the snapshots of points after the one named.
func snapshotsAfter(points []GUIDPoint, name string) []string {
	var out []string
	after := false
	for _, p := range points {
		if after && !p.Bookmark {
			out = append(out, p.Name)
		}
		after = after || p.Name == name
	}
	return out
}

// splitAt divides marked, oldest first, into the snapshots up to txg,
// which the target has, and the rest.
func splitAt(marked []GUIDPoint, txg uint64) (have []string, rest []GUIDPoint) {
	for _, m := range marked {
		if m.CreateTXG <= txg {
			have = append(have, m.Name)
		} else {
			rest = append(rest, m)
		}
	}
	return have, rest
}

// maxTXG orders a resumed snapshot after every other the target has.
const maxTXG = ^uint64(0)

// resumable finds the source snapshot the target's token continues: the
// token comes from the receiving host, so both its GUID and its name
// must be a snapshot of this source.
func resumable(in TransferInput) (GUIDPoint, bool) {
	if in.Resume == nil {
		return GUIDPoint{}, false
	}
	for _, p := range in.SourcePoints {
		if !p.Bookmark && p.GUID == in.Resume.ToGUID && p.Name == in.Resume.ToName {
			return p, true
		}
	}
	return GUIDPoint{}, false
}

// chain is first, then a stream to each later snapshot of marked, or one
// stream carrying them all with Intermediates.
func chain(first SendStep, marked []GUIDPoint, o SendOptions) []SendStep {
	steps := []SendStep{first}
	switch {
	case len(marked) == 1:
	case o.Intermediates:
		steps = append(steps, SendStep{From: marked[0].Name, To: marked[len(marked)-1].Name})
	default:
		for i := 1; i < len(marked); i++ {
			steps = append(steps, SendStep{From: marked[i-1].Name, To: marked[i].Name})
		}
	}
	return steps
}
