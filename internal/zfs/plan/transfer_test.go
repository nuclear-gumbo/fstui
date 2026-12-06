// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package plan

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
)

// transferReader has tank/a with s1 and s2, and tank, where a new
// dataset would be received, with 10 GiB free.
func transferReader() *fakeReader {
	return &fakeReader{
		ids: map[string]zfs.Identity{"tank/a@s1": {GUID: "11", CreateTXG: "5"}, "tank/a@s2": {GUID: "12", CreateTXG: "6"}},
		guidPoints: map[string][]zfs.GUIDPoint{"tank/a": {
			{Name: "tank/a@s1", GUID: 11, CreateTXG: 5}, {Name: "tank/a@s2", GUID: 12, CreateTXG: 6},
		}},
		targets:  map[string]zfs.Target{"tank": {Name: "tank", Exists: true}},
		props:    map[string]map[string]string{"tank": {"available": "10737418240"}},
		holds:    map[string][]string{},
		estimate: 1 << 20,
	}
}

func preview(p *mutate.Plan) string {
	var lines []string
	for _, a := range p.Preview.Affects {
		lines = append(lines, a.Raw())
	}
	return strings.Join(lines, "\n")
}

func TestTransferIntoANewDataset(t *testing.T) {
	p, err := Builder{R: transferReader()}.Transfer(t.Context(), []string{"tank/a@s2", "tank/a@s1"}, "tank/b", zfs.SendOptions{})
	if err != nil || len(p.Blocked) != 0 {
		t.Fatalf("%v, blocked %v", err, p.Blocked)
	}
	if len(p.Steps) != 1 || p.Steps[0].String() != "zfs hold -- fstui-send tank/a@s1 tank/a@s2" {
		t.Errorf("steps %v", p.Steps)
	}
	if len(p.Streams) != 2 || p.Streams[0].Send.String() != "zfs send -- tank/a@s1" ||
		p.Streams[1].Send.String() != "zfs send -i tank/a@s1 -- tank/a@s2" ||
		p.Streams[0].Receive.String() != "zfs receive -u -s -- tank/b" || p.Streams[1].Estimate != 1<<20 {
		t.Errorf("streams %+v", p.Streams)
	}
	if len(p.After) != 1 || p.After[0].String() != "zfs release -- fstui-send tank/a@s1 tank/a@s2" {
		t.Errorf("after %v", p.After)
	}
	if mutate.TierOf(p) != mutate.Medium || p.Progress == nil || p.Recheck == nil {
		t.Errorf("tier %v, progress %v", mutate.TierOf(p), p.Progress)
	}
	if got := preview(p); !strings.Contains(got, "creates tank/b without mounting it") || !strings.Contains(got, "holds what it sends") {
		t.Errorf("preview:\n%s", got)
	}
}

// Holds a stopped transfer left are not placed again, and are released
// with the rest.
func TestTransferKeepsItsOwnHolds(t *testing.T) {
	r := transferReader()
	r.holds["tank/a@s1"] = []string{TransferHold}
	p, err := Builder{R: r}.Transfer(t.Context(), []string{"tank/a@s1", "tank/a@s2"}, "tank/b", zfs.SendOptions{})
	if err != nil || len(p.Steps) != 1 || p.Steps[0].String() != "zfs hold -- fstui-send tank/a@s2" ||
		p.After[0].String() != "zfs release -- fstui-send tank/a@s1 tank/a@s2" {
		t.Errorf("steps %v, after %v, %v", p.Steps, p.After, err)
	}
}

func TestTransferEncrypted(t *testing.T) {
	r := transferReader()
	r.props["tank/a"] = map[string]string{"encryption": "aes-256-gcm", "keystatus": "unavailable"}
	p, _ := Builder{R: r}.Transfer(t.Context(), []string{"tank/a@s1"}, "tank/b", zfs.SendOptions{})
	if len(p.Blocked) != 1 || !strings.Contains(p.Blocked[0], "only a raw send works") {
		t.Errorf("key not loaded: %v", p.Blocked)
	}
	p, _ = Builder{R: r}.Transfer(t.Context(), []string{"tank/a@s1"}, "tank/b", zfs.SendOptions{Raw: true})
	if len(p.Blocked) != 0 || p.Streams[0].Send.String() != "zfs send -w -- tank/a@s1" {
		t.Errorf("raw: %v, %v", p.Blocked, p.Streams)
	}
	r.props["tank/a"]["keystatus"] = "available"
	p, _ = Builder{R: r}.Transfer(t.Context(), []string{"tank/a@s1"}, "tank/b", zfs.SendOptions{})
	if len(p.Blocked) != 0 || !strings.Contains(preview(p), "arrives decrypted") {
		t.Errorf("decrypted: %v\n%s", p.Blocked, preview(p))
	}
}

// A target changed since the common snapshot is refused, naming the
// rollback that would allow it; nothing is held or sent.
func TestTransferRefusesAChangedTarget(t *testing.T) {
	r := transferReader()
	r.targets["tank/b"] = zfs.Target{Name: "tank/b", Exists: true, Points: []zfs.GUIDPoint{{Name: "tank/b@s1", GUID: 11, CreateTXG: 9}, {Name: "tank/b@mine", GUID: 99, CreateTXG: 10}}}
	r.props["tank/b"] = map[string]string{"written@s1": "4096"}
	p, err := Builder{R: r}.Transfer(t.Context(), []string{"tank/a@s2"}, "tank/b", zfs.SendOptions{})
	if err != nil || len(p.Streams) != 0 || len(p.Steps) != 0 || len(p.Blocked) != 2 || !strings.Contains(p.Blocked[1], "destroying tank/b@mine") {
		t.Errorf("%v, blocked %v", err, p.Blocked)
	}
}

func TestTransferRefusesWhatItCannotSend(t *testing.T) {
	b := Builder{R: transferReader()}
	if _, err := b.Transfer(t.Context(), []string{"tank/a@s1"}, "tank/a", zfs.SendOptions{}); err == nil {
		t.Error("into itself")
	}
	if _, err := b.Transfer(t.Context(), []string{"tank/a@s1", "tank/c@s1"}, "tank/b", zfs.SendOptions{}); err == nil {
		t.Error("two datasets")
	}
}

// A saved transfer is built again from its parameters.
func TestTransferFromParams(t *testing.T) {
	b := Builder{R: transferReader()}
	p, err := b.Transfer(t.Context(), []string{"tank/a@s1"}, "tank/b", zfs.SendOptions{Compressed: true})
	if err != nil {
		t.Fatal(err)
	}
	again, err := b.Build(t.Context(), mutate.Transfer, p.Params)
	if err != nil || len(again.Streams) != 1 || again.Streams[0].Send.String() != "zfs send -c -- tank/a@s1" {
		t.Errorf("%+v, %v", again, err)
	}
}

func TestReceiveAbort(t *testing.T) {
	r := transferReader()
	r.targets["tank/b"] = zfs.Target{Name: "tank/b", Exists: true}
	p, err := Builder{R: r}.ReceiveAbort(t.Context(), "tank/b")
	if err != nil || len(p.Blocked) != 1 || !strings.Contains(p.Blocked[0], "no partly received stream") {
		t.Errorf("nothing to abort: %v, %v", p.Blocked, err)
	}
	r.targets["tank/b"] = zfs.Target{Name: "tank/b", Exists: true, ResumeToken: "1-ab-cd-ef", Points: []zfs.GUIDPoint{{Name: "tank/b@s1", GUID: 11}}}
	p, err = Builder{R: r}.ReceiveAbort(t.Context(), "tank/b")
	if err != nil || len(p.Blocked) != 0 || p.Steps[0].String() != "zfs receive -A -- tank/b" ||
		p.Preview.Destroys[0].Raw() != "tank/b/%recv" || mutate.TierOf(p) != mutate.Medium {
		t.Errorf("incremental: %+v, %v", p, err)
	}
	r.targets["tank/c"] = zfs.Target{Name: "tank/c", Exists: true, ResumeToken: "1-ab-cd-ef"}
	p, err = Builder{R: r}.ReceiveAbort(t.Context(), "tank/c")
	if err != nil || p.Preview.Destroys[0].Raw() != "tank/c" || mutate.TierOf(p) != mutate.High {
		t.Errorf("full: %+v, %v", p, err)
	}
	again, err := Builder{R: r}.Build(t.Context(), mutate.ReceiveAbort, p.Params)
	if err != nil || mutate.TierOf(again) != mutate.High {
		t.Errorf("from params: %+v, %v", again, err)
	}
}

// Into another host: the target is read there, the plan names the host
// it receives on, and a saved plan keeps it.
func TestTransferToAnotherHost(t *testing.T) {
	there := &fakeReader{targets: map[string]zfs.Target{"backup": {Name: "backup", Exists: true}}, props: map[string]map[string]string{"backup": {"available": "10737418240"}}}
	b := Builder{R: transferReader()}
	if _, err := b.TransferTo(t.Context(), []string{"tank/a@s1"}, "nas", "backup/a", zfs.SendOptions{}); err == nil {
		t.Error("a host without Hosts")
	}
	b.Hosts = func(_ context.Context, name string) (zfs.TransferTarget, error) {
		if name != "nas" {
			return nil, errors.New("no host " + name)
		}
		return there, nil
	}
	p, err := b.TransferTo(t.Context(), []string{"tank/a@s1"}, "nas", "backup/a", zfs.SendOptions{})
	if err != nil || len(p.Blocked) != 0 || p.ReceiveHost != "nas" || !strings.Contains(p.Summary, "on nas") ||
		!strings.Contains(preview(p), "write-mode lock") || p.Streams[0].Receive.String() != "zfs receive -u -s -- backup/a" {
		t.Fatalf("%+v, %v", p, err)
	}
	if _, ok := p.Baseline["backup/a"]; ok {
		t.Error("the target is identified on the sending host")
	}
	again, err := b.Build(t.Context(), mutate.Transfer, p.Params)
	if err != nil || again.ReceiveHost != "nas" {
		t.Errorf("from params: %+v, %v", again, err)
	}
	// The same name as the source is fine on another host.
	if _, err := b.TransferTo(t.Context(), []string{"tank/a@s1"}, "nas", "tank/a", zfs.SendOptions{}); err != nil {
		t.Errorf("same name elsewhere: %v", err)
	}
}

// Without root, the target (or its parent) must grant receive, or
// receive:append, with create and mount.
func TestTransferNeedsDelegatedReceive(t *testing.T) {
	grants := map[string]bool{"create": true, "mount": true}
	b := Builder{R: transferReader(), Unprivileged: true, Permits: func(_ context.Context, ds string) (map[string]bool, error) {
		if ds != "tank" {
			t.Errorf("permissions read on %s", ds)
		}
		return grants, nil
	}}
	p, err := b.Transfer(t.Context(), []string{"tank/a@s1"}, "tank/b", zfs.SendOptions{})
	if err != nil || len(p.Blocked) != 1 || !strings.Contains(p.Blocked[0], "delegated receive on tank") {
		t.Errorf("without receive: %v, %v", p.Blocked, err)
	}
	grants["receive:append"] = true
	p, err = b.Transfer(t.Context(), []string{"tank/a@s1"}, "tank/b", zfs.SendOptions{})
	if err != nil || len(p.Blocked) != 0 {
		t.Errorf("with receive:append: %v, %v", p.Blocked, err)
	}
}
