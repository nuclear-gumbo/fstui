// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_integration && !fstui_nowrite

package zfs_test

import (
	"errors"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/zfs"

	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/testpool"
)

// Where root mounts is part of what a plan is checked against just
// before it runs: someone with delegated rights changing a mountpoint
// after the preview stops the plan (v0.9.5, A1).
func TestIntegrationMountRecheckSeesMountpoint(t *testing.T) {
	p := testpool.New(t, "", 1)
	p.CreateFilesystem("u")
	b, pl, _, _ := writeSetup(t)
	un, err := b.Unmount(t.Context(), p.Name+"/u", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pl.Run(t.Context(), un); err != nil {
		t.Fatal(err)
	}
	pn, err := b.Mount(t.Context(), p.Name+"/u")
	if err != nil || len(pn.Blocked) != 0 {
		t.Fatalf("plan %+v, %v", pn, err)
	}
	p.SetProperty("u", "mountpoint", "/var/tmp/fstui-test/elsewhere")
	var changed *mutate.StateChangedError
	if _, err := pl.Run(t.Context(), pn); !errors.As(err, &changed) {
		t.Fatalf("Run = %v, want StateChangedError", err)
	}
}

// The same for a new filesystem, which mounts where its parent says.
func TestIntegrationCreateRecheckSeesParentMountpoint(t *testing.T) {
	p := testpool.New(t, "", 1)
	p.CreateFilesystem("u")
	b, pl, _, _ := writeSetup(t)
	pn, err := b.DatasetCreate(t.Context(), p.Name+"/u/new", nil)
	if err != nil || len(pn.Blocked) != 0 {
		t.Fatalf("plan %+v, %v", pn, err)
	}
	p.SetProperty("u", "mountpoint", "/var/tmp/fstui-test/elsewhere")
	var changed *mutate.StateChangedError
	if _, err := pl.Run(t.Context(), pn); !errors.As(err, &changed) {
		t.Fatalf("Run = %v, want StateChangedError", err)
	}
}

// On real ZFS, a dataset at its quota has available space the quota
// decides, and AvailableLimit says so; one under it does not.
func TestIntegrationAvailableLimit(t *testing.T) {
	p := testpool.New(t, "", 1)
	p.CreateFilesystem("capped")
	p.CreateFilesystem("free")
	p.SetProperty("capped", "quota", "64M")
	tools, err := execute.Resolve(execute.ZFS, execute.Zpool)
	if err != nil {
		t.Fatal(err)
	}
	all, err := zfs.NewReader(execute.NewRunner(tools)).Datasets(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range all {
		prop, limit, ok := d.AvailableLimit()
		switch d.Name {
		case p.Name + "/capped":
			if !ok || prop != "quota" || limit != 64<<20 {
				t.Errorf("capped: %q %d %v", prop, limit, ok)
			}
		case p.Name + "/free":
			if ok {
				t.Errorf("free: limited by %s", prop)
			}
		}
	}
}
