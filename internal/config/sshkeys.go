// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// PrivateKeys are the private keys in the directory .ssh under home,
// named as a key file setting takes them ("~/.ssh/id_ed25519"): the
// files that start as OpenSSH and PEM private keys do. Nothing else of
// them is read.
func PrivateKeys(home string) []string {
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
	f, err := os.Open(path) //nolint:gosec // a file in the user's own ~/.ssh, only its first line read
	if err != nil {
		return false
	}
	defer f.Close() //nolint:errcheck // read only
	head := make([]byte, 64)
	n, _ := io.ReadFull(f, head)
	line, _, _ := bytes.Cut(head[:n], []byte("\n"))
	s := strings.TrimSpace(string(line))
	return strings.HasPrefix(s, "-----BEGIN ") && strings.HasSuffix(s, "PRIVATE KEY-----")
}
