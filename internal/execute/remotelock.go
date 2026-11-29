// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package execute

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/nuclear-gumbo/fstui/internal/termtext"
)

// lockConflict is flock's exit status when another process holds the
// lock (flock -E).
const lockConflict = 75

// ErrRemoteLockHeld is returned by Lock while another fstui holds the
// host's lock, over ssh or on the host itself.
var ErrRemoteLockHeld = errors.New("another fstui is in write mode on that host")

// RemoteLock is a write-mode lock held on another host by an ssh session
// running flock: it lasts while the session does.
type RemoteLock struct {
	stdin io.WriteCloser
	done  chan struct{}
	once  sync.Once
}

// Lock takes the lock at path on the host, without waiting, as a local
// fstui takes /run/fstui.lock: flock(1) uses the same flock(2), so the
// two exclude each other. flock runs cat once it holds the lock; a line
// sent in coming back says so (flock's own messages are buffered until
// it exits). Release closes the input, cat ends, and flock lets go. A
// connection that ends releases the lock on the host too: Lost says so.
func (r *Remote) Lock(ctx context.Context, path string) (*RemoteLock, error) {
	// logger too: write mode there copies every record to its syslog.
	if err := (Probe{Paths: r.host.Paths}).Require(Flock, Logger, Cat); err != nil {
		return nil, fmt.Errorf("write mode on %s needs %w", r.host.Destination, err)
	}
	cat := r.host.Paths[Cat]
	w, err := r.host.Wrap(Argv{Tool: Flock, Options: []string{"-n", "-E", strconv.Itoa(lockConflict), path, cat}})
	if err != nil {
		return nil, err
	}
	sshPath, ok := r.run.tools.Path(SSH)
	if !ok {
		return nil, fmt.Errorf("%s: %w", SSH, ErrNotResolved)
	}
	// A verified path and an argv vector, as every command; no context:
	// the session lives as long as write mode, not one read.
	cmd := exec.Command(sshPath, w.Args()...) //nolint:gosec,noctx // see above
	cmd.Env, cmd.Dir = envFor(SSH), "/"
	var stderr limitedBuffer
	stderr.max = maxReadStderr
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("the lock on %s: %w", r.host.Destination, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("the lock on %s: %w", r.host.Destination, err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("the lock on %s: %w", r.host.Destination, err)
	}
	l := &RemoteLock{stdin: stdin, done: make(chan struct{})}
	held := make(chan bool, 1)
	go func() {
		// Lines before the echo are the login's start files talking.
		br := bufio.NewReader(&io.LimitedReader{R: stdout, N: maxReadStderr})
		line, err := "", error(nil)
		for err == nil && line != lockEcho {
			line, err = br.ReadString('\n')
		}
		held <- line == lockEcho
		_, _ = io.Copy(io.Discard, stdout) // until the session ends
		_ = cmd.Wait()                     // its status is read below, from ProcessState
		close(l.done)
	}()
	if _, err := io.WriteString(stdin, lockEcho); err != nil {
		l.Release()
	}
	select {
	case ok := <-held:
		if ok {
			return l, nil
		}
	case <-ctx.Done():
		l.Release()
		return nil, fmt.Errorf("the lock on %s: %w", r.host.Destination, ctx.Err())
	}
	l.Release() // a session that said something else may still hold it
	<-l.done
	if code := cmd.ProcessState.ExitCode(); code == lockConflict {
		return nil, fmt.Errorf("%s: %w", r.host.Destination, ErrRemoteLockHeld)
	}
	return nil, &CommandError{Argv: Argv{Tool: Flock}, Host: r.host.Destination, ExitCode: cmd.ProcessState.ExitCode(), Stderr: termtext.New(stderr.String())}
}

// lockEcho is the line cat sends back once flock holds the lock.
const lockEcho = "fstui\n"

// Release lets go of the lock: the session's input closes, and the host
// drops the lock when cat ends.
func (l *RemoteLock) Release() {
	l.once.Do(func() { _ = l.stdin.Close() }) // a session already gone has nothing to close
}

// Lost is closed when the session ends, released or not: from then on
// the host's lock is free for others.
func (l *RemoteLock) Lost() <-chan struct{} { return l.done }

// syslogTimeout bounds copying one audit record to the host's syslog.
const syslogTimeout = 10 * time.Second

// Syslog copies an audit record to the host's syslog, as a local fstui
// copies its own: tag fstui, priority authpriv.notice.
func (r *Remote) Syslog(line string) error {
	ctx, cancel := context.WithTimeout(context.Background(), syslogTimeout)
	defer cancel()
	_, err := r.Read(ctx, Argv{Tool: Logger, Options: []string{"-t", "fstui", "-p", "authpriv.notice"}, Operands: []string{line}})
	return err
}
