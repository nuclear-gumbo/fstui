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
	"strings"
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
	if err := (Probe{Paths: r.host.Paths}).Require(Flock, Logger, Cat, Ls); err != nil {
		return nil, fmt.Errorf("write mode on %s needs %w", r.host.Destination, err)
	}
	if err := r.privateLockFile(ctx, path); err != nil {
		return nil, err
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
	return r.lockAnswer(ctx, cmd, stdin, stdout, &stderr)
}

// lockAnswer waits for the session started as cmd to say the lock is
// held, or to end; the context bounds both.
func (r *Remote) lockAnswer(ctx context.Context, cmd *exec.Cmd, stdin io.WriteCloser, stdout io.Reader, stderr *limitedBuffer) (*RemoteLock, error) {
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
		_ = cmd.Process.Kill() // whatever it held ends with the connection
		return nil, fmt.Errorf("the lock on %s: %w", r.host.Destination, ctx.Err())
	}
	l.Release() // a session that said something else may still hold it
	select {
	case <-l.done:
	case <-ctx.Done():
		_ = cmd.Process.Kill() // ssh: the host's side ends with the connection
		<-l.done
		return nil, fmt.Errorf("%s did not confirm the lock: %w", r.host.Destination, ctx.Err())
	}
	code := cmd.ProcessState.ExitCode()
	if code == lockConflict {
		return nil, fmt.Errorf("%s: %w", r.host.Destination, ErrRemoteLockHeld)
	}
	if code == 0 {
		return nil, fmt.Errorf("%s did not confirm the lock: %w", r.host.Destination, ErrProbeOutput)
	}
	return nil, &CommandError{Argv: Argv{Tool: Flock}, Host: r.host.Destination, ExitCode: code, Stderr: termtext.New(stderr.String())}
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
// copies its own: tag fstui, priority authpriv.notice. The record goes on
// logger's input, not its command line, which any user here could read
// in ssh's /proc/PID/cmdline (and any user there in logger's).
func (r *Remote) Syslog(line string) error {
	ctx, cancel := context.WithTimeout(context.Background(), syslogTimeout)
	defer cancel()
	_, err := r.Read(ctx, Argv{Tool: Logger, Options: []string{"-t", "fstui", "-p", "authpriv.notice"}, Input: []byte(line + "\n")})
	return err
}

// ErrLockOpenToOthers is returned for a lock file on a host that others
// there can open: any of them could hold it and keep every fstui out.
var ErrLockOpenToOthers = errors.New("other users there can open it, so any of them could hold it; remove it when no fstui is in write mode")

// privateLockFile makes sure the lock file at path is a regular file of
// the login's that no one else can open, before flock uses it: flock(1)
// would create it with the login's umask, readable by all. The file is
// created with a private umask by the shell itself (no tool runs), then
// checked with ls.
func (r *Remote) privateLockFile(ctx context.Context, path string) error {
	a, err := r.host.script(lockFileScript(path))
	if err != nil {
		return err
	}
	if _, err := r.run.Read(ctx, a); err != nil {
		return r.named(Argv{Tool: SSH}, err)
	}
	res, err := r.Read(ctx, Argv{Tool: Ls, Options: []string{"-ldn"}, Operands: []string{path}})
	if err != nil {
		return err
	}
	// The last line: a login's start files may print before it.
	out := strings.TrimSpace(string(res.Stdout))
	e, _, ok := parseLs(out[strings.LastIndexByte(out, '\n')+1:])
	if !ok {
		return fmt.Errorf("%s: %w: %q", r.host.Destination, ErrProbeOutput, res.Stdout)
	}
	if !e.private(r.uid) {
		return fmt.Errorf("%s on %s (%s): %w", path, r.host.Destination, e.mode, ErrLockOpenToOthers)
	}
	return nil
}

// lockFileScript creates path, if missing, readable by its owner only.
// ">>" opens without truncating, so a lock held by another fstui is
// untouched.
func lockFileScript(path string) string { return "umask 077 && : >> " + shellQuote(path) }

// private reports whether e is a regular file of uid that no one else
// can open, with no ACL.
func (e lsEntry) private(uid int) bool {
	const modeLen = 10
	return e.mode[0] == '-' && e.uid == uid && e.mode[4:modeLen] == "------" && (len(e.mode) == modeLen || e.mode[modeLen:] == ".")
}
