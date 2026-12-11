// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo && !fstui_nowrite && !fstui_noremote

package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/audit"
	"github.com/nuclear-gumbo/fstui/internal/demo"
	"github.com/nuclear-gumbo/fstui/internal/schedule"
	"github.com/nuclear-gumbo/fstui/internal/ui/actions"
	"github.com/nuclear-gumbo/fstui/internal/zfs/plan"
)

// A node of the demo's cluster changes as a real host over ssh does:
// the change lands in that node's pools, is recorded as made there, and
// its schedules are not offered.
func TestDemoNodeChanges(t *testing.T) {
	cmds, err := demo.NewHost("pve2")
	if err != nil {
		t.Fatal(err)
	}
	r := demoReader(cmds)
	h := demoWrite(cmds, r, nil, "pve2", "root@192.0.2.2")
	if h.simulate == nil || h.offers == nil || h.host != "pve2 via ssh to root@192.0.2.2" {
		t.Fatalf("hooks %+v", h)
	}
	if _, why := withSchedules(h, schedule.Reader{}); why == "" {
		t.Error("schedules offered on a node")
	}
	dir := t.TempDir()
	s := actions.NewSession(actions.Config{
		Paths:  actions.Paths{Lock: filepath.Join(dir, "lock"), AuditDir: filepath.Join(dir, "audit"), Plans: filepath.Join(dir, "plans"), NoSyslog: true},
		Offers: h.offers, Rebuild: h.rebuild, Simulate: h.simulate, SimulatedOn: h.simulatedOn, Host: h.host, Now: time.Now,
	})
	t.Cleanup(s.Close)
	if err := s.EnableWrite(); err != nil {
		t.Fatal(err)
	}
	ds, err := r.Datasets(t.Context())
	if err != nil || len(ds) == 0 {
		t.Fatalf("datasets %v, %v", ds, err)
	}
	pn, err := plan.Builder{R: r}.SnapshotCreate(t.Context(), []string{ds[0].Name}, "demo", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pipeline().Run(t.Context(), pn); err != nil {
		t.Fatal(err)
	}
	if ids, err := r.Identify(t.Context(), []string{ds[0].Name + "@demo"}); err != nil || len(ids) != 1 {
		t.Fatalf("the snapshot on pve2: %v, %v", ids, err)
	}
	f, err := os.Open(filepath.Join(dir, "audit", audit.DefaultFile))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		var rec audit.Record
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil || rec.Host != "root@192.0.2.2" {
			t.Errorf("record %s: %v", sc.Text(), err)
		}
	}
}
