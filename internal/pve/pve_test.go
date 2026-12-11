// SPDX-License-Identifier: GPL-3.0-or-later

package pve

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func recorded(t *testing.T, file string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "pve", "9.2", file))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMembersRecorded(t *testing.T) {
	m, err := ParseMembers(recorded(t, "members.json"))
	if err != nil {
		t.Fatal(err)
	}
	if m.Self != "pve1" || m.Cluster != "lab" || !m.Quorate || len(m.Nodes) != 4 {
		t.Fatalf("%+v", m)
	}
	var names []string
	for _, n := range m.Nodes {
		names = append(names, n.Name)
		if !n.Online || !n.IP.IsValid() {
			t.Errorf("%+v", n)
		}
	}
	if !slices.Equal(names, []string{"pve1", "pve2", "pve4", "store1"}) {
		t.Errorf("nodes %v", names)
	}
	if m.Nodes[2].IP.String() != "192.0.2.14" || m.Nodes[2].ID != 3 {
		t.Errorf("pve4 = %+v", m.Nodes[2])
	}
}

// A node outside a cluster writes only its name and a version
// (cfs_create_memberlist_msg, src/pmxcfs/status.c).
func TestMembersStandalone(t *testing.T) {
	m, err := ParseMembers([]byte("{\n\"nodename\": \"pve9\",\n\"version\": 3\n}\n"))
	if err != nil || m.Cluster != "" || len(m.Nodes) != 1 || m.Nodes[0].Name != "pve9" {
		t.Errorf("%+v %v", m, err)
	}
}

func TestMembersRefused(t *testing.T) {
	for _, b := range []string{
		``, `[]`, `{"nodename": ""}`, `{"nodename": "-oProxyCommand=x"}`,
		`{"nodename": "a", "cluster": {"name": "c"}, "nodelist": {"b;id": {"id": 1}}}`,
		`{"nodename": "a", "cluster": {"name": "c"}, "nodelist": {"b": {"id": 1, "ip": "10.0.0.300"}}}`,
	} {
		if _, err := ParseMembers([]byte(b)); !errors.Is(err, ErrMembers) {
			t.Errorf("%q accepted: %v", b, err)
		}
	}
}
