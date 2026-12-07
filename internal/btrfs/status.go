// SPDX-License-Identifier: GPL-3.0-or-later

package btrfs

import (
	"context"
	"errors"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/execute"
)

// ErrNeedsRoot is returned for what only root can read: btrfs scrub
// status and balance status ask the kernel through ioctls that need
// CAP_SYS_ADMIN.
var ErrNeedsRoot = errors.New("needs root")

// StatusReader reads scrub and balance status with the btrfs command.
type StatusReader struct {
	Run *execute.Runner
	// Root is whether fstui runs as root; without it nothing is read.
	Root bool
	// Loc is the time zone btrfs prints its times in (this machine's).
	Loc *time.Location
}

// Scrub is btrfs scrub status -R of the filesystem mounted at mount.
func (s StatusReader) Scrub(ctx context.Context, mount string) (ScrubStatus, error) {
	if !s.Root {
		return ScrubStatus{}, ErrNeedsRoot
	}
	res, err := s.Run.Read(ctx, execute.Argv{Tool: execute.Btrfs, Options: []string{"scrub", "status", "-R"}, Operands: []string{mount}})
	if err != nil {
		return ScrubStatus{}, err
	}
	return ParseScrubStatus(string(res.Stdout), s.Loc)
}

// Balance is btrfs balance status of the filesystem mounted at mount.
// Its exit status 1 means a balance runs or is paused.
func (s StatusReader) Balance(ctx context.Context, mount string) (BalanceStatus, error) {
	if !s.Root {
		return BalanceStatus{}, ErrNeedsRoot
	}
	res, err := s.Run.Read(ctx, execute.Argv{Tool: execute.Btrfs, Options: []string{"balance", "status"}, Operands: []string{mount}})
	var ce *execute.CommandError
	if err != nil && (!errors.As(err, &ce) || ce.ExitCode != 1) {
		return BalanceStatus{}, err
	}
	return ParseBalanceStatus(string(res.Stdout))
}
