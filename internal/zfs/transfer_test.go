// SPDX-License-Identifier: GPL-3.0-or-later

package zfs

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// recordedSource is src's points in testdata/zfs/2.3.9/receive: s1, its
// bookmark b1, s2, s3.
func recordedSource(t *testing.T) []GUIDPoint {
	t.Helper()
	src, err := ParseGUIDPoints(receiveRecording(t, "source-points.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return src
}

// recordedTarget is a target as recorded under prefix ("full", "own"...).
func recordedTarget(t *testing.T, prefix string) Target {
	t.Helper()
	tg, err := ParseTarget(receiveRecording(t, prefix+"-target.txt"))
	if err != nil {
		t.Fatal(err)
	}
	// The script keeps no empty file: a target without snapshots has none.
	if _, err := os.Stat(filepath.Join("..", "..", "testdata", "zfs", "2.3.9", "receive", prefix+"-points.txt")); err != nil {
		return tg
	}
	if tg.Points, err = ParseGUIDPoints(receiveRecording(t, prefix+"-points.txt")); err != nil {
		t.Fatal(err)
	}
	return tg
}

func snaps(src []GUIDPoint, short ...string) []GUIDPoint {
	var out []GUIDPoint
	for _, p := range src {
		if !p.Bookmark && slices.Contains(short, p.Short()) {
			out = append(out, p)
		}
	}
	return out
}

func steps(tr Transfer) string {
	var s []string
	for _, st := range tr.Steps {
		switch {
		case st.Token != "":
			s = append(s, "resume>"+shortOf(st.To))
		case st.From == "":
			s = append(s, "full>"+shortOf(st.To))
		default:
			s = append(s, shortOf(st.From)+">"+shortOf(st.To))
		}
	}
	return strings.Join(s, " ")
}

func shortOf(n string) string { return GUIDPoint{Name: n}.Short() }

func TestPlanTransferIntoANewDataset(t *testing.T) {
	src := recordedSource(t)
	tr := PlanTransfer(TransferInput{Marked: snaps(src, "s3", "s1"), SourcePoints: src, Target: Target{Name: "pool/new"}})
	if steps(tr) != "full>s1 s1>s3" || len(tr.Blocked) != 0 {
		t.Errorf("%s, %v", steps(tr), tr.Blocked)
	}
	tr = PlanTransfer(TransferInput{Marked: snaps(src, "s1", "s2", "s3"), SourcePoints: src, Target: Target{Name: "pool/new"}, Options: SendOptions{Intermediates: true}})
	if steps(tr) != "full>s1 s1>s3" {
		t.Errorf("-I: %s", steps(tr))
	}
}

// The target has s1: s1 is skipped and the chain starts from it.
func TestPlanTransferContinuesFromTheCommonSnapshot(t *testing.T) {
	src := recordedSource(t)
	tr := PlanTransfer(TransferInput{Marked: snaps(src, "s1", "s2", "s3"), SourcePoints: src, Target: recordedTarget(t, "full")})
	if steps(tr) != "s1>s2 s2>s3" || shortOf(tr.CommonTarget) != "s1" || len(tr.Skipped) != 1 || len(tr.Blocked) != 0 {
		t.Errorf("%s, common %s, skipped %v, blocked %v", steps(tr), tr.CommonTarget, tr.Skipped, tr.Blocked)
	}
	tr = PlanTransfer(TransferInput{Marked: snaps(src, "s2"), SourcePoints: src, Target: recordedTarget(t, "incr")})
	if len(tr.Steps) != 0 || len(tr.Blocked) != 1 || !strings.Contains(tr.Blocked[0], "already has") {
		t.Errorf("nothing to send: %s, %v", steps(tr), tr.Blocked)
	}
}

// A snapshot the target took with no change in it does not stop the
// stream (ZFS accepts it, recorded) and is kept.
func TestPlanTransferKeepsTheTargetsOwnSnapshot(t *testing.T) {
	src := recordedSource(t)
	tr := PlanTransfer(TransferInput{Marked: snaps(src, "s2"), SourcePoints: src, Target: recordedTarget(t, "own")})
	if steps(tr) != "s1>s2" || len(tr.Kept) != 1 || shortOf(tr.Kept[0]) != "mine" || len(tr.Blocked) != 0 {
		t.Errorf("%s, kept %v, blocked %v", steps(tr), tr.Kept, tr.Blocked)
	}
}

// A target changed since the common snapshot, even with a snapshot of
// its own after the change, is refused as ZFS refuses it (recorded),
// and the rollback that would allow it names what it destroys.
func TestPlanTransferRefusesAChangedTarget(t *testing.T) {
	src := recordedSource(t)
	written, err := strconv.ParseUint(strings.TrimSpace(string(receiveRecording(t, "diverged-written-since.txt"))), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	tr := PlanTransfer(TransferInput{Marked: snaps(src, "s2"), SourcePoints: src, Target: recordedTarget(t, "diverged"), WrittenSince: written})
	if len(tr.Steps) != 0 || len(tr.Blocked) != 1 || shortOf(tr.RollbackTo) != "s1" || len(tr.Lost) != 1 || shortOf(tr.Lost[0]) != "mine" {
		t.Errorf("%s, blocked %v, rollback %q, lost %v", steps(tr), tr.Blocked, tr.RollbackTo, tr.Lost)
	}
}

func TestPlanTransferRefusesAnUnrelatedTarget(t *testing.T) {
	src := recordedSource(t)
	tr := PlanTransfer(TransferInput{Marked: snaps(src, "s1"), SourcePoints: src, Target: Target{Name: "pool/other", Exists: true}})
	if len(tr.Steps) != 0 || len(tr.Blocked) != 1 || !strings.Contains(tr.Blocked[0], "does not overwrite") {
		t.Errorf("%s, %v", steps(tr), tr.Blocked)
	}
}

// A receive cut off is resumed first, whether it was full or
// incremental, and what the resumed stream brings is not sent again.
func TestPlanTransferResumes(t *testing.T) {
	src := recordedSource(t)
	for _, c := range []struct{ prefix, resumes string }{{"cut-full", "cut-full-resumes.txt"}, {"cut-incr", "cut-incr-resumes.txt"}} {
		r, err := ParseResume(receiveRecording(t, c.resumes))
		if err != nil {
			t.Fatal(err)
		}
		tr := PlanTransfer(TransferInput{Marked: snaps(src, "s1", "s3"), SourcePoints: src, Target: recordedTarget(t, c.prefix), Resume: &r})
		if steps(tr) != "resume>s3" || tr.ResumeToken == "" || tr.Steps[0].Token != tr.ResumeToken || len(tr.Blocked) != 0 {
			t.Errorf("%s: %s, blocked %v", c.prefix, steps(tr), tr.Blocked)
		}
		// The incremental stream cut off started at s1: it is named, so
		// its hold is released once the resume is received.
		if want := map[string]string{"cut-full": "", "cut-incr": "fstuitest_recv/src@s1"}[c.prefix]; tr.Steps[0].From != want {
			t.Errorf("%s: resumed from %q, want %q", c.prefix, tr.Steps[0].From, want)
		}
	}
}

// A partial receive of something this source does not have, or one the
// source cannot read, is not resumed: aborting it is offered.
func TestPlanTransferAbortsAForeignPartialReceive(t *testing.T) {
	src := recordedSource(t)
	tg := recordedTarget(t, "cut-full")
	for _, in := range []TransferInput{
		{Resume: &Resume{ToName: "elsewhere@x", ToGUID: 42}},
		{ResumeErr: errors.New("cannot resume send: incremental source no longer exists")},
	} {
		in.Marked, in.SourcePoints, in.Target = snaps(src, "s1"), src, tg
		tr := PlanTransfer(in)
		if !tr.Abort || len(tr.Steps) != 0 || len(tr.Blocked) != 1 {
			t.Errorf("%+v", tr)
		}
	}
}

// The source kept only a bookmark of the snapshot the target has: the
// incremental stream starts from the bookmark.
func TestPlanTransferFromABookmark(t *testing.T) {
	var src []GUIDPoint
	for _, p := range recordedSource(t) {
		if p.Short() != "s1" || p.Bookmark {
			src = append(src, p)
		}
	}
	tr := PlanTransfer(TransferInput{Marked: snaps(src, "s3"), SourcePoints: src, Target: recordedTarget(t, "full")})
	if steps(tr) != "b1>s3" || !strings.Contains(tr.CommonSource, "#b1") {
		t.Errorf("%s, common %s", steps(tr), tr.CommonSource)
	}
}

func TestResumeStepArgv(t *testing.T) {
	a := SendStep{Token: "1-ab-cd-ef", To: "p/a@s3"}.Argv(SendOptions{Compressed: true, Raw: true}, false)
	if got := a.String(); got != "zfs send -t 1-ab-cd-ef" {
		t.Errorf("%q", got)
	}
}

// zfs send -t takes its options from the token, which the receiving
// host gives: with Raw chosen, a stream cut off that was not raw is not
// resumed (it would leave decrypted), and a token naming another
// dataset, even with a GUID of this one, is not trusted.
func TestPlanTransferTrustsNoForeignToken(t *testing.T) {
	src := recordedSource(t)
	r, err := ParseResume(receiveRecording(t, "cut-full-resumes.txt"))
	if err != nil || r.Raw {
		t.Fatalf("%+v, %v", r, err)
	}
	tg := recordedTarget(t, "cut-full")
	tr := PlanTransfer(TransferInput{Marked: snaps(src, "s3"), SourcePoints: src, Target: tg, Resume: &r, Options: SendOptions{Raw: true}})
	if !tr.Abort || len(tr.Steps) != 0 || !strings.Contains(tr.Blocked[0], "decrypted") {
		t.Errorf("not raw: %+v", tr)
	}
	r.ToName = "fstuitest_recv/other@s3"
	tr = PlanTransfer(TransferInput{Marked: snaps(src, "s3"), SourcePoints: src, Target: tg, Resume: &r})
	if !tr.Abort || len(tr.Steps) != 0 {
		t.Errorf("another name: %+v", tr)
	}
}

func TestParseResumeRaw(t *testing.T) {
	raw, err := ParseResume(receiveRecording(t, "raw-resumes.txt"))
	if err != nil || !raw.Raw {
		t.Errorf("raw: %+v, %v", raw, err)
	}
	plain, err := ParseResume(receiveRecording(t, "plain-resumes.txt"))
	if err != nil || plain.Raw || plain.ToGUID != raw.ToGUID {
		t.Errorf("plain: %+v, %v", plain, err)
	}
}
