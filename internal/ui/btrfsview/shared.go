// SPDX-License-Identifier: GPL-3.0-or-later

package btrfsview

import (
	"context"
	"sync"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/btrfs"
)

// shareFor is how long one read serves the views that ask after it:
// they read on the same interval, and each would otherwise walk sysfs
// (on another host, over ssh) and the subvolumes again.
const shareFor = time.Second

// sharedSource is a Source whose reads the views share.
type sharedSource struct {
	src Source
	mu  sync.Mutex
	fss shared[[]btrfs.Filesystem]
	sub map[string]shared[[]btrfs.Subvolume] // by filesystem UUID
}

// shared is one read and when it was made.
type shared[T any] struct {
	at  time.Time
	v   T
	err error
}

func (s shared[T]) fresh() bool { return !s.at.IsZero() && time.Since(s.at) < shareFor }

func share(src Source) *sharedSource {
	return &sharedSource{src: src, sub: map[string]shared[[]btrfs.Subvolume]{}}
}

// Filesystems implements Source.
func (s *sharedSource) Filesystems(ctx context.Context) ([]btrfs.Filesystem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.fss.fresh() {
		v, err := s.src.Filesystems(ctx)
		s.fss = shared[[]btrfs.Filesystem]{time.Now(), v, err}
	}
	return s.fss.v, s.fss.err
}

// Subvolumes implements Source.
func (s *sharedSource) Subvolumes(ctx context.Context, f btrfs.Filesystem) ([]btrfs.Subvolume, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.sub[f.UUID]
	if !r.fresh() {
		v, err := s.src.Subvolumes(ctx, f)
		r = shared[[]btrfs.Subvolume]{time.Now(), v, err}
		s.sub[f.UUID] = r
	}
	return r.v, r.err
}
