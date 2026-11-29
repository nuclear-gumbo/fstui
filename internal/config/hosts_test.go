// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"strings"
	"testing"
)

func TestHosts(t *testing.T) {
	c, problems := Parse("c.yaml", []byte(`hosts:
  - {name: pve1, destination: root@10.10.1.101}
  - {name: nas, destination: nas}
  - {name: pve1, destination: other}
  - {name: local, destination: x}
  - {name: bad, destination: "x;id"}
  - {name: odd, destination: x, user: root}
`))
	if len(c.Hosts) != 2 || c.Hosts[0] != (Host{Name: "pve1", Destination: "root@10.10.1.101"}) || c.Hosts[1].Name != "nas" {
		t.Errorf("hosts = %+v", c.Hosts)
	}
	want := []string{"already listed", `"local" is the machine`, "destination:", "not a host setting"}
	if len(problems) != len(want) {
		t.Fatalf("problems = %v", problems)
	}
	for i, w := range want {
		if !strings.Contains(problems[i].Msg, w) {
			t.Errorf("problem %d = %v, want %q", i, problems[i], w)
		}
	}
	if h, ok := c.HostNamed("nas"); !ok || h.Destination != "nas" {
		t.Errorf("HostNamed(nas) = %v %v", h, ok)
	}
	if _, ok := c.HostNamed("pve9"); ok {
		t.Error("HostNamed found a host that is not listed")
	}
}

// A later file's hosts replace the earlier list, as for channels.
func TestHostsDefaults(t *testing.T) {
	d := Default()
	if len(d.Hosts) != 0 || d.Remote.ConnectTimeout == 0 || d.Remote.Persist == 0 {
		t.Errorf("defaults: %+v %+v", d.Hosts, d.Remote)
	}
}

func TestCheckedHosts(t *testing.T) {
	c, problems := Parse("c.yaml", []byte("hosts: [{name: pve1, destination: pve1}]\nnotifications: {hosts: [pve1, local, pve9]}\n"))
	if len(problems) != 0 {
		t.Fatal(problems)
	}
	local, hosts, missing := c.CheckedHosts()
	if !local || len(hosts) != 1 || hosts[0].Name != "pve1" || len(missing) != 1 || !strings.Contains(missing[0], "pve9") {
		t.Errorf("local %v hosts %v missing %v", local, hosts, missing)
	}
	if _, problems := Parse("c.yaml", []byte("notifications: {hosts: [local, local]}\n")); len(problems) != 1 || !strings.Contains(problems[0].Msg, "listed twice") {
		t.Errorf("a host listed twice: %v", problems)
	}
	if local, hosts, _ := Default().CheckedHosts(); !local || hosts != nil {
		t.Error("by default only this machine is checked")
	}
	one, _ := Parse("c.yaml", []byte("hosts: [{name: pve1, destination: pve1}]\nnotifications: {hosts: pve1}\n"))
	if local, hosts, _ := one.CheckedHosts(); local || len(hosts) != 1 {
		t.Error("a single name checks that host only")
	}
}

// A host's key wins over remote.identity_file; a path ssh would misread
// is refused.
func TestHostKeys(t *testing.T) {
	c, problems := Parse("c.yaml", []byte(`remote: {identity_file: ~/.ssh/fstui}
hosts:
  - {name: a, destination: a, identity_file: /etc/fstui/id_a}
  - {name: b, destination: b}
  - {name: c, destination: c, identity_file: "relative/key"}
`))
	if len(problems) != 1 || !strings.Contains(problems[0].Msg, "identity_file") {
		t.Fatalf("problems %v", problems)
	}
	if c.KeyFor(c.Hosts[0]) != "/etc/fstui/id_a" || c.KeyFor(c.Hosts[1]) != "~/.ssh/fstui" {
		t.Errorf("keys %q %q", c.KeyFor(c.Hosts[0]), c.KeyFor(c.Hosts[1]))
	}
	if _, p := Parse("c.yaml", []byte("remote: {identity_file: \"id with space\"}\n")); len(p) != 1 {
		t.Errorf("a bad remote.identity_file: %v", p)
	}
}
