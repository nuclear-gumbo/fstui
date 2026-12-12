// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo && !fstui_nowrite

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/pflag"

	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/drive"
)

// The interface as a person meets it: the demo build, made by the same
// build as fstui, driven by keys, clicks and the wheel. Settings, state
// and write mode's files go to the test's own directories.

// demoUI starts the demo at 120x40.
func demoUI(t *testing.T) *drive.Driver {
	t.Helper()
	return demoUIOn(t, ui.HostEntry{})
}

// demoUIOn starts the demo showing host, a node of its cluster, or this
// machine.
func demoUIOn(t *testing.T, host ui.HostEntry) *drive.Driver {
	t.Helper()
	home := t.TempDir()
	for _, dir := range []string{"config", "state", "run"} {
		if err := os.Mkdir(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(home, "run"))
	wf := addWriteFlags(pflag.NewFlagSet("test", pflag.ContinueOnError))
	m, _, cleanup, err := build(launch{}, host, wf, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	return drive.New(t, m, 120, 40)
}

// writeMode switches to write mode with two clicks on Switch, after the
// confirmation's grace period: clicks in it are dropped, as keys are.
func writeMode(d *drive.Driver) {
	d.Key("W").Shows("Switch to Write Mode").Wait(2 * time.Second)
	d.Click(" Switch ").Click(" Switch ").Shows("WRITE")
}

// choose picks an offer in the open menu with the mouse: one click when
// it is selected already, two when it is not.
func choose(d *drive.Driver, offer string) {
	d.Click(offer)
	if strings.Contains(d.Screen(), "Changes:") {
		d.Click(offer)
	}
}

// Every view opens by its number and by a click on its name.
func TestUIViews(t *testing.T) {
	d := demoUI(t)
	for _, v := range []struct{ key, title string }{
		{"1", "Pools"},
		{"2", "Datasets"},
		{"3", "Snapshots"},
		{"4", "Volumes"},
		{"5", "Performance"},
		{"6", "Filesystems"},
		{"7", "Events"},
		{"8", "Plans"},
		{"9", "Config"},
		{"0", "Health"},
	} {
		d.Key(v.key).Shows("╭─" + v.title)
	}
	for _, name := range []string{"Datasets", "Snapshots", "Config", "Pools"} {
		d.Click(name).Shows("╭─" + name)
	}
	d.Key("5").Shows("ARC").Key("l").Shows("I/O").Click(" ARC ").Shows("hit ratio")
}

// A snapshot made with the mouse alone, from the menu to the result.
func TestUISnapshotByMouse(t *testing.T) {
	d := demoUI(t)
	d.Key("2")
	writeMode(d)
	choose(d.Key("a").Shows("Changes:"), "Create Snapshot")
	d.Shows("See What It Does")
	d.Click("See What It Does").Shows(" Cancel ").Wait(2 * time.Second)
	d.Click(" Create ").Shows("Done (demo).").Click("esc closes").Lacks("esc closes")
}

// A pool's detail tabs by click, and its windows: the change menu (a
// click outside closes it), the new pool and import forms (Cancel), and
// a device's replacement picker as far as the confirmation (Cancel).
func TestUIPools(t *testing.T) {
	d := demoUI(t)
	d.Key("1").Click("vault").Shows("╭─vault")
	for _, tab := range []string{"Topology", "Capacity", "Properties", "Features", "History", "Tune"} {
		d.Click(tab)
	}
	d.Click("Topology").Key("?").Shows("╭─Keys").Key("esc").Lacks("╭─Keys")
	writeMode(d)
	d.Key("a").Shows("Changes: /dev/disk/by-id/ata-DEMO_VAULT_A in vault")
	choose(d, "r  Replace It")
	// The demo's vault has a checkpoint, so the replacement is blocked
	// and the window says so.
	d.Shows("The new device:").Click("See What It Does").Shows("Blocked: vault has a checkpoint").Click("esc closes").Lacks("Blocked:")
	d.Click("Capacity").Key("a").Shows("Changes: vault").ClickAt(1, 38).Lacks("Changes:")
	choose(d.Key("a"), "N  Create a New Pool")
	d.Shows("Create a New Pool")
	d.Click(" Cancel ").Lacks("Create a New Pool")
	choose(d.Key("a"), "I  Import a Pool")
	d.Shows("Import a Pool")
	d.Click(" Cancel ").Lacks("Import a Pool")
}

// A dataset's properties by mouse: a value from a list, to the
// confirmation and Cancel; the window closes on a click outside.
func TestUIProperties(t *testing.T) {
	d := demoUI(t)
	d.Key("2")
	writeMode(d)
	choose(d.Key("a"), "e  Properties")
	d.Shows("Properties: archive")
	d.Click("atime").Click("atime").Shows("to:")
	d.Wheel(true).Wheel(false)
	d.Click("off").Click("off").Shows(" Cancel ").Click(" Cancel ")
	d.Shows("Properties: archive").ClickAt(1, 38).Lacks("Properties: archive")
}

// The snapshot windows: what changed since a snapshot, and the send
// size with its options switched by clicks.
func TestUISnapshotWindows(t *testing.T) {
	d := demoUI(t)
	d.Key("3").Key("j").Key("=").Shows("Changed Since").Click("esc closes").Lacks("Changed Since")
	d.Key("e").Shows("Send Size").Click("c compressed").Shows("c compressed: on").Click("w raw").Shows("w raw: on")
	d.ClickAt(1, 38).Lacks("Send Size")
}

// The host list: enter on this machine closes it, so does a click
// outside; two clicks on another host end the session to show it.
func TestUIHostList(t *testing.T) {
	d := demoUI(t)
	d.Key("H").Shows("╭─Hosts", "shown now").Key("enter").Lacks("╭─Hosts")
	d.Key("H").ClickAt(1, 38).Lacks("╭─Hosts")
	d.Key("H").Wait(time.Second).Click("pve2").Click("pve2")
	if next, ok := d.Model().Next(); !d.Quit() || !ok || next.Name != "pve2" {
		t.Errorf("quit %v, next %+v %v", d.Quit(), next, ok)
	}
}

// Settings by mouse: a group, a setting changed by two clicks, its
// review and Keep the Old File; the key file picker; a host added by
// mouse and written.
func TestUIConfig(t *testing.T) {
	d := demoUI(t)
	d.Key("9").Click("General").Click("Display").Click("Theme").Click("Theme").Shows("1 unsaved change")
	d.Key("p").Shows("Keep the Old File").Click("Keep the Old File").Lacks("Keep the Old File").Shows("Not saved")
	d.Key("d").Key("esc").Click("Remote Hosts").Click("Key File").Click("Key File").Shows("Type a Path")
	d.Click("Type a Path").Click("Type a Path").Lacks("Type a Path").Key("esc")
	d.Click("Hosts").Key("a").Click("Name").Type("lab").Click("Destination").Type("root@lab")
	d.Click("Key File").Shows("Type a Path").Click("Type a Path").Click("Type a Path").Lacks("Type a Path")
	d.Click(" Done ").Shows("+ hosts:").Click(" Write ").Shows("Saved ")
	// The test's home is under a directory others can write to, so fstui
	// rightly does not read the file back; what was written is checked.
	b, err := os.ReadFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "fstui", "config.yaml"))
	if err != nil || !strings.Contains(string(b), "destination: root@lab") {
		t.Errorf("config.yaml: %q, %v", b, err)
	}
}

// The Btrfs views, and a scrub through its form and confirmation.
func TestUIBtrfs(t *testing.T) {
	d := demoUI(t)
	d.Key("B")
	for _, v := range []struct{ key, title string }{
		{"1", "Filesystems"},
		{"2", "Subvolumes"},
		{"3", "Snapshots"},
		{"4", "Devices"},
		{"5", "Space"},
		{"6", "Maintenance"},
		{"7", "Events"},
		{"0", "Dashboard"},
	} {
		d.Key(v.key).Shows("╭─" + v.title)
	}
	d.Key("6")
	writeMode(d)
	choose(d.Key("a"), "s  Scrub")
	d.Shows("See What It Does").Click("See What It Does").Wait(2 * time.Second)
	d.Click(" Scrub ").Shows("Done (demo).").Click("esc closes").Lacks("esc closes")
	// Cancel the scrub again, which also leaves the demo as it was for the
	// next test: its state lasts as long as the test binary.
	choose(d.Key("a"), "c  Cancel the Scrub")
	d.Shows(" Go Back ").Wait(2 * time.Second).Click(" Cancel ").Click(" Cancel ").Shows("Done (demo).").Click("esc closes")
}

// A change saved for later from its confirmation, then found in the
// Plans view and in the audit log's tab.
func TestUIPlans(t *testing.T) {
	d := demoUI(t)
	d.Key("2")
	writeMode(d)
	choose(d.Key("a"), "Create Snapshot")
	d.Click("See What It Does").Wait(2 * time.Second).Key("ctrl+s").Shows("Saved in Plans").Key("esc")
	d.Key("8").Shows("╭─Plans", "saved", "Create snapshot archive@")
	d.Click("Audit Log").Shows("Audit Log")
}

// A schedule's menu, the ARC's and a volume's, each opened and closed
// by mouse; a form from each closed with Cancel.
func TestUIMenus(t *testing.T) {
	d := demoUI(t)
	d.Key("9").Click("Schedules").Shows("scrub tank")
	writeMode(d)
	d.Key("9").Key("a").Shows("Changes:").ClickAt(1, 38).Lacks("Changes:")
	d.Key("5")
	choose(d.Key("a"), "s  Set ARC Limits Now")
	d.Shows("See What It Does").Click(" Cancel ").Lacks("See What It Does")
	d.Key("4")
	choose(d.Key("a"), "z  Resize")
	d.Shows("See What It Does").Click(" Cancel ").Lacks("See What It Does")
}

// fstui check is put on a schedule with the mouse alone: a click selects
// it, a second opens its changes, and the unit runs check --new. The
// Config view has no Notifications or Alerts tab.
func TestUICheckSchedule(t *testing.T) {
	d := demoUI(t)
	writeMode(d)
	d.Key("9").Lacks("Notifications").Lacks("Alerts").Click("Schedules")
	d.Click("fstui check    off").Click("fstui check    off").Shows("Changes: fstui check")
	d.Click("n  On").Shows("ExecStart=/usr/bin/fstui check --new").Wait(2 * time.Second).Key("y").Key("enter")
	d.Shows("esc closes").Key("esc").Shows("fstui check    every 15m")
	choose(d.Click("fstui check    every").Shows("Changes: fstui check"), "o  Off")
	d.Wait(2 * time.Second).Key("y").Key("enter").Shows("esc closes").Key("esc").Shows("fstui check    off")
}

// File recovery: browse tank/home and its snapshots with the mouse,
// see what was deleted and changed, the temporary files hidden until
// asked, a file's versions, and restore a deleted file and a deleted
// folder, after which the view comes back with them restored.
func TestUIRecoverFiles(t *testing.T) {
	d := demoUI(t)
	writeMode(d)
	d.Key("2").Click("home").Key("R").Shows("╭─Filesystems").Shows("╭─tank/home").Shows("deleted  downloads/")
	d.Click("documents/").Click("documents/").Shows("1 deleted, 1 changed").Shows("2 temporary files hidden").Lacks(".notes.txt.swp")
	d.Key(".").Shows(".notes.txt.swp").Key(".").Lacks(".notes.txt.swp")
	d.Click("plan.odt").Click("plan.odt").Shows("plan.odt: now").Shows("@daily-1").Key("esc").Shows("deleted  report.odt")
	d.Click("report.odt").Key("a").Shows("Changes: documents/report.odt")
	choose(d, "r  Restore")
	d.Shows("cp --archive").Key("y").Key("enter").Shows("╭─Filesystems").Lacks("deleted  report.odt").Shows("0 deleted, 1 changed")
	d.Key("backspace").Shows("/tank/home").Click("downloads/").Key("a").Shows("Changes: downloads from")
	choose(d, "r  Restore")
	d.Key("y").Key("enter").Shows("╭─Filesystems").Lacks("deleted  downloads/")
}

// File recovery is in the changes of a filesystem and of a snapshot,
// besides R: where someone looking for a deleted file goes.
func TestUIRecoverFromMenus(t *testing.T) {
	d := demoUI(t)
	d.Key("2").Click("home").Key("a").Shows("f  Recover Deleted or Changed Files")
	choose(d, "f  Recover Deleted or Changed Files")
	d.Shows("╭─tank/home").Shows("deleted  downloads/")
	d.Key("3").Click("tank/home@").Key("a")
	choose(d, "f  Recover Deleted or Changed Files")
	d.Shows("╭─tank/home")
	d.Key("6").Key("esc").Key("enter").Shows("deleted  downloads/") // from the list itself
}

// File recovery on a node of the demo's cluster, as on a host over ssh:
// browse, restore, and the folder read again.
func TestUIRecoverOnNode(t *testing.T) {
	d := demoUIOn(t, ui.HostEntry{Name: "pve2"})
	writeMode(d)
	d.Key("6").Shows("╭─Filesystems").Key("enter").Shows("deleted  downloads/")
	d.Click("documents/").Click("documents/").Shows("deleted  report.odt")
	d.Click("report.odt").Key("a")
	choose(d, "r  Restore")
	d.Shows("cp --archive").Key("y").Key("enter").Lacks("deleted  report.odt").Shows("0 deleted, 1 changed")
	// Replacing: what is there now is moved aside, then restored over.
	d.Click("plan.odt").Key("a").Shows("p  Restore Replacing the Current").Lacks("nothing to replace")
	choose(d, "p  Restore Replacing the Current")
	d.Shows("before-restore-").Wait(2 * time.Second).Key("y").Key("enter").Shows("plan.odt.before-restore-")
}

// Snapshots marked with m get one change for all of them.
func TestUIMarkedSnapshots(t *testing.T) {
	d := demoUI(t)
	d.Key("3")
	writeMode(d)
	d.Key("m").Key("j").Key("m").Key("a").Shows("Changes: 2 snapshots")
	choose(d, "h  Hold All")
	d.Shows("See What It Does").Click(" Cancel ").Lacks("See What It Does")
}

// Below the least size, fstui says so instead of drawing; at 80x24 every
// view, in both sets, takes the wheel and clicks on each row.
func TestUISizes(t *testing.T) {
	drive.New(t, demoUI(t).Model(), 40, 10).Shows("fstui needs at least")
	d := drive.New(t, demoUI(t).Model(), 80, 24)
	for _, set := range []string{"Z", "B"} {
		d.Key(set)
		for _, v := range []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9"} {
			d.Key(v).Wheel(true).Wheel(true).Wheel(false)
			for y := 1; y < 22; y += 3 {
				d.ClickAt(10, y)
			}
			d.Key("esc")
		}
	}
	d.Lacks("panic")
}
