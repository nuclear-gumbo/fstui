// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_integration && !fstui_nowrite

package zfs_test

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/testpool"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/plan"
)

// transferSource is a filesystem a of a new test pool with three
// snapshots, s2 holding size bytes of random data.
func transferSource(t *testing.T, size int) (*testpool.Pool, string) {
	t.Helper()
	p := testpool.New(t, "", 1)
	src := p.CreateFilesystem("a")
	mnt := filepath.Join(testpool.Dir, "mnt", p.Name, "a")
	write := func(name string, n int) {
		t.Helper()
		b := make([]byte, n)
		if _, err := rand.Read(b); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(mnt, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
		p.Sync()
	}
	write("one", 1<<20)
	p.Snapshot("a", "s1")
	write("two", size)
	p.Snapshot("a", "s2")
	write("three", 1<<20)
	p.Snapshot("a", "s3")
	return p, src
}

// snapsOf lists the short names of ds's snapshots, oldest first.
func snapsOf(t *testing.T, b plan.Builder, ds string) []string {
	t.Helper()
	pts, err := b.R.GUIDPoints(t.Context(), ds)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range pts {
		out = append(out, p.Short())
	}
	return out
}

func heldBy(t *testing.T, b plan.Builder, snaps ...string) map[string][]string {
	t.Helper()
	h, err := b.R.Holds(t.Context(), snaps)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// A full transfer into a new dataset, then an incremental one into it;
// the holds are gone afterwards, and the copy is not mounted.
func TestIntegrationTransfer(t *testing.T) {
	p, src := transferSource(t, 1<<20)
	b, pl, _, _ := writeSetup(t)
	dst := p.Name + "/copy"
	tr, err := b.Transfer(t.Context(), []string{src + "@s1"}, dst, zfs.SendOptions{Compressed: true})
	mustRun(t, pl, tr, err)
	tr, err = b.Transfer(t.Context(), []string{src + "@s2", src + "@s3"}, dst, zfs.SendOptions{Compressed: true})
	if err == nil && (len(tr.Streams) != 2 || tr.Streams[0].Send.String() != "zfs send -c -i "+src+"@s1 -- "+src+"@s2") {
		t.Fatalf("streams %+v", tr.Streams)
	}
	mustRun(t, pl, tr, err)
	if got := snapsOf(t, b, dst); !slices.Equal(got, []string{"s1", "s2", "s3"}) {
		t.Errorf("target has %v", got)
	}
	for s, tags := range heldBy(t, b, src+"@s1", src+"@s2", src+"@s3") {
		if slices.Contains(tags, plan.TransferHold) {
			t.Errorf("%s still held", s)
		}
	}
	got, err := b.R.Get(t.Context(), []string{dst}, []string{"mounted"})
	if err != nil || got[dst]["mounted"] != "no" {
		t.Errorf("mounted %v, %v", got, err)
	}
	again, err := b.Transfer(t.Context(), []string{src + "@s3"}, dst, zfs.SendOptions{})
	if err != nil || len(again.Blocked) != 1 {
		t.Errorf("nothing left to send: blocked %v, %v", again.Blocked, err)
	}
}

// A transfer stopped mid-stream keeps what arrived and the holds; the
// next transfer resumes it first, then releases them.
func TestIntegrationTransferStopAndResume(t *testing.T) {
	p, src := transferSource(t, 160<<20)
	b, pl, _, _ := writeSetup(t)
	dst := p.Name + "/copy"
	tr, err := b.Transfer(t.Context(), []string{src + "@s1", src + "@s2"}, dst, zfs.SendOptions{})
	if err != nil || len(tr.Blocked) != 0 || len(tr.Streams) != 2 {
		t.Fatalf("%+v, %v", tr, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		for tr.Progress.Stream.Load() < 1 || tr.Progress.Moved.Load() < 4<<20 {
			time.Sleep(time.Millisecond)
		}
		cancel()
	}()
	if _, err := pl.Run(ctx, tr); !errors.Is(err, execute.ErrStopped) {
		t.Fatalf("stopped: %v", err)
	}
	cut, err := b.R.Target(t.Context(), dst)
	if err != nil || cut.ResumeToken == "" {
		t.Fatalf("no resume token after the stop: %+v, %v", cut, err)
	}
	if h := heldBy(t, b, src+"@s1", src+"@s2"); !slices.Contains(h[src+"@s2"], plan.TransferHold) {
		t.Errorf("holds released after a stop: %v", h)
	}
	tr, err = b.Transfer(t.Context(), []string{src + "@s2", src + "@s3"}, dst, zfs.SendOptions{})
	if err == nil && (len(tr.Streams) != 2 || tr.Streams[0].Send.Options[1] != "-t") {
		t.Fatalf("not resumed first: %+v", tr.Streams)
	}
	mustRun(t, pl, tr, err)
	if got := snapsOf(t, b, dst); !slices.Equal(got, []string{"s1", "s2", "s3"}) {
		t.Errorf("target has %v", got)
	}
	for s, tags := range heldBy(t, b, src+"@s1", src+"@s2", src+"@s3") {
		if slices.Contains(tags, plan.TransferHold) {
			t.Errorf("%s still held", s)
		}
	}
}

// A target changed since the snapshot both have is refused, as ZFS
// would refuse the stream.
func TestIntegrationTransferRefusesAChangedTarget(t *testing.T) {
	p, src := transferSource(t, 1<<20)
	b, pl, _, _ := writeSetup(t)
	dst := p.Name + "/copy"
	tr, err := b.Transfer(t.Context(), []string{src + "@s1"}, dst, zfs.SendOptions{})
	mustRun(t, pl, tr, err)
	p.SetProperty("copy", "mountpoint", filepath.Join(testpool.Dir, "mnt", p.Name, "copy"))
	if err := os.WriteFile(filepath.Join(testpool.Dir, "mnt", p.Name, "copy", "local"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.Sync()
	tr, err = b.Transfer(t.Context(), []string{src + "@s2"}, dst, zfs.SendOptions{})
	if err != nil || len(tr.Streams) != 0 || len(tr.Blocked) == 0 {
		t.Errorf("streams %v, blocked %v, %v", tr.Streams, tr.Blocked, err)
	}
}

// stopAt runs tr and stops it once stream i has copied 4 MiB.
func stopAt(t *testing.T, pl interface {
	Run(context.Context, *mutate.Plan) (execute.Report, error)
}, tr *mutate.Plan, i int32,
) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		for tr.Progress.Stream.Load() < i || tr.Progress.Moved.Load() < 4<<20 {
			time.Sleep(time.Millisecond)
		}
		cancel()
	}()
	if _, err := pl.Run(ctx, tr); !errors.Is(err, execute.ErrStopped) {
		t.Fatalf("stopped: %v", err)
	}
}

// Aborting a full stream cut off destroys the dataset it created; an
// incremental one only what arrived of it.
func TestIntegrationReceiveAbort(t *testing.T) {
	p, src := transferSource(t, 160<<20)
	b, pl, _, _ := writeSetup(t)
	full := p.Name + "/full"
	tr, err := b.Transfer(t.Context(), []string{src + "@s2"}, full, zfs.SendOptions{})
	if err != nil {
		t.Fatal(err)
	}
	stopAt(t, pl, tr, 0)
	ab, err := b.ReceiveAbort(t.Context(), full)
	if err == nil && mutate.TierOf(ab) != mutate.High {
		t.Errorf("tier %v", mutate.TierOf(ab))
	}
	mustRun(t, pl, ab, err)
	if gone, err := b.R.Target(t.Context(), full); err != nil || gone.Exists {
		t.Errorf("after aborting a full stream: %+v, %v", gone, err)
	}

	incr := p.Name + "/incr"
	tr, err = b.Transfer(t.Context(), []string{src + "@s1", src + "@s2"}, incr, zfs.SendOptions{})
	if err != nil {
		t.Fatal(err)
	}
	stopAt(t, pl, tr, 1)
	ab, err = b.ReceiveAbort(t.Context(), incr)
	mustRun(t, pl, ab, err)
	kept, err := b.R.Target(t.Context(), incr)
	if err != nil || !kept.Exists || kept.ResumeToken != "" || len(kept.Points) != 1 {
		t.Errorf("after aborting an incremental stream: %+v, %v", kept, err)
	}
}
