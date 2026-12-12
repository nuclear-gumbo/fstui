// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"bytes"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// KeyHome is the home directory ssh takes ~ in a key file setting as:
// the effective user's, from the password database (fstui gives ssh
// that HOME), not $HOME, which sudo may carry over. "" when unknown.
func KeyHome() string {
	u, err := user.LookupId(strconv.Itoa(os.Geteuid()))
	if err != nil {
		return ""
	}
	return u.HomeDir
}

// PrivateKeys are the private keys in the directory .ssh under home,
// named as a key file setting takes them ("~/.ssh/id_ed25519"): the
// files that start as OpenSSH and PEM private keys do. Nothing else of
// them is read.
func PrivateKeys(home string) []string {
	if home == "" {
		return nil
	}
	dir := filepath.Join(home, ".ssh")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() && isPrivateKey(filepath.Join(dir, e.Name())) {
			out = append(out, "~/.ssh/"+e.Name())
		}
	}
	slices.Sort(out)
	return out
}

// isPrivateKey reports whether the file starts with a private key's
// armour line, such as "-----BEGIN OPENSSH PRIVATE KEY-----".
func isPrivateKey(path string) bool {
	// Not through a link, nor waiting on a FIFO put there since the
	// listing; only a regular file is read.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) //nolint:gosec // a file in ~/.ssh, only its first line read
	if err != nil {
		return false
	}
	defer f.Close() //nolint:errcheck // read only
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	head := make([]byte, 64)
	n, _ := io.ReadFull(f, head)
	line, _, _ := bytes.Cut(head[:n], []byte("\n"))
	s := strings.TrimSpace(string(line))
	return strings.HasPrefix(s, "-----BEGIN ") && strings.HasSuffix(s, "PRIVATE KEY-----")
}
