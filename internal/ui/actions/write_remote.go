// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package actions

import (
	"context"
	"time"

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
