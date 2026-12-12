// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"strings"
	"testing"
)

// The edit keeps the rest of the file and reads back as written.
func TestEditHosts(t *testing.T) {
	cur := []byte("# my settings\ntheme: nord\nhosts:\n  - {name: old, destination: old}\ncheck:\n  timeout: 2m\n")
	next, err := EditHosts(cur, []Host{{"pve1", "root@pve1", ""}, {"nas", "nas", "~/.ssh/fstui"}}, []string{LocalHost, "pve1"})
	if err != nil {
		t.Fatal(err)
	}
	s := string(next)
	for _, want := range []string{"# my settings", "theme: nord", "timeout: 2m"} {
		if !strings.Contains(s, want) {
			t.Errorf("lost %q:\n%s", want, s)
		}
	}
	c, problems := Parse("c.yaml", next)
	if len(problems) > 0 {
		t.Fatalf("%v\n%s", problems, s)
	}
	if len(c.Hosts) != 2 || c.Hosts[0] != (Host{"pve1", "root@pve1", ""}) || c.Hosts[1].IdentityFile != "~/.ssh/fstui" || strings.Join(c.Check.Hosts, ",") != "local,pve1" {
		t.Errorf("read back %+v %v\n%s", c.Hosts, c.Check.Hosts, s)
	}
	// nil leaves check.hosts as it was; no hosts writes an empty list.
	again, err := EditHosts(next, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, _ = Parse("c.yaml", again)
	if len(c.Hosts) != 0 || strings.Join(c.Check.Hosts, ",") != "local,pve1" {
		t.Errorf("after removing every host: %+v %v", c.Hosts, c.Check.Hosts)
	}
}
