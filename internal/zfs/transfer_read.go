// SPDX-License-Identifier: GPL-3.0-or-later

package zfs

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/format"
	"github.com/nuclear-gumbo/fstui/internal/zfs/name"
)

// TransferSource is what a transfer reads on the sending host.
type TransferSource interface {
	GUIDPoints(ctx context.Context, ds string) ([]GUIDPoint, error)
	Resume(ctx context.Context, token string) (Resume, error)
	EstimateSend(ctx context.Context, s SendStep, o SendOptions) (SendEstimate, error)
}

// TransferTarget is what a transfer reads on the receiving host.
type TransferTarget interface {
	Target(ctx context.Context, ds string) (Target, error)
	Get(ctx context.Context, names, props []string) (map[string]map[string]string, error)
	PoolProperties(ctx context.Context, pool name.Pool) (Pool, error)
}

// The Reader reads either side, here or on a host.
var (
	_ TransferSource = (*Reader)(nil)
	_ TransferTarget = (*Reader)(nil)
)

// TransferReport is a planned transfer with what was read to plan it.
type TransferReport struct {
	Transfer
	Target Target
	// Estimate is the size of each step, in order, and Total their sum.
	Estimate []uint64
	Total    uint64
	// Available is the free space where the target is or will be.
	Available uint64
	// Resumable is whether the receiving pool keeps a stream cut off
	// (zfs receive -s needs feature@extensible_dataset).
	Resumable bool
}

// ReadTransfer reads both sides and plans sending marked, snapshots of
// the source dataset src, into the target dataset dst.
func ReadTransfer(ctx context.Context, from TransferSource, to TransferTarget, src string, marked []string, dst string, o SendOptions) (TransferReport, error) {
	var rep TransferReport
	srcPoints, err := from.GUIDPoints(ctx, src)
	if err != nil {
		return rep, err
	}
	in := TransferInput{SourcePoints: srcPoints, Options: o}
	if in.Marked, err = markedPoints(srcPoints, src, marked); err != nil {
		return rep, err
	}
	if err := readTargetState(ctx, from, to, dst, &in); err != nil {
		return rep, err
	}
	rep.Target = in.Target
	rep.Transfer = PlanTransfer(in)
	if err := rep.space(ctx, from, to, in, o); err != nil {
		return rep, err
	}
	return rep, rep.feature(ctx, to, dst)
}

// markedPoints finds each marked name among the source's snapshots.
func markedPoints(points []GUIDPoint, src string, marked []string) ([]GUIDPoint, error) {
	var out []GUIDPoint
	for _, m := range marked {
		i := slices.IndexFunc(points, func(p GUIDPoint) bool { return p.Name == m && !p.Bookmark })
		if i < 0 {
			return nil, fmt.Errorf("%s is not a snapshot of %s", m, src)
		}
		out = append(out, points[i])
	}
	return out, nil
}

// readTargetState reads the target, what its resume token continues
// (asked of the source), and what it wrote since the common snapshot.
func readTargetState(ctx context.Context, from TransferSource, to TransferTarget, dst string, in *TransferInput) error {
	var err error
	if in.Target, err = to.Target(ctx, dst); err != nil {
		return err
	}
	if tok := in.Target.ResumeToken; tok != "" {
		if r, err := from.Resume(ctx, tok); err != nil {
			in.ResumeErr = err
		} else {
			in.Resume = &r
		}
		return nil
	}
	if !in.Target.Exists {
		return nil
	}
	if _, common, ok := CommonPoint(in.SourcePoints, in.Target); ok {
		in.WrittenSince, err = writtenSince(ctx, to, dst, common.Short())
	}
	return err
}

// writtenSince is written@snap of ds: what changed since that snapshot.
func writtenSince(ctx context.Context, to TransferTarget, ds, snap string) (uint64, error) {
	prop := "written@" + snap
	got, err := to.Get(ctx, []string{ds}, []string{prop})
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseUint(got[ds][prop], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("zfs get %s: %q: %w", prop, got[ds][prop], err)
	}
	return n, nil
}

// space estimates each stream and compares the sum with the free space
// of the target, or of its parent when the stream creates it.
func (rep *TransferReport) space(ctx context.Context, from TransferSource, to TransferTarget, in TransferInput, o SendOptions) error {
	if len(rep.Steps) == 0 {
		return nil
	}
	for _, s := range rep.Steps {
		n := uint64(0)
		if s.Token != "" && in.Resume != nil {
			n = in.Resume.Size
		} else if s.Token == "" {
			est, err := from.EstimateSend(ctx, s, o)
			if err != nil {
				return err
			}
			n = est.Total
		}
		rep.Estimate = append(rep.Estimate, n)
		rep.Total += n
	}
	where := rep.Target.Name
	if !rep.Target.Exists {
		parent, _, ok := cutLast(where)
		if !ok {
			rep.Blocked = append(rep.Blocked, where+" is a pool, not a dataset to receive into")
			return nil
		}
		pt, err := to.Target(ctx, parent)
		if err != nil {
			return err
		}
		if !pt.Exists {
			rep.Blocked = append(rep.Blocked, parent+" does not exist; zfs receive creates only the last part of "+where)
			return nil
		}
		where = parent
	}
	got, err := to.Get(ctx, []string{where}, []string{"available"})
	if err != nil {
		return err
	}
	if rep.Available, err = strconv.ParseUint(got[where]["available"], 10, 64); err != nil {
		return fmt.Errorf("zfs get available: %q: %w", got[where]["available"], err)
	}
	if rep.Total > rep.Available {
		rep.Blocked = append(rep.Blocked, fmt.Sprintf("the streams need about %s; %s has %s free",
			format.Size(rep.Total, false), where, format.Size(rep.Available, false)))
	}
	return nil
}

// feature reads whether the receiving pool can keep a stream cut off.
func (rep *TransferReport) feature(ctx context.Context, to TransferTarget, dst string) error {
	pool, _, _ := strings.Cut(dst, "/")
	pn, err := name.ParsePool(pool)
	if err != nil {
		return err
	}
	props, err := to.PoolProperties(ctx, pn)
	if err != nil {
		return err
	}
	v := props.Properties["feature@extensible_dataset"].Text.Raw()
	rep.Resumable = v == "enabled" || v == "active"
	return nil
}

func cutLast(ds string) (parent, last string, ok bool) {
	i := strings.LastIndex(ds, "/")
	if i < 0 {
		return "", ds, false
	}
	return ds[:i], ds[i+1:], true
}

// ReceiveArgv is the receiving side of a stream into dst: never mounted
// by the receive (-u), kept if cut off (-s) where the pool allows it,
// and never overwriting (no -F).
func ReceiveArgv(dst string, resumable bool) execute.Argv {
	opts := []string{"receive", "-u"}
	if resumable {
		opts = append(opts, "-s")
	}
	return execute.Argv{Tool: execute.ZFS, Options: opts, Operands: []string{dst}}
}
