// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

// Package btrfsactions is the change menu of a Btrfs filesystem: scrubs
// and balances. It is linked only into builds with both the Btrfs
// backend and the write module.
package btrfsactions

import (
	"context"
	"strconv"
	"strings"
	"sync"

	"github.com/nuclear-gumbo/fstui/internal/btrfs/plan"
	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/actions"
)

// Backend is the ui.Target backend of the Btrfs views.
const Backend = "btrfs"

// Offers are the changes to a Btrfs filesystem the views select, with
// the scrub and balance settings of settings (read when a menu opens,
// so a saved change applies). Other selections get none.
func Offers(b plan.Builder, settings *config.Config) func(ui.Target) (string, []actions.Offer) {
	return func(t ui.Target) (string, []actions.Offer) {
		if t.Backend != Backend || t.Kind != "filesystem" || len(t.Names) != 1 {
			return "", nil
		}
		return "Btrfs filesystem", offers(b, *settings, t.Names[0])
	}
}

func offers(b plan.Builder, c config.Config, uuid string) []actions.Offer {
	// One read answers every offer's check.
	avail := sync.OnceValues(func() (map[mutate.Op]string, error) {
		return b.Availability(context.Background(), uuid)
	})
	check := func(op mutate.Op) func(context.Context) string {
		return func(context.Context) string {
			reasons, err := avail()
			if err != nil {
				return err.Error()
			}
			return reasons[op]
		}
	}
	build := func(op mutate.Op, fixed map[string]string) actions.Build {
		return func(ctx context.Context, values map[string]string) (*mutate.Plan, error) {
			params := map[string]string{plan.ParamUUID: uuid}
			for k, v := range fixed {
				params[k] = v
			}
			for k, v := range values {
				params[k] = strings.TrimSpace(v)
			}
			return b.Build(ctx, op, params)
		}
	}
	offer := func(key, name string, op mutate.Op, fixed map[string]string, fields ...actions.Field) actions.Offer {
		return actions.Offer{Key: key, Name: name, Op: op, Fields: fields, Build: build(op, fixed), Check: check(op)}
	}
	scrub := map[string]string{plan.ParamPriority: c.Btrfs.ScrubPriority}
	readOnly := actions.Field{Name: plan.ParamReadOnly, Label: "Check Only, Repair Nothing", Switch: true, Default: strconv.FormatBool(c.Btrfs.ScrubReadOnly)}
	data, meta := first(c.Btrfs.BalanceData), first(c.Btrfs.BalanceMetadata)
	devCheck := func(context.Context) string {
		reasons, err := avail()
		if err != nil {
			return err.Error()
		}
		if why := reasons[mutate.BtrfsScrubStart]; why != "" && !strings.Contains(why, "one device at a time") {
			return why
		}
		return ""
	}
	device := offer("d", "Scrub One Device", mutate.BtrfsScrubStart, scrub,
		actions.Field{Name: plan.ParamDevice, Label: "Device ID (the Devices view lists them)"}, readOnly)
	device.Check = devCheck
	return []actions.Offer{
		offer("s", "Scrub", mutate.BtrfsScrubStart, scrub, readOnly),
		device,
		offer("r", "Resume the Scrub", mutate.BtrfsScrubResume, scrub),
		offer("c", "Cancel the Scrub", mutate.BtrfsScrubCancel, nil),
		offer("b", "Balance Nearly Empty Block Groups", mutate.BtrfsBalanceStart, nil,
			actions.Field{Name: plan.ParamData, Label: "Data at Most This Full (%; steps " + c.Btrfs.BalanceData + ")", Default: data},
			actions.Field{Name: plan.ParamMetadata, Label: "Metadata at Most This Full (%; steps " + c.Btrfs.BalanceMetadata + ")", Default: meta}),
		offer("p", "Pause the Balance", mutate.BtrfsBalancePause, nil),
		offer("R", "Resume the Balance", mutate.BtrfsBalanceResume, nil),
		offer("C", "Cancel the Balance", mutate.BtrfsBalanceCancel, nil),
	}
}

// first is the first of the usage steps, the one to start with.
func first(steps string) string {
	f := strings.Fields(steps)
	if len(f) == 0 {
		return "0"
	}
	return f[0]
}
