// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package plan

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/nuclear-gumbo/fstui/internal/format"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/name"
)

// TransferHold is the hold tag a transfer puts on the snapshots it sends
// until they are received, so a stream cut off can always be resumed.
const TransferHold = "fstui-send"

// Transfer plans sending marked snapshots of one dataset into dst on the
// same host: holds on what it sends, the streams (zfs send piped into
// zfs receive -u, with -s where the pool keeps a stream cut off), and
// the release of the holds once every stream is received. It never
// overwrites dst (no receive -F); docs/changes.md, Sending snapshots.
func (b Builder) Transfer(ctx context.Context, marked []string, dst string, o zfs.SendOptions) (*mutate.Plan, error) {
	return b.TransferTo(ctx, marked, "", dst, o)
}

// TransferTo is Transfer into dst on host, a host listed under hosts:
// (empty: the same host). The receiving side runs there over ssh, under
// that host's write-mode lock while the streams run.
func (b Builder) TransferTo(ctx context.Context, marked []string, host, dst string, o zfs.SendOptions) (*mutate.Plan, error) {
	src, err := transferSource(marked, host, dst)
	if err != nil {
		return nil, err
	}
	to, err := b.targetReader(ctx, host)
	if err != nil {
		return nil, err
	}
	rep, err := zfs.ReadTransfer(ctx, b.R, to, src, marked, dst, o)
	if err != nil {
		return nil, err
	}
	where := dst
	if host != "" {
		where = dst + " on " + host
	}
	p := newPlan(mutate.Transfer, transferSummary(rep, where), []string{dst}, map[string]string{
		"snapshots": joinList(marked), "target": dst, "target_host": host,
		"compressed": boolParam(o.Compressed), "raw": boolParam(o.Raw), "intermediates": boolParam(o.Intermediates),
	})
	p.ReceiveHost = host
	if host != "" {
		affects(p, "receives on "+show(host)+" over ssh: fstui holds "+show(host)+"'s write-mode lock while the streams run, and records them in its syslog too")
	}
	p.Blocked = append(p.Blocked, rep.Blocked...)
	describeTransfer(p, rep, o)
	if err := b.transferEncryption(ctx, p, src, o); err != nil {
		return nil, err
	}
	if host == "" {
		if err := b.checkReceive(ctx, p, rep.Target); err != nil {
			return nil, err
		}
	}
	if len(rep.Steps) > 0 {
		if err := b.transferStreams(ctx, p, rep, dst, o); err != nil {
			return nil, err
		}
	}
	watched := slices.Clone(marked)
	if host == "" {
		watched = append(watched, dst)
	}
	return p, b.watchWith(ctx, p, watched, func(ctx context.Context) (mutate.Fingerprint, error) {
		t, err := to.Target(ctx, dst)
		if err != nil {
			return nil, err
		}
		return mutate.Fingerprint{
			dst + " exists":       fmt.Sprint(t.Exists),
			dst + " guid":         fmt.Sprint(t.GUID),
			dst + " resume token": t.ResumeToken,
			dst + " written":      fmt.Sprint(t.Written),
		}, nil
	})
}

// transferSource is the one dataset the marked snapshots belong to,
// checked against the target.
func transferSource(marked []string, host, dst string) (string, error) {
	if err := parseSnapshots(marked); err != nil {
		return "", err
	}
	src, _, _ := strings.Cut(marked[0], "@")
	for _, m := range marked[1:] {
		if ds, _, _ := strings.Cut(m, "@"); ds != src {
			return "", errors.New("the marked snapshots belong to more than one dataset; send one dataset at a time")
		}
	}
	if _, err := name.ParseDataset(dst); err != nil {
		return "", err
	}
	if dst == src && host == "" {
		return "", errors.New("the target is the dataset the snapshots belong to")
	}
	return src, nil
}

// targetReader reads the receiving side: the host shown, or host.
func (b Builder) targetReader(ctx context.Context, host string) (zfs.TransferTarget, error) {
	if host == "" {
		return b.R, nil
	}
	if b.Hosts == nil {
		return nil, errors.New("this fstui reaches no other hosts")
	}
	return b.Hosts(ctx, host)
}

func transferSummary(rep zfs.TransferReport, dst string) string {
	if len(rep.Steps) == 1 {
		return "Send " + show(rep.Steps[0].To) + " to " + show(dst)
	}
	return fmt.Sprintf("Send %d Streams to %s", len(rep.Steps), show(dst))
}

// transferStreams adds the holds, the streams and the release.
func (b Builder) transferStreams(ctx context.Context, p *mutate.Plan, rep zfs.TransferReport, dst string, o zfs.SendOptions) error {
	var held []string
	for _, s := range rep.Steps {
		for _, n := range []string{s.From, s.To} {
			if strings.Contains(n, "@") && !slices.Contains(held, n) {
				held = append(held, n)
			}
		}
		p.Streams = append(p.Streams, mutate.Stream{Send: s.Argv(o, false), Receive: zfs.ReceiveArgv(dst, rep.Resumable)})
	}
	for i := range p.Streams {
		p.Streams[i].Estimate = rep.Estimate[i]
	}
	holds, err := b.R.Holds(ctx, held)
	if err != nil {
		return err
	}
	var toHold []string
	for _, h := range held {
		if !slices.Contains(holds[h], TransferHold) {
			toHold = append(toHold, h)
		}
	}
	if len(toHold) > 0 {
		p.Steps = append(p.Steps, zfsArgv([]string{"hold"}, append([]string{TransferHold}, toHold...)...))
	}
	p.After = append(p.After, zfsArgv([]string{"release"}, append([]string{TransferHold}, held...)...))
	p.Progress = new(mutate.Progress)
	return nil
}

// describeTransfer says what the transfer sends, keeps and creates.
func describeTransfer(p *mutate.Plan, rep zfs.TransferReport, o zfs.SendOptions) {
	for i, s := range rep.Steps {
		size := "size unknown"
		if i < len(rep.Estimate) {
			size = "about " + format.Size(rep.Estimate[i], false)
		}
		switch {
		case s.Token != "":
			affects(p, fmt.Sprintf("resumes the stream of %s cut off before (%s left)", s.To, size))
		case s.From == "":
			affects(p, fmt.Sprintf("sends %s in full (%s)", s.To, size))
		case o.Intermediates:
			affects(p, fmt.Sprintf("sends every snapshot from %s to %s (%s)", s.From, s.To, size))
		default:
			affects(p, fmt.Sprintf("sends the changes from %s to %s (%s)", s.From, s.To, size))
		}
	}
	for _, s := range rep.Skipped {
		affects(p, fmt.Sprintf("skips %s: %s has it", s, rep.Target.Name))
	}
	for _, k := range rep.Kept {
		affects(p, fmt.Sprintf("keeps %s, which only the target has", k))
	}
	if len(rep.Steps) > 0 && !rep.Target.Exists {
		affects(p, fmt.Sprintf("creates %s without mounting it (zfs receive -u); it takes its mountpoint from the dataset above", rep.Target.Name))
	}
	if len(rep.Steps) > 0 {
		affects(p, "holds what it sends with tag "+TransferHold+" until it is received; a transfer stopped or failed keeps the holds, so it can be resumed")
		if !rep.Resumable {
			affects(p, "a stream cut off cannot be resumed: the target pool's extensible_dataset feature is not enabled")
		}
	}
	if rep.Abort {
		p.Blocked = append(p.Blocked, "abort the partly received stream first (Abort a Partial Receive on "+show(rep.Target.Name)+"), which deletes what arrived of it")
	}
	if rep.RollbackTo != "" {
		fix := "rolling " + show(rep.Target.Name) + " back to " + show(rep.RollbackTo) + " (its own change) would allow it"
		if len(rep.Lost) > 0 {
			fix += ", destroying " + strings.Join(rep.Lost, ", ")
		}
		p.Blocked = append(p.Blocked, fix)
	}
}

// checkReceive blocks a transfer the user's delegated permissions on
// this host do not allow (zfs-allow(8)): receive, or receive:append,
// with create and mount, on the target or, for a new one, its parent.
// On another host the receive runs as fstui's login there, whose rights
// zfs checks.
func (b Builder) checkReceive(ctx context.Context, p *mutate.Plan, t zfs.Target) error {
	if b.Permits == nil {
		return nil
	}
	where := t.Name
	if !t.Exists {
		i := strings.LastIndex(where, "/")
		if i < 0 {
			return nil // a pool: refused already
		}
		where = where[:i]
	}
	perms, err := b.Permits(ctx, where)
	if err != nil {
		return err
	}
	var miss []string
	if !perms["receive"] && !perms["receive:append"] {
		miss = append(miss, "receive")
	}
	for _, n := range []string{"create", "mount"} {
		if !perms[n] {
			miss = append(miss, n)
		}
	}
	blockIf(p, len(miss) > 0, "needs root or delegated "+strings.Join(miss, ", ")+" on "+show(where))
	return nil
}

// transferEncryption refuses a send of an encrypted dataset whose key is
// not loaded unless it is raw, and says when its data leaves decrypted.
func (b Builder) transferEncryption(ctx context.Context, p *mutate.Plan, src string, o zfs.SendOptions) error {
	if o.Raw {
		return nil
	}
	props, err := b.R.Get(ctx, []string{src}, []string{"encryption", "keystatus"})
	if err != nil {
		return err
	}
	if enc := props[src]["encryption"]; enc == "" || enc == "off" {
		return nil
	}
	if props[src]["keystatus"] == "unavailable" {
		p.Blocked = append(p.Blocked, "the key of "+show(src)+" is not loaded; only a raw send works")
		return nil
	}
	affects(p, show(src)+" is encrypted: without a raw send its data arrives decrypted")
	return nil
}

// ReceiveAbort plans "zfs receive -A ds": deleting what arrived of a
// stream cut off, so another can be received. After a full stream the
// dataset holds nothing else and is destroyed with it.
func (b Builder) ReceiveAbort(ctx context.Context, ds string) (*mutate.Plan, error) {
	if err := parseDS(ds); err != nil {
		return nil, err
	}
	t, err := b.R.Target(ctx, ds)
	if err != nil {
		return nil, err
	}
	whole := t.Exists && len(t.Points) == 0
	p := newPlan(mutate.ReceiveAbort, "Abort the Partial Receive into "+show(ds), []string{ds},
		map[string]string{"dataset": ds, "dataset_destroyed": boolParam(whole)},
		zfsArgv([]string{"receive", "-A"}, ds))
	switch {
	case !t.Exists:
		p.Blocked = append(p.Blocked, show(ds)+" does not exist")
	case t.ResumeToken == "":
		p.Blocked = append(p.Blocked, show(ds)+" has no partly received stream")
	case whole:
		p.Preview.Destroys = append(p.Preview.Destroys, termtext.New(ds))
		p.Irreversible = []string{"The dataset was created by a full stream cut off, and holds only what arrived of it; it is destroyed."}
	default:
		p.Preview.Destroys = append(p.Preview.Destroys, termtext.New(ds+"/%recv"))
		affects(p, "deletes what arrived of the stream cut off; "+show(ds)+" and its snapshots stay as they are")
	}
	affects(p, "snapshots held with tag "+TransferHold+" on the sending side stay held; release them there (Release a Hold)")
	return p, b.watchWith(ctx, p, []string{ds}, func(ctx context.Context) (mutate.Fingerprint, error) {
		t, err := b.R.Target(ctx, ds)
		if err != nil {
			return nil, err
		}
		return mutate.Fingerprint{ds + " resume token": t.ResumeToken}, nil
	})
}
