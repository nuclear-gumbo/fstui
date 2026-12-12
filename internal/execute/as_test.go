// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package execute

import (
	"slices"
	"strings"
	"testing"
)

// A step run as another user goes through setpriv, by the tool's
// verified path, and is shown that way; without setpriv it is reported
// as unresolved.
func TestRunAs(t *testing.T) {
	a := Argv{Tool: Cp, Options: []string{"--archive"}, Operands: []string{"/tank/.zfs/snapshot/s/a b", "/tank/a b"}, As: &Identity{UID: 1000, GID: 100}}
	want := `setpriv --reuid=1000 --regid=100 --init-groups -- cp --archive -- "/tank/.zfs/snapshot/s/a b" "/tank/a b"`
	if got := a.String(); got != want {
		t.Errorf("String:\n%s\nwant\n%s", got, want)
	}
	m := NewMutator(&Tools{paths: map[Tool]string{Cp: "/usr/bin/cp", Setpriv: "/usr/bin/setpriv"}}, nil, nil)
	run, err := m.command(a)
	if err != nil {
		t.Fatal(err)
	}
	if run.Tool != Setpriv || !slices.Equal(run.Args(), []string{"--reuid=1000", "--regid=100", "--init-groups", "--", "/usr/bin/cp", "--archive", "--", "/tank/.zfs/snapshot/s/a b", "/tank/a b"}) {
		t.Errorf("runs %s %q", run.Tool, run.Args())
	}
	m = NewMutator(&Tools{paths: map[Tool]string{Cp: "/usr/bin/cp"}}, nil, nil)
	if got := m.Unresolved([]Argv{a}); !slices.Equal(got, []Tool{Setpriv}) {
		t.Errorf("unresolved %v", got)
	}
}

// On another host, setpriv and the tool run by the paths the probe found
// there, inside the ssh command.
func TestRunAsRemote(t *testing.T) {
	a := Argv{Tool: Cp, Options: []string{"--archive"}, Operands: []string{"/tank/.zfs/snapshot/s/f", "/tank/f"}, As: &Identity{UID: 1000, GID: 100}}
	host := Host{Destination: "pve1", ControlDir: "/run/x", Paths: map[Tool]string{Cp: "/usr/bin/cp", Setpriv: "/usr/bin/setpriv", RemoteEnv: "/usr/bin/env"}}
	m := NewRemoteMutator(NewRemote(NewRunner(&Tools{paths: map[Tool]string{SSH: "/usr/bin/ssh"}}), host), nil, nil)
	run, err := m.command(a)
	if err != nil {
		t.Fatal(err)
	}
	remote := run.Operands[len(run.Operands)-1]
	if run.Tool != SSH || !strings.Contains(remote, "/usr/bin/setpriv '--reuid=1000' '--regid=100' --init-groups -- /usr/bin/cp --archive -- /tank/.zfs/snapshot/s/f /tank/f") {
		t.Errorf("runs %s %q", run.Tool, run.Operands)
	}
	host.Paths = map[Tool]string{Cp: "/usr/bin/cp", RemoteEnv: "/usr/bin/env"}
	m = NewRemoteMutator(NewRemote(NewRunner(&Tools{paths: map[Tool]string{SSH: "/usr/bin/ssh"}}), host), nil, nil)
	if got := m.Unresolved([]Argv{a}); !slices.Equal(got, []Tool{Setpriv}) {
		t.Errorf("unresolved there %v", got)
	}
}
