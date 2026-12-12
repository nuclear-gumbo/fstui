// SPDX-License-Identifier: GPL-3.0-or-later

package zfs

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/events"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// ErrEventsNeedRoot is returned when zpool events refuses an unprivileged
// user, as it always does.
var ErrEventsNeedRoot = errors.New("zpool events needs root")

// Events reads every event the kernel still holds, oldest first: zpool
// events -H -v for the payloads, then zpool events -H for where each
// event starts (see ParseEvents). Polled, not followed: follow mode
// gives no usable output through a pipe on 2.3.9. dropped is how many
// events the kernel reported losing while they were read.
func (r *Reader) Events(ctx context.Context) (evs []events.Event, dropped int, err error) {
	verbose, err := r.readEvents(ctx, "-H", "-v")
	if err != nil {
		return nil, 0, err
	}
	short, err := r.readEvents(ctx, "-H")
	if err != nil {
		return nil, 0, err
	}
	return ParseEvents(verbose, short)
}

func (r *Reader) readEvents(ctx context.Context, opts ...string) ([]byte, error) {
	res, err := r.run.Read(ctx, execute.Argv{Tool: execute.Zpool, Options: append([]string{"events"}, opts...)})
	var ce *execute.CommandError
	if errors.As(err, &ce) && strings.Contains(ce.Stderr.Raw(), "permission denied") {
		return nil, ErrEventsNeedRoot
	}
	if err != nil {
		return nil, fmt.Errorf("reading pool events: %w", err)
	}
	return res.Stdout, nil
}

// ParseEvents parses zpool events -H -v (verbose): per event a line
// "<local time>\t<class>", then the payload as indented "name = value"
// lines, then a blank line. Nested payloads ("(embedded nvlist)" ...
// "(end name)") are skipped; the top-level fields carry what fstui shows.
//
// zpool prints string values raw, so a user property or hold tag with a
// line break, logged in a history event, can print lines that look like
// further events. short, zpool events -H read after verbose, says where
// the real events start: one "<time>\t<class>" line each, no payload, the
// time to the nanosecond, which zpool events shows only to root. A line
// of verbose starts an event only if it is the next line of short; any
// other line belongs to the event before it. Older events the kernel
// dropped between the two reads come first in verbose and are left out.
// Every event ends with its time and eid (zfs_zevent_post adds them
// last), so the last of each in an event's lines are the kernel's.
func ParseEvents(verbose, short []byte) (evs []events.Event, dropped int, err error) {
	starts, dropped, err := eventStarts(short)
	if err != nil {
		return nil, 0, err
	}
	var p eventParser
	sc := bufio.NewScanner(bytes.NewReader(verbose))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if len(starts) > 0 && line == starts[0] {
			p.finish()
			p.start(line)
			starts = starts[1:]
			continue
		}
		p.line(line)
	}
	if err := sc.Err(); err != nil {
		return nil, 0, fmt.Errorf("zpool events: %w", err)
	}
	p.finish()
	return p.evs, dropped, nil
}

// eventStarts reads zpool events -H: the line each event starts with in
// the verbose output, and how many events the kernel dropped.
func eventStarts(short []byte) ([]string, int, error) {
	var starts []string
	dropped := 0
	for line := range strings.Lines(string(short)) {
		line = strings.TrimRight(line, "\n")
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
		case strings.HasPrefix(line, "dropped ") && strings.HasSuffix(trimmed, " events"):
			n, err := strconv.Atoi(strings.Fields(trimmed)[1])
			if err != nil {
				return nil, 0, fmt.Errorf("zpool events: %q: %w", trimmed, err)
			}
			dropped += n
		case strings.Contains(line, "\t"):
			starts = append(starts, line)
		default:
			return nil, 0, fmt.Errorf("zpool events: unexpected line %q", termtext.New(line).Display())
		}
	}
	return starts, dropped, nil
}

type eventParser struct {
	evs   []events.Event
	cur   *events.Event
	depth int // inside nested payloads
}

// line takes one payload line of the current event. Lines that are not
// fields, such as the rest of a value with a line break, are skipped.
func (p *eventParser) line(line string) {
	trimmed := strings.TrimSpace(line)
	switch {
	case p.cur == nil, trimmed == "", !strings.HasPrefix(line, " "):
		return
	case strings.HasPrefix(trimmed, "(end "):
		p.depth = max(p.depth-1, 0)
		return
	}
	name, value, ok := strings.Cut(trimmed, " = ")
	if !ok {
		name, value = strings.TrimSuffix(trimmed, " ="), ""
	}
	if strings.HasPrefix(value, "(embedded nvlist)") || strings.HasPrefix(value, "(array of embedded nvlists)") {
		p.depth++
		return
	}
	if p.depth == 0 {
		setField(p.cur, name, value)
	}
}

// start begins an event at its "<time>\t<class>" line.
func (p *eventParser) start(line string) {
	_, class, _ := strings.Cut(line, "\t")
	p.cur, p.depth = &events.Event{Backend: "zfs", Class: termtext.New(class)}, 0
}

// finish keeps the current event if the kernel's eid and time were read.
func (p *eventParser) finish() {
	e := p.cur
	p.cur = nil
	if e == nil || e.ID == 0 || e.Time.IsZero() {
		return
	}
	describe(e)
	p.evs = append(p.evs, *e)
}

// setField records one top-level payload field, and the ones fstui
// shows in columns. A value that does not parse is kept in Detail only.
//
// A user's text with a line break, in a history event's strings, can
// print lines that look like fields. Which copy of a field is the
// kernel's follows from the order zfs_event_create and
// spa_history_log_notify add them: pool and vdev_path come before any
// such string, so the first is; time and eid are added last
// (zfs_zevent_post), so the last is.
func setField(e *events.Event, name, raw string) {
	value := payloadValue(raw)
	e.Detail = append(e.Detail, events.Field{Name: name, Value: termtext.New(value)})
	switch name {
	case "eid":
		if n, err := strconv.ParseUint(value, 0, 64); err == nil {
			e.ID = n
		}
	case "time":
		if t, ok := eventTime(value); ok {
			e.Time = t
		}
	case "pool":
		if e.Source.IsEmpty() {
			e.Source = termtext.New(value)
		}
	case "vdev_path":
		if e.Device.IsEmpty() {
			e.Device = termtext.New(value)
		}
	}
}

// eventTime reads "0x<seconds> 0x<nanoseconds>".
func eventTime(value string) (time.Time, bool) {
	parts := strings.Fields(value)
	if len(parts) != 2 {
		return time.Time{}, false
	}
	sec, err1 := strconv.ParseInt(parts[0], 0, 64)
	nsec, err2 := strconv.ParseInt(parts[1], 0, 64)
	if err1 != nil || err2 != nil {
		return time.Time{}, false
	}
	return time.Unix(sec, nsec), true
}

// payloadValue unquotes a string value and drops the number zpool prints
// after an enumeration's name: `"OFFLINE" (0x2)` is OFFLINE.
func payloadValue(raw string) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, `"`) {
		if end := strings.LastIndex(raw, `"`); end > 0 {
			return raw[1:end]
		}
		return raw[1:] // a value broken over lines: its first line
	}
	return raw
}

// field is the first value of the field name; lastField the last.
func field(e *events.Event, name string) string {
	for _, f := range e.Detail {
		if f.Name == name {
			return f.Value.Raw()
		}
	}
	return ""
}

func lastField(e *events.Event, name string) string {
	for i := len(e.Detail) - 1; i >= 0; i-- {
		if e.Detail[i].Name == name {
			return e.Detail[i].Value.Raw()
		}
	}
	return ""
}

// Class names below are those of OpenZFS 2.3.9 (include/sys/fm/fs/zfs.h,
// include/sys/sysevent/eventdefs.h, zpool-events(8)); a class missing
// here is shown by its own name.

// ereports are fault reports and their summaries; all are errors except
// a slow I/O.
var ereports = map[string]string{
	"checksum":           "Checksum error",
	"authentication":     "Authentication error on encrypted data",
	"io":                 "I/O error",
	"data":               "Data error",
	"delay":              "Slow I/O",
	"deadman":            "I/O hung (deadman)",
	"dio_verify_rd":      "Direct I/O read failed verification",
	"dio_verify_wr":      "Direct I/O write failed verification",
	"zpool":              "Pool could not be imported",
	"io_failure":         "I/O failure",
	"probe_failure":      "Device probe failed",
	"log_replay":         "Intent log could not be replayed",
	"config_cache_write": "Pool cache file could not be written",
}

// sysevents are routine notifications and their summaries.
var sysevents = map[string]string{
	"scrub_start":       "Scrub started",
	"scrub_finish":      "Scrub finished",
	"scrub_abort":       "Scrub stopped",
	"scrub_paused":      "Scrub paused",
	"scrub_resume":      "Scrub resumed",
	"errorscrub_start":  "Error scrub started",
	"errorscrub_finish": "Error scrub finished",
	"errorscrub_abort":  "Error scrub stopped",
	"errorscrub_paused": "Error scrub paused",
	"errorscrub_resume": "Error scrub resumed",
	"resilver_start":    "Resilver started",
	"resilver_finish":   "Resilver finished",
	"vdev_online":       "Device brought online",
	"vdev_add":          "Device added",
	"vdev_remove":       "Device removed from the pool",
	"vdev_attach":       "Device attached",
	"vdev_clear":        "Device errors cleared",
	"vdev_check":        "Device checked",
	"vdev_spare":        "Spare activated",
	"vdev_autoexpand":   "Device expanded",
	"config_sync":       "Configuration written",
	"pool_create":       "Pool created",
	"pool_destroy":      "Pool destroyed",
	"pool_import":       "Pool imported",
	"pool_export":       "Pool exported",
	"pool_reguid":       "Pool given a new GUID",
	"trim_start":        "Trim started",
	"trim_finish":       "Trim finished",
	"trim_cancel":       "Trim cancelled",
	"trim_suspend":      "Trim suspended",
	"trim_resume":       "Trim resumed",
}

// resources are changes to devices and datasets.
var resources = map[string]string{
	"removed":          "Device removed",
	"autoreplace":      "Device replaced automatically",
	"snapshot_mount":   "Snapshot mounted",
	"snapshot_unmount": "Snapshot unmounted",
	"zvol_create":      "Volume device created",
	"zvol_remove":      "Volume device removed",
}

const (
	ereportPrefix  = "ereport.fs.zfs."
	resourcePrefix = "resource.fs.zfs."
	syseventPrefix = "sysevent.fs.zfs."
)

// describe sets an event's severity and summary from its class.
func describe(e *events.Event) {
	class := e.Class.Raw()
	switch {
	case strings.HasPrefix(class, ereportPrefix):
		sub := strings.TrimPrefix(class, ereportPrefix)
		e.Severity, e.Summary = events.Error, termtext.New(ereports[sub])
		switch {
		case sub == "delay":
			e.Severity = events.Warn
		case strings.HasPrefix(sub, "vdev."):
			e.Summary = termtext.New("Device problem: " + strings.TrimPrefix(sub, "vdev."))
		}
		if e.Summary.IsEmpty() {
			e.Summary = termtext.New(sub)
		}
	case class == resourcePrefix+"statechange":
		state, was := field(e, "vdev_state"), field(e, "vdev_laststate")
		e.Severity = events.Info
		if state != "ONLINE" {
			e.Severity = events.Warn
		}
		e.Summary = termtext.New("Device " + state + " (was " + was + ")")
	case strings.HasPrefix(class, resourcePrefix):
		sub := strings.TrimPrefix(class, resourcePrefix)
		e.Severity, e.Summary = events.Info, termtext.New(resources[sub])
		if sub == "removed" {
			e.Severity = events.Warn
		}
		if e.Summary.IsEmpty() {
			e.Severity, e.Summary = events.Notice, termtext.New(sub)
		}
	case class == syseventPrefix+"history_event":
		e.Severity = events.Info
		// ZFS's own record, kept as it wrote it ("scan done errors=0"),
		// labelled so it is not read as fstui's wording.
		// history_internal_name follows history_internal_str, the
		// command comes first.
		e.Summary = termtext.New("History: " + strings.TrimSpace(lastField(e, "history_internal_name")+" "+field(e, "history_internal_str")))
		if s := field(e, "history_command"); s != "" {
			e.Summary = termtext.New(s)
		}
	case strings.HasPrefix(class, syseventPrefix):
		sub := strings.TrimPrefix(class, syseventPrefix)
		e.Severity, e.Summary = events.Info, termtext.New(sysevents[sub])
		if e.Summary.IsEmpty() {
			e.Severity, e.Summary = events.Notice, termtext.New(sub)
		}
	default:
		e.Severity, e.Summary = events.Notice, e.Class
	}
}
