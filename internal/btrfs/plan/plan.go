// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

// Package plan builds the plans of Btrfs changes: scrubs and balances of
// a mounted filesystem. Each needs root, runs one btrfs command on the
// mount point (or, for a scrub of one device, the device), and is
// blocked where btrfs would refuse it or do nothing.
package plan

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// Status reads scrub status (btrfs.StatusReader).
type Status interface {
	Scrub(ctx context.Context, mount string) (btrfs.ScrubStatus, error)
}

// Builder plans Btrfs changes.
type Builder struct {
	Read   func(ctx context.Context) ([]btrfs.Filesystem, error)
	Status Status
	// CheckMount checks a mount path still leads to the filesystem meant
	// (btrfs.CheckMount); nil checks nothing (the demo).
	CheckMount func(mount, uuid string) error
	// Unprivileged blocks every change: they need root.
	Unprivileged bool
}

// Ops are the Btrfs changes, in menu order.
var Ops = []mutate.Op{
	mutate.BtrfsScrubStart, mutate.BtrfsScrubResume, mutate.BtrfsScrubCancel,
	mutate.BtrfsBalanceStart, mutate.BtrfsBalancePause, mutate.BtrfsBalanceResume, mutate.BtrfsBalanceCancel,
}

// Params a plan is built from: the filesystem by UUID (its mount is
// looked up each time), and per change: "device" (a device ID, for a
// scrub of one device), "readonly" and "priority" ("normal" or
// "idle") for a scrub, "data" and "metadata" (usage percentages) for a
// balance.
const (
	ParamUUID     = "uuid"
	ParamDevice   = "device"
	ParamReadOnly = "readonly"
	ParamPriority = "priority"
	ParamData     = "data"
	ParamMetadata = "metadata"
)

// state is what a change depends on, from one read.
type state struct {
	f     btrfs.Filesystem
	mount string
	// wrongMount says why mount no longer leads to f; "" when it does.
	wrongMount string
	scrub      btrfs.ScrubStatus
	err        error // why the scrub status could not be read
}

func (b Builder) state(ctx context.Context, uuid string) (state, error) {
	fss, err := b.Read(ctx)
	if err != nil {
		return state{}, err
	}
	i := slices.IndexFunc(fss, func(f btrfs.Filesystem) bool { return f.UUID == uuid })
	if i < 0 {
		return state{}, fmt.Errorf("no Btrfs filesystem %s is mounted", show(uuid))
	}
	s := state{f: fss[i], err: btrfs.ErrNotMounted}
	if len(s.f.Mounts) > 0 {
		s.mount = s.f.Mounts[0].Point.Raw()
		if b.CheckMount != nil {
			if err := b.CheckMount(s.mount, uuid); err != nil {
				s.wrongMount = err.Error()
			}
		}
		if b.Status != nil {
			s.scrub, s.err = b.Status.Scrub(ctx, s.mount)
		}
	}
	return s, nil
}

func (s state) fingerprint() mutate.Fingerprint {
	return mutate.Fingerprint{
		s.f.UUID + " (mounted at)": s.mount + " " + s.wrongMount,
		s.f.UUID + " (operation)":  s.f.Exclusive,
		s.f.UUID + " (scrub)":      s.scrub.State.String(),
	}
}

// Availability reads why each change cannot be made now on the
// filesystem uuid names.
func (b Builder) Availability(ctx context.Context, uuid string) (Availability, error) {
	s, err := b.state(ctx, uuid)
	if err != nil {
		return Availability{}, err
	}
	a := Availability{Reasons: map[mutate.Op]string{}}
	for _, op := range Ops {
		a.Reasons[op] = b.why(s, op, nil)
	}
	a.DeviceScrub = b.why(s, mutate.BtrfsScrubStart, map[string]string{ParamDevice: "any"})
	return a, nil
}

// Availability is why each change to a filesystem cannot be made now
// ("" where it can): Reasons by change, of the whole filesystem, and
// DeviceScrub for a scrub of one of its devices.
type Availability struct {
	Reasons     map[mutate.Op]string
	DeviceScrub string
}

// why says why op cannot run on s now, or "".
func (b Builder) why(s state, op mutate.Op, params map[string]string) string {
	name, excl := s.f.Name(), s.f.Exclusive
	switch {
	case b.Unprivileged:
		return "Btrfs changes need root"
	case s.mount == "":
		return name + " is not mounted"
	case s.wrongMount != "":
		return s.wrongMount
	}
	switch op { //nolint:exhaustive // the Btrfs changes only (Ops)
	case mutate.BtrfsScrubStart:
		return whyScrubStart(s, params)
	case mutate.BtrfsScrubResume:
		if s.err == nil && s.scrub.State != btrfs.ScrubAborted && s.scrub.State != btrfs.ScrubInterrupted {
			return "no scrub of " + name + " was cancelled or interrupted"
		}
	case mutate.BtrfsScrubCancel:
		if s.err == nil && s.scrub.State != btrfs.ScrubRunning {
			return "no scrub of " + name + " is running"
		}
	case mutate.BtrfsBalanceStart:
		if excl != "none" && excl != "" {
			return name + " is busy: " + excl
		}
	case mutate.BtrfsBalancePause:
		if excl != "balance" {
			return "no balance of " + name + " is running"
		}
	case mutate.BtrfsBalanceResume:
		if excl != "balance paused" {
			return "no balance of " + name + " is paused"
		}
	case mutate.BtrfsBalanceCancel:
		if excl != "balance" && excl != "balance paused" {
			return "no balance of " + name + " is running or paused"
		}
	}
	return ""
}

func whyScrubStart(s state, params map[string]string) string {
	name := s.f.Name()
	if s.err == nil && s.scrub.State == btrfs.ScrubRunning {
		return "a scrub of " + name + " is running"
	}
	if params[ParamDevice] == "" && parity(s.f) {
		return name + " is RAID5 or RAID6: upstream asks to scrub one device at a time (Scrub One Device)"
	}
	return ""
}

// parity reports RAID5 or RAID6 data or metadata.
func parity(f btrfs.Filesystem) bool {
	for _, a := range []btrfs.Allocation{f.Space.Data, f.Space.Metadata, f.Space.System} {
		for _, p := range a.Profiles {
			if p.Profile == "raid5" || p.Profile == "raid6" {
				return true
			}
		}
	}
	return false
}

// ErrUnknownOp is returned for an operation that is not a Btrfs change.
var ErrUnknownOp = errors.New("not a Btrfs change")

// Build plans op from params (ParamUUID and those of the change).
func (b Builder) Build(ctx context.Context, op mutate.Op, params map[string]string) (*mutate.Plan, error) {
	if !slices.Contains(Ops, op) {
		return nil, fmt.Errorf("%s: %w", op, ErrUnknownOp)
	}
	uuid := params[ParamUUID]
	s, err := b.state(ctx, uuid)
	if err != nil {
		return nil, err
	}
	p, err := steps(s, op, params)
	if err != nil {
		return nil, err
	}
	p.ID, p.Op, p.Targets = mutate.NewID(), op, []string{s.f.Name()}
	p.Params = map[string]string{ParamUUID: uuid}
	for _, k := range []string{ParamDevice, ParamReadOnly, ParamPriority, ParamData, ParamMetadata} {
		if v, ok := params[k]; ok {
			p.Params[k] = v
		}
	}
	if why := b.why(s, op, params); why != "" {
		p.Blocked = append(p.Blocked, why)
	}
	p.Baseline = s.fingerprint()
	p.Recheck = func(ctx context.Context) (mutate.Fingerprint, error) {
		now, err := b.state(ctx, uuid)
		if err != nil {
			return nil, err
		}
		return now.fingerprint(), nil
	}
	return p, nil
}

func argv(detached bool, operand string, opts ...string) execute.Argv {
	return execute.Argv{Tool: execute.Btrfs, Options: opts, Operands: []string{operand}, Detached: detached}
}

// steps is the plan's command and what it does.
func steps(s state, op mutate.Op, params map[string]string) (*mutate.Plan, error) {
	name := show(s.f.Name())
	p := &mutate.Plan{}
	switch op { //nolint:exhaustive // the Btrfs changes only (Ops)
	case mutate.BtrfsScrubStart, mutate.BtrfsScrubResume:
		return scrubSteps(s, op, params)
	case mutate.BtrfsScrubCancel:
		p.Summary = "Cancel the scrub of " + name
		p.Steps = []execute.Argv{argv(false, s.mount, "scrub", "cancel")}
		affects(p, "the scrub of "+name+" stops; Resume carries it on from where it stopped")
	case mutate.BtrfsBalanceStart:
		return balanceStart(s, params)
	case mutate.BtrfsBalancePause:
		p.Summary = "Pause the balance of " + name
		p.Steps = []execute.Argv{argv(false, s.mount, "balance", "pause")}
		affects(p, "the balance of "+name+" stops after the block group it is moving, and can be resumed")
	case mutate.BtrfsBalanceResume:
		p.Summary = "Resume the balance of " + name
		// balance resume has no --bg in btrfs-progs 7.3 and before: it
		// holds on until the balance ends, so it is left running.
		resume := argv(false, s.mount, "balance", "resume")
		resume.Background = true
		p.Steps = []execute.Argv{resume}
		affects(p, "the paused balance of "+name+" carries on; reads and writes are slower until it ends")
	case mutate.BtrfsBalanceCancel:
		p.Summary = "Cancel the balance of " + name
		p.Steps = []execute.Argv{argv(false, s.mount, "balance", "cancel")}
		affects(p, "the balance of "+name+" ends after the block group it is moving; what it moved stays moved",
			"this waits for that block group, which can take a few minutes")
	}
	return p, nil
}

// scrubSteps starts or resumes a scrub, of the whole filesystem or of
// one device, at idle I/O priority unless "normal" is asked for
// (btrfsmaintenance: best-effort level 4), read-only if asked.
func scrubSteps(s state, op mutate.Op, params map[string]string) (*mutate.Plan, error) {
	name := show(s.f.Name())
	verb, sub := "Scrub", "start"
	if op == mutate.BtrfsScrubResume {
		verb, sub = "Resume the scrub of", "resume"
	}
	opts := []string{"scrub", sub}
	if params[ParamReadOnly] == "true" {
		opts = append(opts, "-r")
	}
	switch params[ParamPriority] {
	case "", "idle":
	case "normal":
		opts = append(opts, "-c", "2", "-n", "4")
	default:
		return nil, fmt.Errorf("scrub priority %s: idle or normal", show(params[ParamPriority]))
	}
	target, what := s.mount, name
	if dev := params[ParamDevice]; dev != "" && op == mutate.BtrfsScrubStart {
		d, err := device(s.f, dev)
		if err != nil {
			return nil, err
		}
		target, what = d.Info.Path, fmt.Sprintf("device %d (%s) of %s", d.ID, show(d.Info.Path), name)
	}
	p := &mutate.Plan{Summary: verb + " " + what, Steps: []execute.Argv{argv(true, target, opts...)}}
	repair := ", and repaired from a good copy where there is one"
	if params[ParamReadOnly] == "true" {
		repair = "; nothing is repaired (read-only)"
	}
	affects(p, "every block of "+what+" is read and checked against its checksum"+repair,
		"other reads and writes are slower while it runs; it runs in the background and can be cancelled and resumed")
	return p, nil
}

// device is the device of f an ID names, with its node.
func device(f btrfs.Filesystem, id string) (btrfs.Device, error) {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return btrfs.Device{}, fmt.Errorf("device %s: a device ID, such as 1", show(id))
	}
	i := slices.IndexFunc(f.Devices, func(d btrfs.Device) bool { return d.ID == n })
	switch {
	case i < 0:
		return btrfs.Device{}, fmt.Errorf("%s has no device %d", show(f.Name()), n)
	case f.Devices[i].Missing || !f.Devices[i].HasInfo || f.Devices[i].Info.Path == "":
		return btrfs.Device{}, fmt.Errorf("device %d of %s is missing", n, show(f.Name()))
	}
	return f.Devices[i], nil
}

// balanceStart balances the block groups at most so full, in the
// background: usage 0 frees empty ones without moving anything.
func balanceStart(s state, params map[string]string) (*mutate.Plan, error) {
	name := show(s.f.Name())
	data, err := percent(params[ParamData], "data")
	if err != nil {
		return nil, err
	}
	meta, err := percent(params[ParamMetadata], "metadata")
	if err != nil {
		return nil, err
	}
	p := &mutate.Plan{
		Summary: fmt.Sprintf("Balance %s: data block groups at most %d%% full, metadata at most %d%%", name, data, meta),
		Steps: []execute.Argv{argv(false, s.mount, "balance", "start", "--bg",
			fmt.Sprintf("-dusage=%d", data), fmt.Sprintf("-musage=%d", meta))},
	}
	affects(p, "block groups of "+name+" that are nearly empty are rewritten into others, and the space they held returns to unallocated",
		"reads and writes are slower while it runs; it runs in the background and can be paused, resumed or cancelled")
	if data == 0 && meta == 0 {
		affects(p, "with 0, only empty block groups are removed: nothing is moved")
	}
	return p, nil
}

func percent(v, what string) (int, error) {
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 100 {
		return 0, fmt.Errorf("%s usage %s: a percentage from 0 to 100", what, show(v))
	}
	return n, nil
}

func affects(p *mutate.Plan, lines ...string) {
	for _, l := range lines {
		p.Preview.Affects = append(p.Preview.Affects, termtext.New(l))
	}
}

// show makes a name safe to put in a summary or message.
func show(s string) string { return termtext.New(s).Display() }
