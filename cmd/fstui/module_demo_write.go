// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo && !fstui_nowrite

package main

import (
	"time"

	"github.com/nuclear-gumbo/fstui/internal/execute"

	"github.com/nuclear-gumbo/fstui/internal/demo"
	"github.com/nuclear-gumbo/fstui/internal/disks"
	"github.com/nuclear-gumbo/fstui/internal/ui/zfsactions"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
	"github.com/nuclear-gumbo/fstui/internal/zfs/plan"
)

func init() { demoWrite = demoChanges }

// demoChanges gives the demo the same changes as a real build, planned
// against its recordings and carried out on them in memory: nothing is
// run, and nothing outside the demo's own temporary files is written.
// With a node's name and destination, they are that node's, as a real
// host over ssh has them: its disks are not listed, its schedules not
// changed.
func demoChanges(cmds *demo.Commands, r *zfs.Reader, sched *demo.Schedules, node, dest string) writeHooks {
	files := demo.Files{Root: cmds.FilesRoot()}
	if node != "" {
		b := plan.Builder{R: r, NoDevices: remoteNoDevices, FileRoot: cmds.FilesRoot()}
		simulate := func(a execute.Argv, stdin []byte) (execute.Result, error) {
			if files.Handles(a) {
				return files.Apply(a, stdin)
			}
			return cmds.Apply(a, stdin)
		}
		return writeHooks{
			offers: zfsactions.ZFSOffers(b, time.Now), rebuild: b.Build, simulate: simulate,
			host: viaSSH(node, dest), simulatedOn: dest,
		}
	}
	// Pool creation lists the demo's made-up disks; it plans and previews
	// a new pool, and the demo does not carry it out.
	src := disks.Source{Run: cmds, PoolDevices: r.PoolDevices}
	b := plan.Builder{R: r, Devices: src.Devices, FileRoot: cmds.FilesRoot()}
	simulate := func(a execute.Argv, stdin []byte) (execute.Result, error) {
		if sched.Handles(a) {
			return sched.Apply(a, stdin)
		}
		if files.Handles(a) {
			return files.Apply(a, stdin)
		}
		return cmds.Apply(a, stdin)
	}
	return writeHooks{offers: zfsactions.ZFSOffers(b, time.Now), rebuild: b.Build, simulate: simulate}
}
