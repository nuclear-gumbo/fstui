// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo

// Package demo is fstui's demo backend: it answers the zfs and zpool
// commands fstui runs from output recorded on OpenZFS 2.3.9, and makes up
// I/O and ARC activity around it, so fstui can be tried in a container or
// anywhere without ZFS. It never starts a process. Only the demo build
// (tag fstui_demo) compiles it.
package demo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nuclear-gumbo/fstui"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
)

// pools maps each recorded scenario to the name its pool has in the demo.
// The recordings use fstuitest_ names on sparse files; the demo shows
// names and devices as they might look on a real machine.
var pools = []struct{ dir, recorded, name string }{
	{"healthy", "fstuitest_g_healthy", "tank"},
	{"degraded", "fstuitest_g_degraded", "backup"},
	{"resilver-in-progress", "fstuitest_g_resilver", "archive"},
	{"scrub-in-progress", "fstuitest_g_scrub", "media"},
	{"roles", "fstuitest_g_roles", "fast"},
	{"checkpoint", "fstuitest_g_ckpt", "vault"},
	{"checksum-repaired", "fstuitest_g_cksum", "scratch"},
}

// devicePrefixes are the file names some recordings used for their
// devices instead of the pool name.
var devicePrefixes = map[string]string{
	"fstuitest_g_ck": "scratch", "fstuitest_g_deg": "backup", "fstuitest_g_rs": "archive", "fstuitest_g_sc": "media",
	"fstuitest_ev": "tank",
}

// eventsPool is the pool of the recorded events (faults induced on a
// test mirror), shown as tank.
const eventsPool = "fstuitest_ev"

var (
	mountRE  = regexp.MustCompile(`/var/tmp/fstui-test/mnt/`)
	deviceRE = regexp.MustCompile(`/var/tmp/fstui-test/(fstuitest_[a-z_]+?)-([a-z0-9]+)\.img`)
)

// rename turns recorded names into the demo's.
func rename(b []byte) []byte {
	b = mountRE.ReplaceAll(b, []byte("/"))
	b = deviceRE.ReplaceAllFunc(b, func(m []byte) []byte {
		sub := deviceRE.FindSubmatch(m)
		return fmt.Appendf(nil, "/dev/disk/by-id/ata-DEMO_%s_%s", strings.ToUpper(demoName(string(sub[1]))), strings.ToUpper(string(sub[2])))
	})
	for _, p := range pools {
		b = bytes.ReplaceAll(b, []byte(p.recorded), []byte(p.name))
	}
	return bytes.ReplaceAll(b, []byte(eventsPool), []byte("tank"))
}

func demoName(recorded string) string {
	if n, ok := devicePrefixes[recorded]; ok {
		return n
	}
	for _, p := range pools {
		if p.recorded == recorded {
			return p.name
		}
	}
	return recorded
}

// Commands answers zfs and zpool commands from the recordings. It
// implements zfs.Commands.
type Commands struct {
	mu    sync.Mutex
	cache map[string][]byte
	io    *ioModel
	st    *state // datasets, snapshots and bookmarks, loaded on first use
	// poolSt holds the demo's changes to pools (scrubs, cleared errors).
	poolSt map[string]*poolState
	arc    *ARC       // the model the ARC view reads (UseARC)
	sched  *Schedules // the demo's systemd, for list-timers (UseSchedules)
	// filesRoot holds the files of the demo's filesystems (UseFiles).
	filesRoot string
	// made are pools created or imported in the demo, in order; away the
	// exported ones, whose datasets wait in stashed.
	made        []string
	away        map[string]bool
	stashed     map[string]map[string]*entry
	oldImported bool // demoImportable's pool was imported
	// tune is each pool's replay of recorded kstats; tuneLast the pool
	// sampled last, whose phase the global kstats follow.
	tune     map[string]*tuneReplay
	tuneLast string
	files    arcFiles // ARC limits and the modprobe file
	clock    func() time.Time
}

// UseSchedules makes the demo answer systemctl list-timers from s, its
// own systemd, so the Pools view and the Schedules tab agree.
func (c *Commands) UseSchedules(s *Schedules) { c.sched = s }

// UseFiles gives the demo the folder its file recovery reads, as its
// filesystems' files (MakeFiles).
func (c *Commands) UseFiles(root string) { c.filesRoot = root }

// FilesRoot is the folder UseFiles gave; "" for none.
func (c *Commands) FilesRoot() string { return c.filesRoot }

// New returns the demo's commands.
func New() *Commands { return &Commands{cache: map[string][]byte{}} }

var _ zfs.Commands = (*Commands)(nil)

// file returns a recorded file of a scenario, renamed.
func (c *Commands) file(dir, name string) ([]byte, error) {
	p := path.Join(fstui.RecordedRoot, dir, name)
	c.mu.Lock()
	defer c.mu.Unlock()
	if b, ok := c.cache[p]; ok {
		return b, nil
	}
	b, err := fs.ReadFile(fstui.Recorded, p)
	if err != nil {
		return nil, fmt.Errorf("demo recording %s: %w", p, err)
	}
	b = rename(b)
	if strings.HasSuffix(name, ".json") && name != "zfs-version.json" {
		if b, err = scaleJSON(b); err != nil {
			return nil, err
		}
	}
	c.cache[p] = b
	return b, nil
}

// errNoRecording is returned for a command the demo cannot answer; the
// view shows it like any failed read.
var errNoRecording = errors.New("the demo has no recording for this command")

// Read implements zfs.Commands.
func (c *Commands) Read(_ context.Context, a execute.Argv) (execute.Result, error) {
	out, err := c.answer(a)
	var partial *partialError
	if errors.As(err, &partial) {
		stderr := termtext.New(partial.stderr)
		return execute.Result{Stdout: partial.out, ExitCode: 1, Stderr: stderr}, &execute.CommandError{Argv: a, ExitCode: 1, Stderr: stderr}
	}
	if err != nil {
		return execute.Result{ExitCode: 1, Stderr: termtext.New(err.Error())},
			&execute.CommandError{Argv: a, ExitCode: 1, Stderr: termtext.New(err.Error())}
	}
	return execute.Result{Stdout: out}, nil
}

func (c *Commands) answer(a execute.Argv) ([]byte, error) {
	if out, ok, err := c.textAnswer(a); ok {
		return out, err
	}
	if out, ok := c.diskAnswer(a); ok {
		return out, nil
	}
	cmd := string(a.Tool) + " " + strings.Join(a.Options, " ")
	switch {
	case cmd == "zfs version -j":
		return c.file("", "zfs-version.json")
	case cmd == "zfs version":
		return c.file("", "zfs-version.txt")
	case cmd == "zpool list -j --json-int":
		return c.pools("zpool-list.json", a.Operands)
	case cmd == "zpool status -j --json-int", cmd == "zpool status -j --json-int -i -t":
		return c.pools("zpool-status.json", a.Operands)
	case cmd == "zpool get -j -p all":
		return c.pools("zpool-get-p.json", a.Operands)
	case cmd == "zfs allow" && len(a.Operands) == 1:
		return c.allow(a.Operands[0])
	case cmd == "systemctl list-timers --all --output=json --no-pager" && c.sched != nil:
		// The Pools view's scrub schedules come from the demo's own
		// systemd, the one the Schedules tab changes.
		res, err := c.sched.Read(context.Background(), a)
		return res.Stdout, err
	case cmd == "zpool events -H -v":
		return c.file("events", "induced-v.txt")
	case cmd == "zpool events -H":
		return c.file("events", "induced-h.txt")
	case cmd == "zpool history -i" && len(a.Operands) == 1:
		for _, p := range pools {
			if p.name == a.Operands[0] {
				return c.file(p.dir, "zpool-history.txt")
			}
		}
		if slices.Contains(c.poolNames(), a.Operands[0]) {
			return []byte("History for '" + a.Operands[0] + "':\n"), nil // made in the demo
		}
	case cmd == "zfs get -j -p all" && len(a.Operands) == 1:
		return c.datasets("zfs get", func(name, _ string) bool { return name == a.Operands[0] })
	case strings.HasPrefix(cmd, "zfs list -j --json-int "):
		return c.list(a)
	case cmd == "zfs diff -H -F -t" && len(a.Operands) >= 1:
		return c.diff(a.Operands[0])
	}
	return nil, fmt.Errorf("%w: %s", errNoRecording, a)
}

// pools answers one zpool JSON command for the pools named in operands,
// or all of them: recorded, made in the demo, less the exported.
func (c *Commands) pools(file string, operands []string) ([]byte, error) {
	merged := map[string]json.RawMessage{}
	var head json.RawMessage
	for _, name := range c.poolNames() {
		if len(operands) > 0 && !slices.Contains(operands, name) {
			continue
		}
		h, v, err := c.poolDoc(file, name)
		if err != nil {
			return nil, err
		}
		head, merged[name] = h, v
	}
	if head == nil {
		return nil, fmt.Errorf("%w: no pool %s", errNoRecording, strings.Join(operands, ", "))
	}
	return envelope(head, "pools", merged)
}

// poolNames are the demo's imported pools, recorded ones first.
func (c *Commands) poolNames() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, p := range pools {
		if !c.away[p.name] {
			out = append(out, p.name)
		}
	}
	for _, n := range c.made {
		if !c.away[n] {
			out = append(out, n)
		}
	}
	return out
}

// poolDoc is one pool's entry of a recorded zpool JSON file, with the
// demo's changes; a pool the demo made is modelled on template.
func (c *Commands) poolDoc(file, name string) (json.RawMessage, json.RawMessage, error) {
	dir, key := "", name
	for _, p := range pools {
		if p.name == name {
			dir = p.dir
		}
	}
	if dir == "" {
		dir, key = "healthy", template
	}
	b, err := c.file(dir, file)
	if err != nil {
		return nil, nil, err
	}
	var doc struct {
		Head  json.RawMessage            `json:"output_version"`
		Pools map[string]json.RawMessage `json:"pools"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, nil, fmt.Errorf("demo recording %s/%s: %w", dir, file, err)
	}
	v := doc.Pools[key]
	if file == "zpool-status.json" {
		c.mu.Lock()
		v, err = c.patchStatus(name, v)
		c.mu.Unlock()
	} else {
		v, err = c.patchProps(name, v)
	}
	return doc.Head, v, err
}

// patchProps gives zpool list and get the size, name and read-only state
// that the demo's changes to a pool imply.
func (c *Commands) patchProps(name string, raw json.RawMessage) (json.RawMessage, error) {
	c.mu.Lock()
	ps := c.poolSt[name]
	changed := ps != nil && (len(ps.edits) > 0 || ps.readonly)
	c.mu.Unlock()
	if !changed {
		return raw, nil
	}
	st, err := c.currentStatus(name)
	if err != nil {
		return nil, err
	}
	p, err := decode(raw)
	if err != nil {
		return nil, err
	}
	p["name"], p["pool_guid"] = name, st["pool_guid"]
	props := kids(p, "properties")
	set := func(k string, v any) {
		if e, ok := props[k].(node); ok {
			e["value"] = v
		}
	}
	size := dataSize(st)
	alloc, _ := num(kids(props, "allocated")["value"])
	alloc = min(alloc, size)
	set("size", size)
	set("free", size-alloc)
	set("allocated", alloc)
	if size > 0 {
		set("capacity", alloc*100/size)
	}
	set("health", st["state"])
	set("guid", st["pool_guid"])
	set("name", name)
	if ps.readonly {
		set("readonly", "on")
	}
	out, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("demo pool %s: %w", name, err)
	}
	return out, nil
}

// envelope writes an OpenZFS JSON document: output_version first, as zfs
// prints it and fstui reads it, then field.
func envelope(head any, field string, v any) ([]byte, error) {
	h, err := marshal(head)
	if err != nil {
		return nil, err
	}
	body, err := marshal(v)
	if err != nil {
		return nil, err
	}
	key, _ := json.Marshal(field) //nolint:errchkjson // a string always marshals
	return slices.Concat([]byte(`{"output_version":`), h, []byte(","), key, []byte(":"), body, []byte("}")), nil
}

func marshal(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("demo answer: %w", err)
	}
	return b, nil
}

// datasets answers from the demo's state, loaded from the recorded zfs
// get -p all -r of every pool, which holds every property of every
// dataset and snapshot, keeping the entries keep accepts (by name and
// type). command goes into the JSON envelope, because fstui checks it.
func (c *Commands) datasets(command string, keep func(name, typ string) bool) ([]byte, error) {
	st, err := c.load()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	merged := map[string]*entry{}
	for name, e := range st.entries {
		if keep(name, strings.ToLower(e.Type)) {
			merged[name] = e
		}
	}
	head := map[string]any{"command": command, "vers_major": 0, "vers_minor": 1}
	return envelope(head, "datasets", merged)
}

// list answers zfs list -j: -t picks the types, -d 0 the named datasets
// themselves, -d 1 their snapshots, -r everything below them, and no
// operand every pool.
func (c *Commands) list(a execute.Argv) ([]byte, error) {
	var types []string
	depth := ""
	recursive := false
	for i := 0; i < len(a.Options); i++ {
		switch a.Options[i] {
		case "-t":
			i++
			types = strings.Split(a.Options[i], ",")
		case "-d":
			i++
			depth = a.Options[i]
		case "-o":
			i++ // every property is answered; fstui reads the ones it asked for
		case "-r":
			recursive = true
		}
	}
	return c.datasets("zfs list", func(name, typ string) bool {
		if len(types) > 0 && !slices.Contains(types, typ) {
			return false
		}
		if len(a.Operands) == 0 {
			return true
		}
		for _, op := range a.Operands {
			switch {
			case name == op && depth != "1":
				return true
			case depth == "1" && strings.HasPrefix(name, op+"@"):
				return true
			case recursive && (strings.HasPrefix(name, op+"/") || strings.HasPrefix(name, op+"@")):
				return true
			}
		}
		return false
	})
}

// allow answers zfs allow: the delegations recorded on a test pool
// (fstuitest_allow, home and home/sub) are shown on tank/home/user and
// its parents; other datasets have none, as recorded on a pool without
// delegations.
func (c *Commands) allow(ds string) ([]byte, error) {
	if ds != "tank/home/user" {
		return c.file("allow", "none.txt")
	}
	b, err := c.file("allow", "nested.txt")
	if err != nil {
		return nil, err
	}
	b = bytes.ReplaceAll(b, []byte("fstuitest_allow/home/sub"), []byte("tank/home/user"))
	return bytes.ReplaceAll(b, []byte("fstuitest_allow"), []byte("tank")), nil
}

// Version is the recorded OpenZFS version.
func (c *Commands) Version() (zfs.Version, error) {
	b, err := c.file("", "zfs-version.json")
	if err != nil {
		return zfs.Version{}, err
	}
	return zfs.ParseVersion(b)
}

// diff answers zfs diff with a few made-up changes under the snapshot's
// dataset, as the recordings have no file changes to compare.
func (c *Commands) diff(snap string) ([]byte, error) {
	st, err := c.load()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := st.entries[snap]
	if !ok || !strings.Contains(snap, "@") {
		return nil, fmt.Errorf("cannot open '%s': dataset does not exist", snap)
	}
	mp := st.entries[datasetOf(snap)].get("mountpoint")
	if !strings.HasPrefix(mp, "/") {
		mp = "/" + datasetOf(snap)
	}
	t, _ := strconv.ParseInt(e.get("creation"), 10, 64)
	changes := []struct{ change, typ, path, to string }{
		{"M", "/", "", ""},
		{"M", "F", "notes.txt", ""},
		{"+", "F", "report-2026.odt", ""},
		{"-", "F", "old-draft.odt", ""},
		{"R", "F", "photos/IMG_0001.jpg", "photos/beach.jpg"},
		{"+", "/", "photos/trip", ""},
	}
	var b strings.Builder
	for i, ch := range changes {
		fmt.Fprintf(&b, "%d.000000000\t%s\t%s\t%s/%s", t+int64(3600*(i+1)), ch.change, ch.typ, mp, ch.path)
		if ch.to != "" {
			fmt.Fprintf(&b, "\t%s/%s", mp, ch.to)
		}
		b.WriteByte('\n')
	}
	return []byte(b.String()), nil
}
