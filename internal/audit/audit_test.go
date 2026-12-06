// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package audit

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

func open(t *testing.T) (*Log, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "fstui")
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.syslog = nil // keep test records out of the host's journal
	l.now = func() time.Time { return time.Date(2026, 11, 14, 12, 0, 0, 0, time.FixedZone("x", 3600)) }
	t.Cleanup(func() { _ = l.Close() })
	return l, filepath.Join(dir, DefaultFile)
}

func lines(t *testing.T, path string) []Record {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var out []Record
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		out = append(out, r)
	}
	return out
}

func TestRecordsAttemptAndResult(t *testing.T) {
	l, path := open(t)
	a := execute.Argv{Tool: execute.ZFS, Options: []string{"snapshot"}, Operands: []string{"tank/a@x"}}
	ev := execute.StepEvent{Mode: execute.Write, Plan: execute.PlanRef{ID: 255, Op: "snapshot-create"}, Step: 1, Phase: execute.Attempt, Argv: a}
	if err := l.Record(ev); err != nil {
		t.Fatal(err)
	}
	ev.Phase, ev.ExitCode, ev.Duration = execute.Outcome, 1, 1500*time.Millisecond
	ev.Stderr = termtext.New("cannot create snapshot \x1b[2J" + strings.Repeat("x", 5000))
	if err := l.Record(ev); err != nil {
		t.Fatal(err)
	}
	rs := lines(t, path)
	if len(rs) != 2 {
		t.Fatalf("%d records", len(rs))
	}
	at, res := rs[0], rs[1]
	if at.Time != "2026-11-14T11:00:00Z" || at.Phase != "attempt" || at.PlanID != "ff" || at.Op != "snapshot-create" ||
		at.Mode != "write" || strings.Join(at.Argv, " ") != "zfs snapshot -- tank/a@x" || at.ExitCode != nil {
		t.Errorf("attempt = %+v", at)
	}
	if res.ExitCode == nil || *res.ExitCode != 1 || *res.DurationMS != 1500 || len(res.Stderr) != maxStderr ||
		strings.ContainsRune(res.Stderr, 0x1b) {
		t.Errorf("result = %+v", res)
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v", fi.Mode())
	}
}

// A stream the user stopped is recorded as stopped, on its result only.
func TestRecordsAStoppedStream(t *testing.T) {
	l, path := open(t)
	a := execute.Argv{Tool: execute.ZFS, Options: []string{"receive", "-u", "-s"}, Operands: []string{"tank/b"}}
	ev := execute.StepEvent{Mode: execute.Write, Plan: execute.PlanRef{ID: 1, Op: "transfer"}, Step: 3, Phase: execute.Attempt, Argv: a, Stopped: true}
	if err := l.Record(ev); err != nil {
		t.Fatal(err)
	}
	ev.Phase, ev.ExitCode = execute.Outcome, 1
	if err := l.Record(ev); err != nil {
		t.Fatal(err)
	}
	rs := lines(t, path)
	if len(rs) != 2 || rs[0].Stopped || !rs[1].Stopped {
		t.Errorf("records %+v", rs)
	}
}

func TestRefusesAfterAFailedWrite(t *testing.T) {
	l, _ := open(t)
	_ = l.file.Close() // every write now fails
	ev := execute.StepEvent{Mode: execute.Write, Step: 1, Phase: execute.Attempt}
	if err := l.Record(ev); err == nil {
		t.Fatal("Record on a closed file succeeded")
	}
	l.file, _ = os.CreateTemp(t.TempDir(), "x") // even a working file again
	if err := l.Record(ev); err == nil {
		t.Fatal("Record after a failure succeeded")
	}
}

func TestOpenRefusesUnsafePlaces(t *testing.T) {
	dir := t.TempDir()
	wide := filepath.Join(dir, "wide")
	if err := os.Mkdir(wide, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(wide, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(wide); !errors.Is(err, ErrUnsafe) {
		t.Errorf("world-writable dir: %v", err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Mkdir(link, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(link, DefaultFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(link); err == nil {
		t.Error("audit.log as a symlink was accepted")
	}
}

// A step on another host is recorded with the host, and the same line
// goes to the copy (that host's syslog); a failing copy loses nothing.
func TestRecordsHostAndCopies(t *testing.T) {
	l, path := open(t)
	var copied []string
	l.CopyTo(func(line string) error {
		copied = append(copied, line)
		return errors.New("the host's logger failed")
	})
	ev := execute.StepEvent{Host: "root@pve1", Mode: execute.Write, Plan: execute.PlanRef{ID: 1, Op: "snapshot-create"}, Step: 1, Phase: execute.Attempt, Argv: execute.Argv{Tool: execute.ZFS}}
	if err := l.Record(ev); err != nil {
		t.Fatal(err)
	}
	rs := lines(t, path)
	if len(rs) != 1 || rs[0].Host != "root@pve1" {
		t.Fatalf("records %+v", rs)
	}
	b, _ := os.ReadFile(path)
	if len(copied) != 1 || copied[0]+"\n" != string(b) {
		t.Errorf("copied %q, file %q", copied, b)
	}
}

// A FIFO where the log should be is refused at once, not waited on, and
// a log directory that is a link is refused.
func TestOpenRefusesFIFOAndLinkedDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "fstui")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, DefaultFile), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		l, err := Open(dir)
		if err == nil {
			_ = l.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a FIFO was taken for the log")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Open waited on a FIFO")
	}
	link := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	if l, err := Open(link); err == nil {
		_ = l.Close()
		t.Error("a linked log directory was used")
	}
}
