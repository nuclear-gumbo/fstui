// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_integration

package btrfs_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
	"github.com/nuclear-gumbo/fstui/internal/testbtrfs"
)

// Each device's size and node, as root and as another user: the ioctl
// asks for no privilege (fs/btrfs/ioctl.c, btrfs_ioctl_dev_info).
func TestIntegrationDeviceInfo(t *testing.T) {
	fs := testbtrfs.New(t, "raid1", 2)
	fs.Write("f", 32<<20)
	fs.Sync()
	root, err := btrfs.DeviceInfo(fs.UUID(), fs.Mount, []uint64{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(root) != 2 {
		t.Fatalf("%+v", root)
	}
	for id, d := range root {
		if d.Size != 1<<30 || d.Allocated == 0 || d.Allocated > d.Size || !strings.HasPrefix(d.Path, "/dev/loop") {
			t.Errorf("device %d: %+v", id, d)
		}
	}
	out, err := testbtrfs.AsNobody(t, "^TestHelperDeviceInfoAsUser$", "FSTUI_LIST_MOUNT="+fs.OpenToAll(), "FSTUI_LIST_UUID="+fs.UUID())
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var user map[uint64]btrfs.DevInfo
	if err := json.Unmarshal(jsonLine(out), &user); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for id, d := range root {
		if user[id] != d {
			t.Errorf("device %d: as nobody %+v, as root %+v", id, user[id], d)
		}
	}
	// Through the reader: the space left to allocate.
	r := btrfs.NewReader()
	fss, err := r.Filesystems(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fss {
		if f.UUID != fs.UUID() {
			continue
		}
		size, ok := f.Size()
		free, ok2 := f.Unallocated()
		if !ok || !ok2 || size != 2<<30 || free == 0 || free >= size {
			t.Errorf("size %d %v, unallocated %d %v", size, ok, free, ok2)
		}
		return
	}
	t.Error("the filesystem was not read")
}

// TestHelperDeviceInfoAsUser runs only as the child the test above
// starts as nobody.
func TestHelperDeviceInfoAsUser(t *testing.T) {
	mount := os.Getenv("FSTUI_LIST_MOUNT")
	if mount == "" {
		t.Skip("a helper")
	}
	info, err := btrfs.DeviceInfo(os.Getenv("FSTUI_LIST_UUID"), mount, []uint64{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(info)
	_, _ = os.Stdout.Write(append([]byte("\n{"), append(b[1:], '\n')...))
}

// A mount path that leads to another filesystem than the one meant is
// refused: the owner of a directory on the path could have swapped it.
func TestIntegrationOtherFilesystemRefused(t *testing.T) {
	fs := testbtrfs.New(t, "single", 1)
	other := "00000000-0000-4000-8000-000000000000"
	if _, err := btrfs.DeviceInfo(other, fs.Mount, []uint64{1}); err == nil || !strings.Contains(err.Error(), "not "+other) {
		t.Errorf("device info: %v", err)
	}
	if _, err := btrfs.ListSubvolumes(other, fs.Mount, "/"); err == nil {
		t.Error("subvolumes listed through another filesystem's mount")
	}
	if _, err := btrfs.DeviceInfo(fs.UUID(), fs.Mount, []uint64{1}); err != nil {
		t.Errorf("its own: %v", err)
	}
}
