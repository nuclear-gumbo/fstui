// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_integration && !fstui_nowrite

package plan_test

import (
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/btrfs/plan"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/testbtrfs"
)

// TestIntegrationRealDisk makes a single-device Btrfs on the first disk
// listed in testdata/allowed-devices.conf (empty beforehand, wiped again
// after), reads its size from the disk itself, and scrubs and balances it
// through the pipeline as fstui does.
func TestIntegrationRealDisk(t *testing.T) {
	fs := testbtrfs.OnDisk(t)
	for i := range 4 {
		fs.Write("f"+string(rune('a'+i)), 64<<20)
	}
	fs.Sync()
	b, pl, st := setup(t)
	var f btrfs.Filesystem
	fss, err := btrfs.NewReader().Filesystems(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range fss {
		if x.UUID == fs.UUID() {
			f = x
		}
	}
	size, ok := f.Size()
	free, ok2 := f.Unallocated()
	if !ok || !ok2 || size < 1<<30 || free == 0 || f.Devices[0].Info.Path != fs.Devices[0] {
		t.Fatalf("%s: size %d %v, unallocated %d %v, %+v", fs.Devices[0], size, ok, free, ok2, f.Devices)
	}
	params := map[string]string{plan.ParamUUID: fs.UUID()}
	run(t, b, pl, mutate.BtrfsScrubStart, params)
	waitFor(t, "the scrub to finish", func() bool {
		s, err := st.Scrub(t.Context(), fs.Mount)
		return err == nil && s.State == btrfs.ScrubFinished
	})
	if s, _ := st.Scrub(t.Context(), fs.Mount); s.Errors() != 0 || s.DataBytes < 256<<20 {
		t.Errorf("%+v", s)
	}
	for _, usage := range []string{"0", "50"} {
		run(t, b, pl, mutate.BtrfsBalanceStart, map[string]string{plan.ParamUUID: fs.UUID(), plan.ParamData: usage, plan.ParamMetadata: usage})
		waitFor(t, "the balance to end", func() bool {
			s, err := st.Balance(t.Context(), fs.Mount)
			return err == nil && !s.Running && !s.Paused
		})
	}
}
