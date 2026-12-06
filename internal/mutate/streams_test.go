// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package mutate

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/execute"
)

// stepRecorder keeps each record's step number and phase.
type stepRecorder struct{ steps []string }

func (r *stepRecorder) Record(e execute.StepEvent) error {
	r.steps = append(r.steps, strconv.Itoa(e.Step)+string(e.Phase[0])+e.Argv.Options[0])
	return nil
}

// simulated is a pipeline whose zfs runs nothing: send prints the stream
// "data", receive fails when its operand says so.
func simulated(rec execute.Recorder) *Pipeline {
	sw := new(execute.Switch)
	sw.Set(execute.Write)
	m := execute.NewSimulatedMutator(sw, rec, func(a execute.Argv, stdin []byte) (execute.Result, error) {
		if a.Options[0] == "send" {
			return execute.Result{Stdout: []byte("data")}, nil
		}
		if a.Options[0] == "receive" && string(stdin) != "data" {
			return execute.Result{ExitCode: 1}, errors.New("no stream")
		}
		if len(a.Operands) > 0 && a.Operands[0] == "pool/broken" {
			return execute.Result{ExitCode: 1}, errors.New("cannot receive")
		}
		return execute.Result{}, nil
	})
	return &Pipeline{Mode: sw, Mutator: m}
}

func zfsArgv(op string, operands ...string) execute.Argv {
	return execute.Argv{Tool: execute.ZFS, Options: []string{op}, Operands: operands}
}

func transferPlan(targets ...string) *Plan {
	p := &Plan{Op: Transfer, Steps: []execute.Argv{zfsArgv("hold", "fstui-send", "pool/a@1")}, After: []execute.Argv{zfsArgv("release", "fstui-send", "pool/a@1")}, Progress: new(Progress)}
	for _, t := range targets {
		p.Streams = append(p.Streams, Stream{Send: zfsArgv("send", "pool/a@1"), Receive: zfsArgv("receive", t)})
	}
	return p
}

// The holds, every stream's two sides, then the release, each recorded
// before and after it ran.
func TestRunStreams(t *testing.T) {
	rec := new(stepRecorder)
	p := transferPlan("pool/b", "pool/c")
	rep, err := simulated(rec).Run(context.Background(), p)
	if err != nil || len(rep.Ran) != 6 || len(rep.NotRun) != 0 {
		t.Fatalf("%+v, %v", rep, err)
	}
	if got := strings.Join(rec.steps, " "); got != "1ahold 1rhold 2asend 3areceive 2rsend 3rreceive 4asend 5areceive 4rsend 5rreceive 6arelease 6rrelease" {
		t.Errorf("audit %s", got)
	}
	if p.Progress.Stream.Load() != 1 || p.Progress.Done.Load() != 8 {
		t.Errorf("progress stream %d, done %d", p.Progress.Stream.Load(), p.Progress.Done.Load())
	}
}

// A stream that fails stops the plan there: the later streams and the
// release do not run, so the holds keep what a resume needs.
func TestRunStreamFails(t *testing.T) {
	rec := new(stepRecorder)
	rep, err := simulated(rec).Run(context.Background(), transferPlan("pool/broken", "pool/c"))
	if err == nil || rep.Failed == nil || len(rep.NotRun) != 3 {
		t.Fatalf("%+v, %v", rep, err)
	}
	if strings.Contains(strings.Join(rec.steps, " "), "release") {
		t.Errorf("released after a failure: %v", rec.steps)
	}
}

// A dry run records everything and runs nothing.
func TestRunStreamsDry(t *testing.T) {
	pl, rec := pipeline(execute.DryRun)
	rep, err := pl.Run(context.Background(), transferPlan("pool/b"))
	if err != nil || !rep.DryRun || rec.n != 8 {
		t.Fatalf("%+v, %v, %d records", rep, err, rec.n)
	}
}

// Every stream's tools are checked before the first step.
func TestRunStreamsNeedTheirTools(t *testing.T) {
	pl, _ := pipeline(execute.Write)
	p := &Plan{Op: Transfer, Streams: []Stream{{Send: zfsArgv("send"), Receive: zfsArgv("receive")}}}
	if err := pl.Confirmable(p); err == nil || !strings.Contains(err.Error(), "needs zfs") {
		t.Errorf("%v", err)
	}
}
