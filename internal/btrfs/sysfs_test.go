// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/nuclear-gumbo/fstui/internal/recordings"
)

// recorded is testdata/btrfs/6.14 (scripts/capture-btrfs.sh).
const recorded = "../../testdata/btrfs/6.14"

// scenarioFiles is every file of a recorded scenario, by path within it.
func scenarioFiles(t *testing.T, scenario string) map[string][]byte {
	t.Helper()
	files, err := recordings.Scenario(os.DirFS(recorded), scenario)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func recording(t *testing.T, scenario, name string) string {
	t.Helper()
	b, ok := scenarioFiles(t, scenario)[name]
	if !ok {
		t.Fatalf("%s has no %s", scenario, name)
	}
	return string(b)
}

// scenarioSys is a scenario's /sys/fs/btrfs: its recorded sysfs files
// under the filesystem's UUID, and the device links the capture listed.
func scenarioSys(t *testing.T, scenario string) (fstest.MapFS, string) {
	t.Helper()
	uuid := strings.TrimSpace(recording(t, scenario, "uuid.txt"))
	m := fstest.MapFS{}
	for name, b := range scenarioFiles(t, scenario) {
		if rel, ok := strings.CutPrefix(name, "sysfs/"); ok {
			m[uuid+"/"+rel] = &fstest.MapFile{Data: b}
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(recording(t, scenario, "sysfs-devices.txt")), "\n") {
		node, _, _ := strings.Cut(line, " ")
		m[uuid+"/devices/"+node] = &fstest.MapFile{Mode: fs.ModeSymlink}
	}
	m["features/raid1c34"] = &fstest.MapFile{Data: []byte("0\n")} // the kernel's own features
	return m, uuid
}

func readScenario(t *testing.T, scenario string) Filesystem {
	t.Helper()
	sys, uuid := scenarioSys(t, scenario)
	fss, err := ReadFilesystems(sys)
	if err != nil || len(fss) != 1 || fss[0].UUID != uuid {
		t.Fatalf("%s: %+v, %v", scenario, fss, err)
	}
	mounts, err := ParseMountinfo(recording(t, scenario, "mountinfo.txt"))
	if err != nil {
		t.Fatal(err)
	}
	AttachMounts(fss, mounts, nil)
	return fss[0]
}

// The space sysfs gives is what btrfs filesystem df reported at the same
// moment: two sources, one answer.
func TestReadFilesystemRAID1(t *testing.T) {
	f := readScenario(t, "raid1")
	if f.Label.Raw() != "fstuitest_capraid1" || len(f.Devices) != 2 || len(f.Nodes) != 2 || f.Exclusive != "none" ||
		len(f.Missing) != 0 || len(f.Mounts) != 1 {
		t.Fatalf("%+v", f)
	}
	for _, d := range f.Devices {
		if d.Missing || !d.Writeable || !d.HasErrors || d.Errors.Total() != 0 {
			t.Errorf("device %+v", d)
		}
	}
	var df struct {
		DF []struct {
			Type    string `json:"bg-type"`
			Profile string `json:"bg-profile"`
			Total   uint64 `json:"total"`
			Used    uint64 `json:"used"`
		} `json:"filesystem-df"`
	}
	if err := json.Unmarshal([]byte(recording(t, "raid1", "filesystem-df.txt")), &df); err != nil {
		t.Fatal(err)
	}
	for _, row := range df.DF {
		var a Allocation
		switch row.Type {
		case "Data":
			a = f.Space.Data
		case "Metadata":
			a = f.Space.Metadata
		case "System":
			a = f.Space.System
		case "GlobalReserve":
			if f.Space.GlobalReserve != row.Total || f.Space.GlobalReserveUsed != row.Used {
				t.Errorf("reserve: sysfs %d used %d, df %+v", f.Space.GlobalReserve, f.Space.GlobalReserveUsed, row)
			}
			continue
		default:
			continue
		}
		if a.Total != row.Total || a.Used != row.Used || len(a.Profiles) != 1 || !strings.EqualFold(a.Profiles[0].Profile, row.Profile) {
			t.Errorf("%s: sysfs %+v, df %+v", row.Type, a, row)
		}
	}
}

func TestReadFilesystemStates(t *testing.T) {
	deg := readScenario(t, "degraded")
	if !deg.Degraded() || len(deg.Devices) != 2 || !deg.Devices[1].Missing || deg.Devices[0].Missing {
		t.Errorf("degraded: %+v", deg)
	}
	if p := readScenario(t, "balance-paused"); p.Exclusive != "balance paused" {
		t.Errorf("paused: %q", p.Exclusive)
	}
	if r := readScenario(t, "balance-running"); r.Exclusive != "balance" {
		t.Errorf("running: %q", r.Exclusive)
	}
	two := readScenario(t, "two-profiles")
	if len(two.Space.Data.Profiles) != 2 {
		t.Errorf("two profiles: %+v", two.Space.Data.Profiles)
	}
	meta := readScenario(t, "raid5meta")
	if len(meta.Space.Metadata.Profiles) != 1 || meta.Space.Metadata.Profiles[0].Profile != "raid5" {
		t.Errorf("raid5 metadata: %+v", meta.Space.Metadata.Profiles)
	}
}

// A kernel without error_stats (before 5.14) gives devices without
// counters, noted as missing, not zero errors.
func TestReadFilesystemOlderKernel(t *testing.T) {
	sys, uuid := scenarioSys(t, "single")
	for name := range sys {
		if strings.HasSuffix(name, "/error_stats") || strings.HasSuffix(name, "/exclusive_operation") || strings.HasSuffix(name, "/writeable") {
			delete(sys, name)
		}
	}
	f, err := ReadFilesystem(mustSub(t, sys, uuid), uuid)
	if err != nil || f.Devices[0].HasErrors || !f.Devices[0].Writeable || len(f.Missing) != 3 || f.Exclusive != "" {
		t.Errorf("%+v, %v", f, err)
	}
}

func mustSub(t *testing.T, sys fs.FS, dir string) fs.FS {
	t.Helper()
	s, err := fs.Sub(sys, dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A value that is not a number is an error, never a zero.
func TestReadFilesystemRefusesGarbage(t *testing.T) {
	sys, uuid := scenarioSys(t, "single")
	sys[uuid+"/allocation/data/bytes_used"] = &fstest.MapFile{Data: []byte("lots\n")}
	if _, err := ReadFilesystem(mustSub(t, sys, uuid), uuid); err == nil {
		t.Error("accepted")
	}
	for _, s := range []string{"write_errs 1\n", "write_errs x\nread_errs 0\nflush_errs 0\ncorruption_errs 0\ngeneration_errs 0\n"} {
		if _, err := ParseErrorStats(s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
	e, err := ParseErrorStats("write_errs 1\nread_errs 2\nflush_errs 3\ncorruption_errs 4\ngeneration_errs 5\nnew_errs 9\n")
	if err != nil || e.Total() != 15 {
		t.Errorf("%+v, %v", e, err)
	}
}

func TestParseMountinfo(t *testing.T) {
	line := `40 1 0:33 /home /srv/a\040b rw,relatime shared:1 - btrfs /dev/mapper/x rw,degraded,subvolid=256,subvol=/home` + "\n" +
		"41 1 0:34 / /boot ro shared:2 - ext4 /dev/sda1 rw\n"
	ms, err := ParseMountinfo(line)
	if err != nil || len(ms) != 1 {
		t.Fatalf("%+v, %v", ms, err)
	}
	m := ms[0]
	if m.Point.Raw() != "/srv/a b" || m.Subvolume.Raw() != "/home" || m.SubvolumeID != 256 || !m.Degraded || m.Source != "/dev/mapper/x" {
		t.Errorf("%+v", m)
	}
	if _, err := ParseMountinfo("garbage\n"); err == nil {
		t.Error("garbage accepted")
	}
	// A label with no-break spaces, which the kernel does not escape,
	// stays one path: neither a separator nor a forged btrfs mount.
	nb := "\u00a0"
	forged := "42 1 0:35 / /run/media/u/x" + nb + "-" + nb + "btrfs" + nb + "/dev/sdb" + nb + "rw,degraded rw shared:3 - vfat /dev/sdc1 rw\n"
	ms, err = ParseMountinfo(line + forged)
	if err != nil || len(ms) != 1 || ms[0].Point.Raw() != "/srv/a b" {
		t.Errorf("forged: %+v, %v", ms, err)
	}
}

// A host's sysfs as grep -rs ” prints it reads as the recording does.
func TestDumpFS(t *testing.T) {
	sys, uuid := scenarioSys(t, "raid1")
	var dump strings.Builder
	var links []string
	for name, f := range sys {
		if f.Mode&fs.ModeSymlink != 0 {
			links = append(links, path.Base(name))
			continue
		}
		for _, l := range strings.Split(strings.TrimSuffix(string(f.Data), "\n"), "\n") {
			dump.WriteString(SysRoot + "/" + name + ":" + l + "\n")
		}
	}
	dump.WriteString("/etc/passwd:root:x:0:0\n/sys/fs/btrfs/../x:y\n")
	got, err := ReadFilesystems(DumpFS([]byte(dump.String()), map[string][]string{uuid: links}))
	want, err2 := ReadFilesystems(sys)
	if err != nil || err2 != nil || len(got) != 1 {
		t.Fatalf("%v, %v, %d", err, err2, len(got))
	}
	if fmt.Sprint(got[0]) != fmt.Sprint(want[0]) {
		t.Errorf("dump:\n%+v\nrecording:\n%+v", got[0], want[0])
	}
	empty, err := ReadFilesystems(DumpFS(nil, nil))
	if err != nil || len(empty) != 0 {
		t.Errorf("%v, %v", empty, err)
	}
}
