// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo

package demo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"sync"
	"testing/fstest"
	"time"

	"github.com/nuclear-gumbo/fstui"
	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/recordings"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// The demo's Btrfs machine: four recorded filesystems (Linux 6.12, btrfs-progs 6.14,
// scripts/capture-btrfs.sh), named as on a small server, with
// subvolumes, device sizes and a scrub history made up around them.
// Scrubs and balances started in the demo run for a while and end.

const btrfsRoot = "testdata/btrfs/6.14"

// btrfsFS is one demo filesystem: the recording, its name, where it is
// mounted, and its devices' nodes in place of the recording's loops.
type btrfsFS struct {
	scenario, label, mount string
	nodes                  []string
}

var btrfsFilesystems = []btrfsFS{
	{"raid1", "home", "/home", []string{"sdb", "sdc"}},
	{"degraded", "photos", "/srv/photos", []string{"sdd", "sde"}},
	{"raid5meta", "bulk", "/srv/bulk", []string{"sdf", "sdg", "sdh"}},
	{"single", "system", "/", []string{"nvme0n1p2"}},
}

// Scrub and balance lengths in the demo: long enough to watch.
const (
	demoScrub       = 90 * time.Second
	demoBalanceTime = 40 * time.Second
)

// Btrfs is the demo's Btrfs filesystems and what was done to them.
type Btrfs struct {
	now func() time.Time
	mu  sync.Mutex
	// by mount point
	scrubs   map[string]btrfs.ScrubStatus
	balances map[string]*demoBalance
}

type demoBalance struct {
	started time.Time
	paused  bool
	done    time.Duration // run before the last pause
}

// NewBtrfs starts the demo's Btrfs machine.
func NewBtrfs(now func() time.Time) *Btrfs {
	t := now()
	day := 24 * time.Hour
	return &Btrfs{
		now: now,
		scrubs: map[string]btrfs.ScrubStatus{
			"/home":       {State: btrfs.ScrubFinished, Started: t.Add(-3*day - 2*time.Hour), Duration: 72 * time.Minute, DataBytes: 412 << 30},
			"/srv/photos": {State: btrfs.ScrubFinished, Started: t.Add(-12 * day), Duration: 3 * time.Hour, DataBytes: 1200 << 30, CsumErrors: 2, Corrected: 2},
			"/srv/bulk":   {State: btrfs.ScrubFinished, Started: t.Add(-41 * day), Duration: 9 * time.Hour, DataBytes: 3 << 40},
			"/":           {},
		},
		balances: map[string]*demoBalance{},
	}
}

func (f btrfsFS) node(loop string, loops []string) string {
	if i := slices.Index(loops, loop); i >= 0 && i < len(f.nodes) {
		return f.nodes[i]
	}
	return loop
}

// Reader reads the demo's filesystems as the real reader reads a
// machine's.
func (b *Btrfs) Reader() *btrfs.Reader {
	return &btrfs.Reader{
		Load:      func(context.Context) (fs.FS, error) { return b.sys() },
		Mountinfo: b.mountinfo,
		List:      b.subvolumes,
		Devices:   b.devices,
	}
}

func recorded(scenario, name string) (string, error) {
	files, err := recordings.Scenario(fstui.Recorded, path.Join(btrfsRoot, scenario))
	if err != nil {
		return "", err
	}
	data, ok := files[name]
	if !ok {
		return "", fmt.Errorf("demo Btrfs: %s has no %s", scenario, name)
	}
	return string(data), nil
}

// loops are a recording's device nodes, in the order it listed them.
func loops(scenario string) ([]string, error) {
	text, err := recorded(scenario, "sysfs-devices.txt")
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
		if n, _, ok := strings.Cut(l, " "); ok {
			out = append(out, n)
		}
	}
	return out, err
}

// sys is /sys/fs/btrfs: the recordings, renamed, with the operation
// each runs now.
func (b *Btrfs) sys() (fs.FS, error) {
	m := fstest.MapFS{"features/raid1c34": &fstest.MapFile{Data: []byte("0\n")}}
	for _, f := range btrfsFilesystems {
		uuid, err := recorded(f.scenario, "uuid.txt")
		if err != nil {
			return nil, err
		}
		uuid = strings.TrimSpace(uuid)
		files, err := recordings.Scenario(fstui.Recorded, path.Join(btrfsRoot, f.scenario))
		if err != nil {
			return nil, fmt.Errorf("demo Btrfs %s: %w", f.label, err)
		}
		for name, data := range files {
			if rel, ok := strings.CutPrefix(name, "sysfs/"); ok {
				m[uuid+"/"+rel] = &fstest.MapFile{Data: data}
			}
		}
		m[uuid+"/label"] = &fstest.MapFile{Data: []byte(f.label + "\n")}
		m[uuid+"/exclusive_operation"] = &fstest.MapFile{Data: []byte(b.exclusive(f.mount) + "\n")}
		ls, err := loops(f.scenario)
		if err != nil {
			return nil, err
		}
		for _, l := range ls {
			m[uuid+"/devices/"+f.node(l, ls)] = &fstest.MapFile{Mode: fs.ModeSymlink}
		}
	}
	return m, nil
}

func (b *Btrfs) mountinfo() ([]byte, error) {
	var out strings.Builder
	for _, f := range btrfsFilesystems {
		text, err := recorded(f.scenario, "mountinfo.txt")
		if err != nil {
			return nil, err
		}
		ls, err := loops(f.scenario)
		if err != nil {
			return nil, err
		}
		text = strings.ReplaceAll(text, " MNT ", " "+f.mount+" ")
		for _, l := range ls {
			text = strings.ReplaceAll(text, "/dev/"+l+" ", "/dev/"+f.node(l, ls)+" ")
		}
		out.WriteString(text)
	}
	return []byte(out.String()), nil
}

func (b *Btrfs) fsAt(mount string) (btrfsFS, bool) {
	i := slices.IndexFunc(btrfsFilesystems, func(f btrfsFS) bool { return f.mount == mount })
	if i < 0 {
		return btrfsFS{}, false
	}
	return btrfsFilesystems[i], true
}

// subvolumes are made up: a home per user with a snapshot each, the
// years of photos, a snapshot of the system before an upgrade.
func (b *Btrfs) subvolumes(_, mount, _ string) ([]btrfs.Subvolume, error) {
	f, ok := b.fsAt(mount)
	if !ok {
		return nil, btrfs.ErrNotMounted
	}
	t, day := b.now(), 24*time.Hour
	type sv struct {
		path, of string
		age      time.Duration
	}
	date := func(age time.Duration) string { return t.Add(-age).Format("2006-01-02") }
	var list []sv
	switch f.label {
	case "home":
		list = []sv{
			{"alice", "", 400 * day},
			{"bob", "", 380 * day},
			{".snapshots/alice/" + date(6*day), "alice", 6 * day},
			{".snapshots/alice/" + date(day), "alice", day},
			{".snapshots/bob/" + date(day), "bob", day},
		}
	case "photos":
		list = []sv{{"2025", "", 340 * day}, {"2026", "", 6 * day}, {"2026-before-import", "2026", 2 * day}}
	case "bulk":
		list = []sv{{"media", "", 200 * day}, {"backups", "", 200 * day}}
	case "system":
		list = []sv{{"@", "", 500 * day}, {"@var", "", 500 * day}, {"@-before-upgrade", "@", 9 * day}}
	}
	fsIndex := slices.IndexFunc(btrfsFilesystems, func(x btrfsFS) bool { return x.label == f.label })
	uuid := func(path string) string {
		i := slices.IndexFunc(list, func(s sv) bool { return s.path == path })
		return fmt.Sprintf("00000000-0000-4000-8000-%06x%06x", fsIndex, i)
	}
	out := make([]btrfs.Subvolume, len(list))
	for i, s := range list {
		out[i] = btrfs.Subvolume{
			ID: uint64(256 + i), Path: termtext.New(s.path), UUID: uuid(s.path), Created: t.Add(-s.age),
		}
		if s.of != "" {
			out[i].ParentUUID, out[i].ReadOnly = uuid(s.of), true
		}
	}
	return out, nil
}

// devices are 4 TB disks (the system's a 512 GB SSD), a tenth used.
func (b *Btrfs) devices(_, mount string, ids []uint64) (map[uint64]btrfs.DevInfo, error) {
	f, ok := b.fsAt(mount)
	if !ok {
		return nil, btrfs.ErrNotMounted
	}
	size := uint64(4000787030016)
	if f.label == "system" {
		size = 512110190592
	}
	out := map[uint64]btrfs.DevInfo{}
	for _, id := range ids {
		node := "/dev/" + f.nodes[len(f.nodes)-1]
		for i, n := range f.nodes {
			if uint64(i+1) == id {
				node = "/dev/" + n
			}
		}
		if f.label == "photos" && id == 2 {
			node = "" // missing: the kernel knows its size, not its node
		}
		out[id] = btrfs.DevInfo{Size: size, Allocated: size / 10 * uint64(1+id%3), Path: node}
	}
	return out, nil
}

// exclusive is the operation running on the filesystem at mount.
func (b *Btrfs) exclusive(mount string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	bal := b.balances[mount]
	switch {
	case bal == nil:
		return "none"
	case bal.paused:
		return "balance paused"
	case bal.done+b.now().Sub(bal.started) >= demoBalanceTime:
		delete(b.balances, mount)
		return "none"
	}
	return "balance"
}

// Scrub is btrfs scrub status of the filesystem at mount.
func (b *Btrfs) Scrub(_ context.Context, mount string) (btrfs.ScrubStatus, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s, ok := b.scrubs[mount]
	if !ok {
		return btrfs.ScrubStatus{}, btrfs.ErrNotMounted
	}
	if s.State == btrfs.ScrubRunning {
		s.Duration = b.now().Sub(s.Started)
		s.DataBytes = uint64(s.Duration.Seconds()) * 400 << 20
		if s.Duration >= demoScrub {
			s.State, s.Duration = btrfs.ScrubFinished, demoScrub
			b.scrubs[mount] = s
		}
	}
	return s, nil
}

// Balance is btrfs balance status of the filesystem at mount.
func (b *Btrfs) Balance(_ context.Context, mount string) (btrfs.BalanceStatus, error) {
	excl := b.exclusive(mount)
	b.mu.Lock()
	defer b.mu.Unlock()
	bal := b.balances[mount]
	if bal == nil || excl == "none" {
		return btrfs.BalanceStatus{}, nil
	}
	ran := bal.done
	if !bal.paused {
		ran += b.now().Sub(bal.started)
	}
	total := uint64(12)
	done := min(uint64(float64(total)*ran.Seconds()/demoBalanceTime.Seconds()), total)
	return btrfs.BalanceStatus{Running: !bal.paused, Paused: bal.paused, Done: done, Total: total, Considered: done, Left: int(100 - 100*done/total)}, nil
}

// ErrDemoBtrfs is a btrfs command the demo does not carry out.
var ErrDemoBtrfs = errors.New("the demo does not run this btrfs command")

// Apply carries out a btrfs scrub or balance command on the demo's
// filesystems, as btrfs would, refusing what it would refuse.
func (b *Btrfs) Apply(a execute.Argv) (execute.Result, error) {
	if len(a.Operands) != 1 || len(a.Options) < 2 {
		return execute.Result{ExitCode: 1}, ErrDemoBtrfs
	}
	target := a.Operands[0]
	mount := target
	if strings.HasPrefix(target, "/dev/") { // a scrub of one device
		for _, f := range btrfsFilesystems {
			if slices.Contains(f.nodes, strings.TrimPrefix(target, "/dev/")) {
				mount = f.mount
			}
		}
	}
	if _, ok := b.fsAt(mount); !ok {
		return execute.Result{ExitCode: 1}, fmt.Errorf("ERROR: not a btrfs filesystem: %s", target)
	}
	if a.Options[0] == "scrub" {
		return b.applyScrub(a, mount, a.Options[1])
	}
	return b.applyBalance(a, mount, a.Options[1])
}

// refuse is btrfs failing with msg.
func refuse(a execute.Argv, msg string) (execute.Result, error) {
	return execute.Result{ExitCode: 2, Stderr: termtext.New(msg)}, &execute.CommandError{Argv: a, ExitCode: 2, Stderr: termtext.New(msg)}
}

func (b *Btrfs) applyScrub(a execute.Argv, mount, sub string) (execute.Result, error) {
	cur, _ := b.Scrub(context.Background(), mount)
	b.mu.Lock()
	defer b.mu.Unlock()
	switch sub {
	case "start":
		if cur.State == btrfs.ScrubRunning {
			return refuse(a, "ERROR: scrub is already running")
		}
		b.scrubs[mount] = btrfs.ScrubStatus{State: btrfs.ScrubRunning, Started: b.now()}
	case "resume":
		if cur.State != btrfs.ScrubAborted && cur.State != btrfs.ScrubInterrupted {
			return refuse(a, "ERROR: scrub is not resumable")
		}
		cur.State, cur.Started, cur.Resumed = btrfs.ScrubRunning, b.now().Add(-cur.Duration), true
		b.scrubs[mount] = cur
	case "cancel":
		if cur.State != btrfs.ScrubRunning {
			return refuse(a, "ERROR: scrub cancel failed on "+mount+": not running")
		}
		cur.State = btrfs.ScrubAborted
		b.scrubs[mount] = cur
	default:
		return execute.Result{ExitCode: 1}, ErrDemoBtrfs
	}
	return execute.Result{}, nil
}

func (b *Btrfs) applyBalance(a execute.Argv, mount, sub string) (execute.Result, error) {
	excl := b.exclusive(mount)
	b.mu.Lock()
	defer b.mu.Unlock()
	bal, now := b.balances[mount], b.now()
	notRunning := "ERROR: balance " + sub + " on '" + mount + "' failed: Not in progress"
	switch sub {
	case "start":
		if excl != "none" {
			return refuse(a, "ERROR: unable to start balance, another exclusive operation '"+excl+"' in progress")
		}
		b.balances[mount] = &demoBalance{started: now}
	case "pause":
		if bal == nil || bal.paused {
			return refuse(a, notRunning)
		}
		bal.done += now.Sub(bal.started)
		bal.paused = true
	case "resume":
		if bal == nil || !bal.paused {
			return refuse(a, notRunning)
		}
		bal.paused, bal.started = false, now
	case "cancel":
		if bal == nil {
			return refuse(a, notRunning)
		}
		delete(b.balances, mount)
	default:
		return execute.Result{ExitCode: 1}, ErrDemoBtrfs
	}
	return execute.Result{}, nil
}
