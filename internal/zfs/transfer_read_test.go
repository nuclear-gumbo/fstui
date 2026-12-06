// SPDX-License-Identifier: GPL-3.0-or-later

package zfs

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/zfs/name"
)

// fakeSides answers both sides of a transfer from the recordings, with
// the target datasets given by their recording prefix.
type fakeSides struct {
	t         *testing.T
	targets   map[string]string // dataset: recording prefix
	available uint64
	feature   string
	estimate  uint64
	asked     []string
}

func (f *fakeSides) GUIDPoints(context.Context, string) ([]GUIDPoint, error) {
	return recordedSource(f.t), nil
}

func (f *fakeSides) Resume(_ context.Context, token string) (Resume, error) {
	f.asked = append(f.asked, "resume "+token[:4])
	for _, c := range []string{"cut-full", "cut-incr"} {
		if recordedTarget(f.t, c).ResumeToken == token {
			return ParseResume(receiveRecording(f.t, c+"-resumes.txt"))
		}
	}
	return Resume{}, errors.New("cannot resume send: unknown token")
}

func (f *fakeSides) EstimateSend(_ context.Context, s SendStep, _ SendOptions) (SendEstimate, error) {
	f.asked = append(f.asked, "estimate "+s.To)
	return SendEstimate{Total: f.estimate}, nil
}

func (f *fakeSides) Target(_ context.Context, ds string) (Target, error) {
	if p, ok := f.targets[ds]; ok {
		if p == "" {
			return Target{Name: ds, Exists: true}, nil
		}
		return recordedTarget(f.t, p), nil
	}
	return Target{Name: ds}, nil
}

func (f *fakeSides) Get(_ context.Context, names, props []string) (map[string]map[string]string, error) {
	f.asked = append(f.asked, "get "+props[0]+" "+names[0])
	v := strconv.FormatUint(f.available, 10)
	if strings.HasPrefix(props[0], "written@") {
		v = strings.TrimSpace(string(receiveRecording(f.t, "diverged-written-since.txt")))
	}
	return map[string]map[string]string{names[0]: {props[0]: v}}, nil
}

func (f *fakeSides) PoolProperties(_ context.Context, p name.Pool) (Pool, error) {
	return Pool{Name: p, Properties: Properties{"feature@extensible_dataset": {Text: termtext.New(f.feature)}}}, nil
}

func sides(t *testing.T) *fakeSides {
	t.Helper()
	feature := strings.TrimSpace(string(receiveRecording(t, "feature.txt")))
	return &fakeSides{t: t, targets: map[string]string{"fstuitest_recv/dst": ""}, available: 1 << 30, feature: feature, estimate: 1 << 20}
}

const recvSource = "fstuitest_recv/src"

func TestReadTransferNewDataset(t *testing.T) {
	f := sides(t)
	rep, err := ReadTransfer(t.Context(), f, f, recvSource, []string{recvSource + "@s1", recvSource + "@s2"}, "fstuitest_recv/dst/new", SendOptions{})
	if err != nil || len(rep.Blocked) != 0 || steps(rep.Transfer) != "full>s1 s1>s2" || rep.Total != 2<<20 || !rep.Resumable || rep.Available != 1<<30 {
		t.Fatalf("%+v, %v", rep, err)
	}
	if !strings.Contains(strings.Join(f.asked, ","), "get available fstuitest_recv/dst") {
		t.Errorf("free space of the parent not read: %v", f.asked)
	}
}

func TestReadTransferResumesWithItsOwnSize(t *testing.T) {
	f := sides(t)
	f.targets["fstuitest_recv/dst/cutincr"] = "cut-incr"
	rep, err := ReadTransfer(t.Context(), f, f, recvSource, []string{recvSource + "@s3"}, "fstuitest_recv/dst/cutincr", SendOptions{})
	r, _ := ParseResume(receiveRecording(t, "cut-incr-resumes.txt"))
	if err != nil || steps(rep.Transfer) != "resume>s3" || rep.Total != r.Size || strings.Contains(strings.Join(f.asked, ","), "written@") {
		t.Fatalf("%s, total %d, asked %v, %v", steps(rep.Transfer), rep.Total, f.asked, err)
	}
}

func TestReadTransferRefusesWhatCannotWork(t *testing.T) {
	f := sides(t)
	f.targets["fstuitest_recv/dst/diverged"] = "diverged"
	rep, _ := ReadTransfer(t.Context(), f, f, recvSource, []string{recvSource + "@s2"}, "fstuitest_recv/dst/diverged", SendOptions{})
	if len(rep.Blocked) != 1 || rep.RollbackTo == "" {
		t.Errorf("diverged: %+v", rep.Transfer)
	}
	f.available = 1 << 10
	rep, _ = ReadTransfer(t.Context(), f, f, recvSource, []string{recvSource + "@s1"}, "fstuitest_recv/dst/new", SendOptions{})
	if len(rep.Blocked) != 1 || !strings.Contains(rep.Blocked[0], "free") {
		t.Errorf("no room: %v", rep.Blocked)
	}
	rep, _ = ReadTransfer(t.Context(), f, f, recvSource, []string{recvSource + "@s1"}, "fstuitest_recv/none/new", SendOptions{})
	if len(rep.Blocked) != 1 || !strings.Contains(rep.Blocked[0], "does not exist") {
		t.Errorf("no parent: %v", rep.Blocked)
	}
	if _, err := ReadTransfer(t.Context(), f, f, recvSource, []string{"fstuitest_recv/other@s1"}, "fstuitest_recv/dst/new", SendOptions{}); err == nil {
		t.Error("a snapshot of another dataset accepted")
	}
	f.feature, f.available = "disabled", 1<<30
	rep, _ = ReadTransfer(t.Context(), f, f, recvSource, []string{recvSource + "@s1"}, "fstuitest_recv/dst/new", SendOptions{})
	if rep.Resumable || len(rep.Blocked) != 0 {
		t.Errorf("without the feature: resumable %v, blocked %v", rep.Resumable, rep.Blocked)
	}
}

func TestReceiveArgv(t *testing.T) {
	if got := ReceiveArgv("p/a", true).String(); got != "zfs receive -u -s -- p/a" {
		t.Errorf("%q", got)
	}
	if got := ReceiveArgv("p/a", false).String(); got != "zfs receive -u -- p/a" {
		t.Errorf("%q", got)
	}
}
