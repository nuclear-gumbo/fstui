// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_integration && !fstui_nowrite

package plan_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/btrfs/plan"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/testbtrfs"
)

type nolog struct{}

func (nolog) Record(execute.StepEvent) error { return nil }

func setup(t *testing.T) (plan.Builder, *mutate.Pipeline, btrfs.StatusReader) {
	t.Helper()
	tools, err := execute.Resolve(execute.Btrfs)
	if err != nil {
		t.Fatal(err)
	}
	mode := new(execute.Switch)
	mode.Set(execute.Write)
	st := btrfs.StatusReader{Run: execute.NewRunner(tools), Root: os.Geteuid() == 0, Loc: time.Local}
	b := plan.Builder{Read: btrfs.NewReader().Filesystems, Status: st, CheckMount: btrfs.CheckMount}
	return b, &mutate.Pipeline{Mode: mode, Mutator: execute.NewMutator(tools, mode, nolog{})}, st
}

func run(t *testing.T, b plan.Builder, pl *mutate.Pipeline, op mutate.Op, params map[string]string) {
	t.Helper()
	p, err := b.Build(t.Context(), op, params)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Blocked) > 0 {
		t.Fatalf("%s blocked: %v", op, p.Blocked)
	}
	rep, err := pl.Run(t.Context(), p)
	if err != nil || rep.Err != nil {
		t.Fatalf("%s: %v, %v", op, err, rep.Err)
	}
}

// waitFor polls until ok or 20 s.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("waited for %s", what)
}

// A scrub started through the pipeline runs in the background (the step
// returns), is cancelled, resumed, and finishes, finding no errors.
func TestIntegrationScrub(t *testing.T) {
	fs := testbtrfs.New(t, "raid1", 2)
	fs.Write("f", 200<<20)
	fs.Sync()
	// Slow enough to be caught running: 4 MiB/s on each device.
	for _, id := range []string{"1", "2"} {
		if err := os.WriteFile("/sys/fs/btrfs/"+fs.UUID()+"/devinfo/"+id+"/scrub_speed_max", []byte("4m"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b, pl, st := setup(t)
	params := map[string]string{plan.ParamUUID: fs.UUID()}
	state := func() btrfs.ScrubState {
		s, err := st.Scrub(t.Context(), fs.Mount)
		if err != nil {
			t.Fatal(err)
		}
		return s.State
	}
	start := time.Now()
	run(t, b, pl, mutate.BtrfsScrubStart, params)
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("starting took %v: the step waited for the scrub", took)
	}
	waitFor(t, "a running scrub", func() bool { return state() == btrfs.ScrubRunning })
	run(t, b, pl, mutate.BtrfsScrubCancel, params)
	waitFor(t, "an aborted scrub", func() bool { return state() == btrfs.ScrubAborted })
	for _, id := range []string{"1", "2"} {
		_ = os.WriteFile("/sys/fs/btrfs/"+fs.UUID()+"/devinfo/"+id+"/scrub_speed_max", []byte("0"), 0o600)
	}
	run(t, b, pl, mutate.BtrfsScrubResume, params)
	waitFor(t, "a finished scrub", func() bool { return state() == btrfs.ScrubFinished })
	s, _ := st.Scrub(t.Context(), fs.Mount)
	if s.Errors() != 0 || s.DataBytes == 0 {
		t.Errorf("%+v", s)
	}
}

// A balance of empty block groups runs and ends; one with a filter runs
// in the background and is paused, resumed and cancelled.
func TestIntegrationBalance(t *testing.T) {
	fs := testbtrfs.New(t, "raid1", 2)
	for i := range 6 {
		fs.Write("f"+string(rune('a'+i)), 64<<20)
	}
	fs.Sync()
	for i := range 5 {
		if err := os.Remove(fs.Path("f" + string(rune('a'+i)))); err != nil {
			t.Fatal(err)
		}
	}
	fs.Sync()
	b, pl, st := setup(t)
	params := map[string]string{plan.ParamUUID: fs.UUID(), plan.ParamData: "0", plan.ParamMetadata: "0"}
	run(t, b, pl, mutate.BtrfsBalanceStart, params)
	idle := func() bool {
		s, err := st.Balance(t.Context(), fs.Mount)
		return err == nil && !s.Running && !s.Paused
	}
	waitFor(t, "the balance to end", idle)
	params[plan.ParamData] = "100"
	run(t, b, pl, mutate.BtrfsBalanceStart, params)
	excl := func() string {
		b, _ := os.ReadFile("/sys/fs/btrfs/" + fs.UUID() + "/exclusive_operation")
		return strings.TrimSpace(string(b))
	}
	if excl() == "balance" {
		run(t, b, pl, mutate.BtrfsBalancePause, map[string]string{plan.ParamUUID: fs.UUID()})
		waitFor(t, "a paused balance", func() bool { return excl() == "balance paused" })
		run(t, b, pl, mutate.BtrfsBalanceResume, map[string]string{plan.ParamUUID: fs.UUID()})
		waitFor(t, "a running balance", func() bool { return excl() != "balance paused" })
		if excl() == "balance" {
			run(t, b, pl, mutate.BtrfsBalanceCancel, map[string]string{plan.ParamUUID: fs.UUID()})
		}
	} else {
		t.Log("the balance ended before it could be paused")
	}
	waitFor(t, "no balance", idle)
}
