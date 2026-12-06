// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package actions

import (
	"context"
	"errors"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/mutate"

	tea "charm.land/bubbletea/v2"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/ui"
)

// remoteLockTimeout bounds taking the lock on another host.
const remoteLockTimeout = 30 * time.Second

// enableRemote takes the host's lock, copies audit records to its
// syslog, and switches to write mode until the lock is released or
// lost.
func (s *Session) enableRemote() error {
	ctx, cancel := context.WithTimeout(context.Background(), remoteLockTimeout)
	defer cancel()
	l, err := s.remote.Lock(ctx, s.remoteLock)
	if err != nil {
		return err // it names the host
	}
	s.mu.Lock()
	s.lock = l
	s.audit.CopyTo(s.remote.Syslog)
	s.mode.Set(execute.Write)
	s.mu.Unlock()
	go s.watchLock(l)
	return nil
}

// watchLock ends write mode when the session holding l ends while it is
// still write mode's lock: from then on another fstui may take it, so
// this one must not change the host.
func (s *Session) watchLock(l *execute.RemoteLock) {
	<-l.Lost()
	s.mu.Lock()
	lost := s.lock == releaser(l)
	if lost {
		s.mode.Set(execute.ReadOnly)
		s.lock = nil
		s.audit.CopyTo(nil)
	}
	s.mu.Unlock()
	if !lost {
		return // released by W or on exit
	}
	host := termtext.New(s.remote.Destination()).Display()
	select {
	case s.events <- tea.Batch(modeCmd(s.ModeWord()), open(NewMessage("Write Mode Ended",
		"The ssh connection that held the write-mode lock on "+host+" ended, so fstui is read-only again: "+
			"another fstui may now change that host. Press W to switch back."))):
	default: // one report is waiting already
	}
}

// Watch implements ui.Watcher.
func (s *Session) Watch() tea.Cmd {
	return func() tea.Msg { return ui.WatchMsg{Then: <-s.events} }
}

// peer reaches a transfer's receiving host for as long as it runs: it
// holds that host's write-mode lock, as a session there would, so no
// other fstui changes it meanwhile, and copies each record of the steps
// there to its syslog.
func (s *Session) peer(hosts func(ctx context.Context, name string) (*execute.Remote, string, error)) func(context.Context, string) (mutate.Peer, error) {
	return func(ctx context.Context, name string) (mutate.Peer, error) {
		ctx, cancel := context.WithTimeout(ctx, remoteLockTimeout)
		defer cancel()
		rem, lockPath, err := hosts(ctx, name)
		if err != nil {
			return mutate.Peer{}, err
		}
		l, err := rem.Lock(ctx, lockPath)
		if err != nil {
			return mutate.Peer{}, err // it names the host
		}
		m := execute.NewRemoteMutator(rem, s.mode, peerRecorder{s: s, on: rem.Syslog})
		return mutate.Peer{Mutator: m, Release: l.Release, Lost: l.Lost()}, nil
	}
}

// peerRecorder is the session's audit log, with each record also copied
// to the syslog of the host the step runs on.
type peerRecorder struct {
	s  *Session
	on func(string) error
}

func (r peerRecorder) Record(ev execute.StepEvent) error {
	r.s.mu.Lock()
	l := r.s.audit
	r.s.mu.Unlock()
	if l == nil {
		return errors.New("the audit log is not open")
	}
	return l.RecordOn(ev, r.on)
}
