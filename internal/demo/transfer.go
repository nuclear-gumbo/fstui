// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo

package demo

import (
	"bufio"
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// streamMagic starts a demo stream: zfs send in the demo writes what it
// carries as text, and zfs receive reads it back.
const streamMagic = "fstui demo stream"

// guidPoints answers zfs list -t snapshot,bookmark -o name,type,guid,
// createtxg for one dataset, oldest first.
func (c *Commands) guidPoints(ops []string) ([]byte, bool, error) {
	st, err := c.load()
	if err != nil || len(ops) != 1 {
		return nil, true, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := st.entries[ops[0]]; !ok {
		return nil, true, &partialError{stderr: fmt.Sprintf("cannot open '%s': %s\n", ops[0], missingWhy(ops[0]))}
	}
	var out strings.Builder
	for _, e := range st.pointsOf(ops[0]) {
		fmt.Fprintf(&out, "%s\t%s\t%s\t%s\n", e.Name, strings.ToLower(e.Type), e.get("guid"), e.CreateTXG)
	}
	return []byte(out.String()), true, nil
}

// pointsOf lists the snapshots and bookmarks of ds by creation TXG.
func (st *state) pointsOf(ds string) []*entry {
	var out []*entry
	for n, e := range st.entries {
		if isPoint(n) && datasetOf(n) == ds {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b *entry) int {
		x, _ := strconv.ParseUint(a.CreateTXG, 10, 64)
		y, _ := strconv.ParseUint(b.CreateTXG, 10, 64)
		return cmp.Or(cmp.Compare(x, y), strings.Compare(a.Name, b.Name))
	})
	return out
}

// target answers the listing of a receiving dataset; the demo never
// keeps a stream cut off, so it has no resume token.
func (c *Commands) target(ops []string) ([]byte, bool, error) {
	return c.rows(ops, false, func(e *entry) []string {
		mp := e.get("mountpoint")
		if mp == "" {
			mp = "-"
		}
		canmount := e.get("canmount")
		if canmount == "" {
			canmount = "-"
		}
		return []string{e.Name, strings.ToLower(e.Type), e.get("guid"), e.CreateTXG, "-", cmp.Or(e.get("written"), "0"), mp, canmount}
	})
}

// writtenSince is written@snap: what ds wrote since snap, its own
// written and that of every later snapshot.
func (st *state) writtenSince(ds *entry, snap string) string {
	n, _ := strconv.ParseUint(cmp.Or(ds.get("written"), "0"), 10, 64)
	after := false
	for _, p := range st.pointsOf(ds.Name) {
		if after && p.Type == "SNAPSHOT" {
			w, _ := strconv.ParseUint(cmp.Or(p.get("written"), "0"), 10, 64)
			n += w
		}
		after = after || p.Name == ds.Name+"@"+snap
	}
	if !after {
		return "-"
	}
	return strconv.FormatUint(n, 10)
}

// send writes the demo stream of a zfs send: the source of an
// incremental stream, then each snapshot it carries with its GUID.
func (c *Commands) send(a execute.Argv) (execute.Result, error) {
	st, err := c.load()
	if err != nil || len(a.Operands) != 1 {
		return execute.Result{ExitCode: 1}, fmt.Errorf("%w: %s", errUnsupported, a)
	}
	o := sendArgs(a.Options)
	c.mu.Lock()
	defer c.mu.Unlock()
	to, ok := st.entries[a.Operands[0]]
	if !ok || to.Type != "SNAPSHOT" {
		return refused(a, fmt.Sprintf("cannot open '%s': %s", a.Operands[0], missingWhy(a.Operands[0])))
	}
	ds := datasetOf(to.Name)
	from := o.from
	if strings.HasPrefix(from, "@") || strings.HasPrefix(from, "#") {
		from = ds + from
	}
	var out strings.Builder
	fmt.Fprintf(&out, "%s\nsource\t%s\n", streamMagic, ds)
	carried := []*entry{to}
	if from != "" {
		f, ok := st.entries[from]
		if !ok {
			return refused(a, fmt.Sprintf("cannot open '%s': %s", from, missingWhy(from)))
		}
		fmt.Fprintf(&out, "from\t%s\n", f.get("guid"))
		if o.every {
			carried = st.between(ds, from, to)
		}
	}
	for _, s := range carried {
		_, short, _ := strings.Cut(s.Name, "@")
		fmt.Fprintf(&out, "snapshot\t%s\t%s\t%s\t%s\n", short, s.get("guid"), cmp.Or(s.get("creation"), "0"), cmp.Or(s.get("referenced"), "0"))
	}
	return execute.Result{Stdout: []byte(out.String()), Duration: 5 * time.Millisecond}, nil
}

// between lists the snapshots of ds after from, up to and with to: what
// zfs send -I carries.
func (st *state) between(ds, from string, to *entry) []*entry {
	var out []*entry
	in := false
	for _, p := range st.pointsOf(ds) {
		if in && p.Type == "SNAPSHOT" {
			out = append(out, p)
		}
		in = in || p.Name == from
		if p == to {
			break
		}
	}
	return out
}

// receive takes a demo stream into its operand, as zfs receive -u does:
// a full stream creates the dataset, an incremental one needs the
// snapshot it starts from; each snapshot keeps its GUID.
func (c *Commands) receive(a execute.Argv, stream []byte) (execute.Result, error) {
	st, err := c.load()
	if err != nil || len(a.Operands) != 1 {
		return execute.Result{ExitCode: 1}, fmt.Errorf("%w: %s", errUnsupported, a)
	}
	from, snaps, err := parseStream(stream)
	if err != nil {
		return refused(a, "cannot receive: "+err.Error())
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	dst := a.Operands[0]
	e, exists := st.entries[dst]
	switch {
	case from == "" && exists:
		return refused(a, fmt.Sprintf("cannot receive new filesystem stream: destination '%s' exists", dst))
	case from == "":
		if err := st.create([]string{dst}, nil, false, c.now()); err != nil {
			return refused(a, strings.Replace(err.Error(), "cannot create", "cannot receive", 1))
		}
		e = st.entries[dst]
		e.set("mounted", "no", srcNone)
		e.set("written", "0", srcNone)
	case !exists:
		return refused(a, fmt.Sprintf("cannot receive incremental stream: destination '%s' does not exist", dst))
	default:
		if !slices.ContainsFunc(st.pointsOf(dst), func(p *entry) bool { return p.get("guid") == from }) {
			return refused(a, "cannot receive incremental stream: most recent snapshot of "+dst+" does not match incremental source")
		}
	}
	for _, s := range snaps {
		n := dst + "@" + s.short
		if _, ok := st.entries[n]; ok {
			return refused(a, fmt.Sprintf("cannot receive: snapshot %s exists", n))
		}
		snap := e.clone(n, "SNAPSHOT")
		snap.CreateTXG = st.nextTXG()
		for p, v := range map[string]string{
			"used": "0", "creation": s.creation, "createtxg": snap.CreateTXG, "guid": s.guid,
			"userrefs": "0", "clones": "", "written": "0", "referenced": s.referenced,
		} {
			snap.set(p, v, srcNone)
		}
		st.entries[n] = snap
		e.set("referenced", s.referenced, srcNone)
	}
	return execute.Result{Duration: 5 * time.Millisecond}, nil
}

type streamSnapshot struct{ short, guid, creation, referenced string }

func parseStream(b []byte) (from string, snaps []streamSnapshot, err error) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	if !sc.Scan() || sc.Text() != streamMagic {
		return "", nil, fmt.Errorf("incomplete stream")
	}
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		switch {
		case f[0] == "from" && len(f) == 2:
			from = f[1]
		case f[0] == "snapshot" && len(f) == 5:
			snaps = append(snaps, streamSnapshot{short: f[1], guid: f[2], creation: f[3], referenced: f[4]})
		}
	}
	if len(snaps) == 0 {
		return "", nil, fmt.Errorf("incomplete stream")
	}
	return from, snaps, nil
}

func refused(a execute.Argv, msg string) (execute.Result, error) {
	m := termtext.New(msg + "\n")
	return execute.Result{ExitCode: 1, Stderr: m}, &execute.CommandError{Argv: a, ExitCode: 1, Stderr: m}
}
