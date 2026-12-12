// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package zfsactions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/ui"
	"github.com/nuclear-gumbo/fstui/internal/ui/actions"
	"github.com/nuclear-gumbo/fstui/internal/zfs/plan"
)

// fileOffers restore t.Path from the snapshot t names: beside what is
// there, or in its place once that is moved aside.
func fileOffers(b plan.Builder, t ui.Target, now func() time.Time) (string, []actions.Offer) {
	ds, snap, _ := strings.Cut(t.Names[0], "@")
	restore := func(replace bool) actions.Build {
		return func(ctx context.Context, _ map[string]string) (*mutate.Plan, error) {
			mnt, err := mountpoint(ctx, b, ds)
			if err != nil {
				return nil, err
			}
			return b.RestoreFile(ctx, plan.FileRestore{Mountpoint: mnt, Snapshot: snap, Rel: t.Path, Replace: replace}, now())
		}
	}
	title := termtext.New(t.Path).Display() + " from @" + termtext.New(snap).Display()
	return title, []actions.Offer{
		{Key: "r", Op: mutate.FileRestore, Name: "Restore", Build: restore(false)},
		{
			Key: "p", Op: mutate.FileRestoreReplace, Name: "Restore Replacing the Current", Build: restore(true),
			Check: func(ctx context.Context) string {
				mnt, err := mountpoint(ctx, b, ds)
				if err != nil {
					return err.Error()
				}
				if _, err := os.Lstat(filepath.Join(mnt, t.Path)); err != nil {
					return "nothing is there now to replace"
				}
				return ""
			},
		},
	}
}

// mountpoint is where ds is mounted now.
func mountpoint(ctx context.Context, b plan.Builder, ds string) (string, error) {
	props, err := b.R.Get(ctx, []string{ds}, []string{"mountpoint", "mounted"})
	if err != nil {
		return "", fmt.Errorf("reading where %s is mounted: %w", termtext.New(ds).Display(), err)
	}
	p := props[ds]
	if p["mounted"] != "yes" || !filepath.IsAbs(p["mountpoint"]) {
		return "", errors.New(termtext.New(ds).Display() + " is not mounted")
	}
	return p["mountpoint"], nil
}
