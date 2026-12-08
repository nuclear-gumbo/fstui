// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package btrfsactions

import (
	"context"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/btrfs/plan"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/actions"
)

type noScrub struct{}

func (noScrub) Scrub(context.Context, string) (btrfs.ScrubStatus, error) {
	return btrfs.ScrubStatus{}, nil
}

func builder(profile string) plan.Builder {
	a := btrfs.Allocation{Profiles: []btrfs.ProfileSpace{{Profile: profile}}}
	f := btrfs.Filesystem{
		UUID: "u", Label: termtext.New("bulk"), Exclusive: "none",
		Mounts: []btrfs.Mount{{Point: termtext.New("/srv/bulk")}}, Space: btrfs.Space{Data: a, Metadata: a},
	}
	return plan.Builder{Read: func(context.Context) ([]btrfs.Filesystem, error) { return []btrfs.Filesystem{f}, nil }, Status: noScrub{}}
}

func byKey(offers []actions.Offer) map[string]actions.Offer {
	m := map[string]actions.Offer{}
	for _, o := range offers {
		m[o.Key] = o
	}
	return m
}

// The menu names the filesystem, offers only for a Btrfs filesystem, and
// on RAID5 offers a scrub one device at a time instead of the whole.
func TestOffers(t *testing.T) {
	c := config.Default()
	offers := Offers(builder("raid5"), &c)
	if _, list := offers(ui.Target{Backend: "zfs", Kind: "pool", Names: []string{"tank"}}); list != nil {
		t.Error("offers for a ZFS pool")
	}
	title, list := offers(ui.Target{Backend: Backend, Kind: "filesystem", Names: []string{"u"}, Label: "bulk"})
	if title != "bulk" || len(list) != 8 {
		t.Fatalf("%q, %d offers", title, len(list))
	}
	m := byKey(list)
	if m["s"].Check(t.Context()) == "" || m["d"].Check(t.Context()) != "" || m["b"].Check(t.Context()) != "" || m["p"].Check(t.Context()) == "" {
		t.Errorf("scrub %q, device %q, balance %q, pause %q", m["s"].Check(t.Context()), m["d"].Check(t.Context()), m["b"].Check(t.Context()), m["p"].Check(t.Context()))
	}
	if m["b"].Fields[0].Default != "0" {
		t.Errorf("balance starts at %q", m["b"].Fields[0].Default)
	}
}
