// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_integration && !fstui_nowrite

package zfs_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/audit"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/statedir"
	"github.com/nuclear-gumbo/fstui/internal/testpool"
	"github.com/nuclear-gumbo/fstui/internal/ui/actions"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/plan"
)

// A transfer from this machine into FSTUI_TEST_SSH_HOST (this machine
// over ssh, named "lo"): the receiving side runs there under its lock,
// its records name the host and reach its journal, and the lock is let
// go afterwards. Held by another fstui, the lock refuses the transfer
// before anything is sent.
func TestIntegrationTransferToAHost(t *testing.T) {
	p, src := transferSource(t, 1<<20)
	rem := remoteTo(t, "FSTUI_TEST_SSH_HOST")
	if _, err := rem.Probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	hostLock := filepath.Join(t.TempDir(), "fstui.lock")
	tools, err := execute.Resolve(execute.ZFS, execute.Zpool)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s := actions.NewSession(actions.Config{
		Tools: tools, Paths: actions.Paths{AuditDir: filepath.Join(dir, "audit"), Plans: filepath.Join(dir, "plans"), Lock: filepath.Join(dir, "local.lock"), NoSyslog: true},
		Host: "test", Version: "test", Now: time.Now,
		Hosts: func(_ context.Context, name string) (*execute.Remote, string, error) {
			if name != "lo" {
				return nil, "", errors.New("no such host")
			}
			return rem, hostLock, nil
		},
	})
	t.Cleanup(s.Close)
	if err := s.EnableWrite(); err != nil {
		t.Fatal(err)
	}
	b := plan.Builder{R: zfs.NewReader(execute.NewRunner(tools)), Hosts: func(context.Context, string) (zfs.TransferTarget, error) {
		return zfs.NewReader(rem), nil
	}}
	dst := p.Name + "/there"

	held, err := statedir.TakeLock(hostLock) // another fstui in write mode on the host
	if err != nil {
		t.Fatal(err)
	}
	tr, err := b.TransferTo(t.Context(), []string{src + "@s1"}, "lo", dst, zfs.SendOptions{})
	if err != nil || len(tr.Blocked) != 0 {
		t.Fatalf("%+v, %v", tr, err)
	}
	if _, err := s.Pipeline().Run(t.Context(), tr); !errors.Is(err, execute.ErrRemoteLockHeld) {
		t.Fatalf("with the host's lock held: %v", err)
	}
	if got, _ := b.R.Target(t.Context(), dst); got.Exists {
		t.Fatal("received although the host's lock was held")
	}
	if h := heldBy(t, b, src+"@s1"); !slices.Contains(h[src+"@s1"], plan.TransferHold) {
		t.Errorf("the hold was not kept: %v", h)
	}
	held.Release()

	start := time.Now()
	tr, err = b.TransferTo(t.Context(), []string{src + "@s1", src + "@s2"}, "lo", dst, zfs.SendOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pipeline().Run(t.Context(), tr); err != nil {
		t.Fatal(err)
	}
	if got := snapsOf(t, b, dst); !slices.Equal(got, []string{"s1", "s2"}) {
		t.Errorf("there: %v", got)
	}
	var onHost int
	for _, r := range auditRecords(t, filepath.Join(dir, "audit", audit.DefaultFile)) {
		if r.PlanID == strconv.FormatUint(tr.ID, 16) && r.Host == rem.Destination() {
			onHost++
		}
	}
	if onHost != 4 { // two receives, each recorded before and after
		t.Errorf("%d records name the host, want 4", onHost)
	}
	// The host's syslog gets both sides of each stream: 8 records.
	testpool.WaitJournal(t, start, `"plan_id":"`+strconv.FormatUint(tr.ID, 16)+`"`, 8)
	waitLockFree(t, hostLock)
}
