// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

// Only private keys are offered: not their .pub halves, known_hosts or
// the ssh configuration.
func TestPrivateKeys(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".ssh")
	files := map[string]string{
		"id_ed25519":     "-----BEGIN OPENSSH PRIVATE KEY-----\nb3Bl\n-----END OPENSSH PRIVATE KEY-----\n",
		"id_ed25519.pub": "ssh-ed25519 AAAA user@host\n",
		"old_rsa":        "-----BEGIN RSA PRIVATE KEY-----\nMIIE\n",
		"known_hosts":    "host ssh-ed25519 AAAA\n",
		"config":         "Host *\n",
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "sockets"), 0o700); err != nil {
		t.Fatal(err)
	}
	got := PrivateKeys(home)
	if want := []string{"~/.ssh/id_ed25519", "~/.ssh/old_rsa"}; !slices.Equal(got, want) {
		t.Errorf("keys %q, want %q", got, want)
	}
	if PrivateKeys(t.TempDir()) != nil {
		t.Error("keys found without ~/.ssh")
	}
}

// A link is not followed, even to a private key, and a FIFO is not
// waited on.
func TestPrivateKeysLinksAndFIFOs(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".ssh")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(home, "elsewhere")
	if err := os.WriteFile(key, []byte("-----BEGIN OPENSSH PRIVATE KEY-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(key, filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !isPrivateKey(key) || isPrivateKey(filepath.Join(dir, "linked")) || isPrivateKey(filepath.Join(dir, "fifo")) {
		t.Error("a link was followed or a FIFO read")
	}
	if got := PrivateKeys(home); len(got) != 0 {
		t.Errorf("keys %q", got)
	}
	if PrivateKeys("") != nil {
		t.Error("keys found without a home")
	}
}
