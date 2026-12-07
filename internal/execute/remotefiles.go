// SPDX-License-Identifier: GPL-3.0-or-later

package execute

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

// Cat and Ls read files and list directories on a remote host, for the
// readers that read the local machine's files directly (kstats, module
// parameters, Debian's scrub cron file). The probe checks them like zfs.
const (
	Cat Tool = "cat"
	Ls  Tool = "ls"
	// Grep reads a host's /sys/fs/btrfs in one call (GrepBtrfs).
	Grep Tool = "grep"
)

// maxRemoteFile is the most read of one file on a host: the files read
// there (kstats, module parameters, zed.rc, the cluster's member list)
// are a few KiB, and the host decides what it sends.
const maxRemoteFile = 4 << 20

// ReadFile reads a file on the host, up to maxRemoteFile. A file that is
// not there is fs.ErrNotExist, as os.ReadFile reports it locally.
func (r *Remote) ReadFile(path string) ([]byte, error) {
	res, err := r.Read(context.Background(), Argv{Tool: Cat, Operands: []string{path}, MaxOutput: maxRemoteFile})
	if err != nil {
		return nil, notExist(err)
	}
	return res.Stdout, nil
}

// ReadDir lists the names in a directory on the host, as the readers'
// ReadDir seam takes them.
func (r *Remote) ReadDir(path string) ([]string, error) {
	res, err := r.Read(context.Background(), Argv{Tool: Ls, Options: []string{"-1A"}, Operands: []string{path}, MaxOutput: maxRemoteFile})
	if err != nil {
		return nil, notExist(err)
	}
	return strings.Split(strings.TrimSuffix(string(res.Stdout), "\n"), "\n"), nil
}

// notExist marks cat's and ls's report of a missing path, in the C
// locale every remote command runs in, as fs.ErrNotExist.
func notExist(err error) error {
	var ce *CommandError
	if errors.As(err, &ce) && strings.Contains(ce.Stderr.Raw(), "No such file or directory") {
		return fmt.Errorf("%w: %w", fs.ErrNotExist, err)
	}
	return err
}

// GrepBtrfs reads every file under /sys/fs/btrfs on the host but the
// qgroups (one directory each, and there may be thousands) in one call:
// "path:line" for each line. Files it cannot read (write-only ones) are
// left out; grep then exits 2, which is not a failure here.
func (r *Remote) GrepBtrfs(ctx context.Context) ([]byte, error) {
	res, err := r.Read(ctx, Argv{Tool: Grep, Options: []string{"-rs", "--exclude-dir=qgroups", "-e", ""}, Operands: []string{"/sys/fs/btrfs"}, MaxOutput: maxRemoteFile})
	var ce *CommandError
	if err != nil && (!errors.As(err, &ce) || ce.ExitCode != 2) {
		return nil, err
	}
	return res.Stdout, nil
}
