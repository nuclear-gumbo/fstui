// SPDX-License-Identifier: GPL-3.0-or-later

package zfs

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/zfs/name"
)

// Vdev is one node of a pool's device tree.
type Vdev struct {
	Name           termtext.Text // as zpool prints it: "mirror-0", or a device path
	Path           string        // a leaf device's full path; empty for groups
	Alloc, Size    uint64        // bytes allocated and in total, for top-level vdevs
	Type           string        // root, mirror, raidz, draid, replacing, spare, disk, file, ...
	Class          string        // normal, special, log, l2cache, spare, dedup
	State          string        // ONLINE, DEGRADED, FAULTED, OFFLINE, UNAVAIL, REMOVED, AVAIL, INUSE
	GUID           uint64
	ReadErrors     uint64
	WriteErrors    uint64
	ChecksumErrors uint64
	SlowIOs        uint64
	SelfHealed     uint64 // bytes repaired on this device; 0 when none
	Children       []Vdev
}

// Scan is the state of the pool's current or last scrub or resilver.
type Scan struct {
	Function  string // SCRUB or RESILVER
	State     string // SCANNING, FINISHED, CANCELED
	Paused    bool   // a paused scrub still reports State SCANNING
	PausedAt  time.Time
	Start     time.Time
	End       time.Time // zero while scanning
	ToExamine uint64
	Examined  uint64
	Issued    uint64
	Processed uint64 // bytes repaired
	Errors    uint64
}

// Checkpoint is a pool checkpoint (zpool-checkpoint(8)). While one exists, ZFS keeps every block
// that was in use when it was taken, and refuses remove, attach, detach,
// split and reguid.
type Checkpoint struct {
	State string    // EXISTS, or DISCARDING while zpool checkpoint -d runs
	Taken time.Time // when the checkpoint was taken
	Space uint64    // bytes held only because of the checkpoint
}

// Expansion is a RAIDZ expansion (zpool-attach(8), OpenZFS 2.3): a
// device attached to a raidz vdev, whose blocks are copied ("reflowed")
// across the wider vdev. ZFS starts a scrub when it ends.
type Expansion struct {
	Vdev     int    // index of the expanding vdev among the data vdevs
	State    string // SCANNING, FINISHED
	Start    time.Time
	End      time.Time // zero while running
	ToReflow uint64
	Reflowed uint64
	Resilver bool // waiting for a resilver before it goes on
}

// Removal is a top-level vdev being (or last) removed: its blocks are
// copied to the other vdevs, and a mapping of where they went stays.
type Removal struct {
	Vdev    int    // the vdev's index; after removal it is no longer listed
	State   string // SCANNING, FINISHED, CANCELED
	Start   time.Time
	End     time.Time // zero while running
	ToCopy  uint64
	Copied  uint64
	Mapping uint64 // memory the mapping uses, once finished
}

// PoolStatus is one pool from "zpool status -j --json-int".
type PoolStatus struct {
	Name       name.Pool
	State      string
	GUID       uint64
	ErrorCount uint64
	Status     []termtext.Text // explanation of a problem, one line per element
	Action     []termtext.Text // what to do about it
	Scan       *Scan           // nil if the pool was never scanned
	Checkpoint *Checkpoint     // nil if the pool has none
	Expansion  *Expansion      // nil if no raidz vdev was ever expanded
	Removal    *Removal        // nil if no vdev was ever removed
	Data       Vdev            // the root of the data vdevs
	Special    []Vdev
	Dedup      []Vdev
	Logs       []Vdev
	Cache      []Vdev
	Spares     []Vdev
}

type jsonVdev struct {
	Name           string          `json:"name"`
	Path           string          `json:"path"`
	Alloc          uint64          `json:"alloc_space"`
	Size           uint64          `json:"total_space"`
	VdevType       string          `json:"vdev_type"`
	Class          string          `json:"class"`
	State          string          `json:"state"`
	GUID           uint64          `json:"guid"`
	ReadErrors     uint64          `json:"read_errors"`
	WriteErrors    uint64          `json:"write_errors"`
	ChecksumErrors uint64          `json:"checksum_errors"`
	SlowIOs        uint64          `json:"slow_ios"`
	SelfHealed     uint64          `json:"self_healed"`
	Vdevs          json.RawMessage `json:"vdevs"`
}

type jsonScan struct {
	Function   string `json:"function"`
	State      string `json:"state"`
	StartTime  int64  `json:"start_time"`
	EndTime    int64  `json:"end_time"`
	ToExamine  uint64 `json:"to_examine"`
	Examined   uint64 `json:"examined"`
	Issued     uint64 `json:"issued"`
	Processed  uint64 `json:"processed"`
	Errors     uint64 `json:"errors"`
	ScrubPause int64  `json:"scrub_pause"`
}

type jsonCheckpoint struct {
	State     string `json:"state"`
	StartTime int64  `json:"start_time"`
	Space     uint64 `json:"space"`
}

type jsonExpansion struct {
	State     string `json:"state"`
	Vdev      int    `json:"expanding_vdev"`
	StartTime int64  `json:"start_time"`
	EndTime   int64  `json:"end_time"`
	ToReflow  uint64 `json:"to_reflow"`
	Reflowed  uint64 `json:"reflowed"`
	Waiting   uint64 `json:"waiting_for_resilver"`
}

type jsonRemoval struct {
	State     string `json:"state"`
	Vdev      int    `json:"removing_vdev"`
	StartTime int64  `json:"start_time"`
	EndTime   int64  `json:"end_time"`
	ToCopy    uint64 `json:"to_copy"`
	Copied    uint64 `json:"copied"`
	Mapping   uint64 `json:"mapping_memory"`
}

type jsonPoolStatus struct {
	Name       string          `json:"name"`
	State      string          `json:"state"`
	GUID       uint64          `json:"pool_guid"`
	ErrorCount uint64          `json:"error_count"`
	Status     string          `json:"status"`
	Action     string          `json:"action"`
	ScanStats  *jsonScan       `json:"scan_stats"`
	Checkpoint *jsonCheckpoint `json:"checkpoint_stats"`
	Expansion  *jsonExpansion  `json:"raidz_expand_stats"`
	Removal    *jsonRemoval    `json:"removal_stats"`
	Vdevs      json.RawMessage `json:"vdevs"`
	Special    json.RawMessage `json:"special"`
	Dedup      json.RawMessage `json:"dedup"`
	Logs       json.RawMessage `json:"logs"`
	Cache      json.RawMessage `json:"l2cache"`
	Spares     json.RawMessage `json:"spares"`
}

// ParsePoolStatus parses "zpool status -j --json-int" for one or more
// pools, sorted by name.
func ParsePoolStatus(data []byte) ([]PoolStatus, error) {
	var doc struct {
		Pools map[string]jsonPoolStatus `json:"pools"`
	}
	if err := decode(data, "zpool status", &doc); err != nil {
		return nil, err
	}
	out := make([]PoolStatus, 0, len(doc.Pools))
	for _, jp := range doc.Pools {
		p, err := jp.parse()
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name.String() < out[j].Name.String() })
	return out, nil
}

func (jp jsonPoolStatus) parse() (PoolStatus, error) {
	pool, err := name.ParsePool(jp.Name)
	if err != nil {
		return PoolStatus{}, fmt.Errorf("zpool status: pool %s: %w", termtext.New(jp.Name), err)
	}
	p := PoolStatus{
		Name: pool, State: word(jp.State), GUID: jp.GUID, ErrorCount: jp.ErrorCount,
		Status: lines(jp.Status), Action: lines(jp.Action),
	}
	if jp.ScanStats != nil {
		p.Scan = jp.ScanStats.parse()
	}
	if c := jp.Checkpoint; c != nil {
		p.Checkpoint = &Checkpoint{State: word(c.State), Taken: unixTime(c.StartTime), Space: c.Space}
	}
	if e := jp.Expansion; e != nil {
		p.Expansion = &Expansion{
			Vdev: e.Vdev, State: word(e.State), Start: unixTime(e.StartTime), ToReflow: e.ToReflow, Reflowed: e.Reflowed, Resilver: e.Waiting != 0,
		}
		if e.EndTime != 0 {
			p.Expansion.End = unixTime(e.EndTime)
		}
	}
	if r := jp.Removal; r != nil {
		p.Removal = &Removal{Vdev: r.Vdev, State: word(r.State), Start: unixTime(r.StartTime), ToCopy: r.ToCopy, Copied: r.Copied, Mapping: r.Mapping}
		if r.EndTime != 0 {
			p.Removal.End = unixTime(r.EndTime)
		}
	}
	data, err := parseVdevs(jp.Vdevs, 0)
	if err != nil {
		return PoolStatus{}, fmt.Errorf("zpool status: pool %s: %w", pool, err)
	}
	if len(data) != 1 {
		return PoolStatus{}, fmt.Errorf("zpool status: pool %s: %d root vdevs, want 1", pool, len(data))
	}
	p.Data = data[0]
	for _, g := range []struct {
		dst *[]Vdev
		raw json.RawMessage
	}{{&p.Special, jp.Special}, {&p.Dedup, jp.Dedup}, {&p.Logs, jp.Logs}, {&p.Cache, jp.Cache}, {&p.Spares, jp.Spares}} {
		if *g.dst, err = parseVdevs(g.raw, 0); err != nil {
			return PoolStatus{}, fmt.Errorf("zpool status: pool %s: %w", pool, err)
		}
	}
	return p, nil
}

func (s jsonScan) parse() *Scan {
	sc := &Scan{
		Function: word(s.Function), State: word(s.State),
		ToExamine: s.ToExamine, Examined: s.Examined, Issued: s.Issued,
		Processed: s.Processed, Errors: s.Errors,
		Start: unixTime(s.StartTime), End: unixTime(s.EndTime),
	}
	if s.ScrubPause != 0 {
		sc.Paused, sc.PausedAt = true, unixTime(s.ScrubPause)
	}
	return sc
}

// maxVdevDepth bounds how deep vdevs nest. A real tree is a few levels
// (root, raidz or mirror, replacing or spare, disk); each level is read
// again whole, so a host sending thousands would cost seconds.
const maxVdevDepth = 16

// parseVdevs parses a vdev object at depth, keeping document order.
func parseVdevs(raw json.RawMessage, depth int) ([]Vdev, error) {
	if depth > maxVdevDepth {
		return nil, fmt.Errorf("vdevs nested more than %d deep", maxVdevDepth)
	}
	members, err := orderedObject(raw)
	if err != nil {
		return nil, err
	}
	out := make([]Vdev, 0, len(members))
	for _, m := range members {
		var jv jsonVdev
		if err := json.Unmarshal(m.Value, &jv); err != nil {
			return nil, fmt.Errorf("vdev %s: %w", termtext.New(m.Key), err)
		}
		children, err := parseVdevs(jv.Vdevs, depth+1)
		if err != nil {
			return nil, err
		}
		out = append(out, Vdev{
			Name: termtext.New(jv.Name), Path: word(jv.Path), Alloc: jv.Alloc, Size: jv.Size, Type: word(jv.VdevType), Class: word(jv.Class), State: word(jv.State),
			GUID: jv.GUID, ReadErrors: jv.ReadErrors, WriteErrors: jv.WriteErrors,
			ChecksumErrors: jv.ChecksumErrors, SlowIOs: jv.SlowIOs, SelfHealed: jv.SelfHealed,
			Children: children,
		})
	}
	return out, nil
}

// Expanding reports whether a RAIDZ expansion is running.
func (p PoolStatus) Expanding() bool { return p.Expansion != nil && p.Expansion.State == "SCANNING" }

// Walk calls fn for every vdev of the pool, depth first in the order
// zpool status lists them: the data tree from its root, then the special,
// dedup, log, cache and spare vdevs.
func (p PoolStatus) Walk(fn func(Vdev)) {
	var walk func(Vdev)
	walk = func(v Vdev) {
		fn(v)
		for _, c := range v.Children {
			walk(c)
		}
	}
	walk(p.Data)
	for _, g := range [][]Vdev{p.Special, p.Dedup, p.Logs, p.Cache, p.Spares} {
		for _, v := range g {
			walk(v)
		}
	}
}

// Removing reports whether a vdev is being removed.
func (p PoolStatus) Removing() bool { return p.Removal != nil && p.Removal.State == "SCANNING" }

// RemovingName names the vdev being removed, or whose removal was
// cancelled ("mirror-1"). Once removed it is no longer listed, and the
// index may point at a later vdev, so it is named by its number.
func (p PoolStatus) RemovingName() string {
	if r := p.Removal; r != nil && r.State != "FINISHED" && r.Vdev >= 0 && r.Vdev < len(p.Data.Children) {
		return p.Data.Children[r.Vdev].Name.Raw()
	}
	if r := p.Removal; r != nil {
		return fmt.Sprintf("vdev %d", r.Vdev)
	}
	return ""
}

// ExpandingName is the name of the vdev being (or last) expanded, as
// zpool status names it ("raidz1-0").
func (p PoolStatus) ExpandingName() string {
	if e := p.Expansion; e != nil && e.Vdev >= 0 && e.Vdev < len(p.Data.Children) {
		return p.Data.Children[e.Vdev].Name.Raw()
	}
	return "a raidz vdev"
}

// lines splits OpenZFS's multi-line explanations, which use newlines and
// tab indentation for layout, into trimmed lines, so that only
// unexpected control characters end up as visible escapes.
func lines(s string) []termtext.Text {
	var out []termtext.Text
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, termtext.New(l))
		}
	}
	return out
}

func unixTime(sec int64) time.Time {
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}

// word is a word from zpool or zfs output (a state, a vdev type, a unit
// name) as it may be kept and shown. On this machine these are plain
// words; another host sends back whatever it likes, and these words end
// up in views and problem texts.
func word(s string) string { return termtext.New(s).Display() }
