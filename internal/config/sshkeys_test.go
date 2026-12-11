// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"slices"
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
