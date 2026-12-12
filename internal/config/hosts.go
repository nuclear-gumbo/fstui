// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/nuclear-gumbo/fstui/internal/execute"
)

// Host is another machine fstui reads over SSH: a name to show and to
// give --host, and the destination ssh connects to.
type Host struct {
	Name        string
	Destination string
	// IdentityFile is the key to log in with; empty uses
	// remote.identity_file, else the user's ssh configuration.
	IdentityFile string
}

// Remote is how fstui connects to hosts: the timeouts and the shared
// connection ssh is given (docs/remote.md).
type Remote struct {
	ConnectTimeout time.Duration // connecting and the key exchange
	AliveInterval  time.Duration // how often an idle connection is checked
	Persist        time.Duration // how long a shared connection stays open unused
	IdentityFile   string        // the key for hosts that name none; empty: ssh's own choice
}

func defaultRemote() Remote {
	return Remote{ConnectTimeout: 10 * time.Second, AliveInterval: 15 * time.Second, Persist: time.Minute}
}

// hostsMax bounds hosts: a cluster of this size is already more than a
// list on one screen shows.
const hostsMax = 64

// LocalHost is the name of the machine fstui runs on; no host takes it.
const LocalHost = "local"

// hostName keeps host names usable after --host and in messages.
var hostLabel = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// setHosts reads the list of hosts. A host with a problem is reported
// and left out; the others apply. A file that sets hosts replaces the
// hosts of the files before it.
func setHosts(a *applier, c *Config, n *yaml.Node) error {
	out, err := namedList(a, n, "hosts", "host", hostsMax, hostOf, func(h Host) string { return h.Name })
	c.Hosts = out
	return err
}

func hostOf(n *yaml.Node) (Host, error) {
	var h Host
	if n.Kind != yaml.MappingNode {
		return h, errors.New("want a mapping with name and destination")
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		s, err := scalar(v, "a string")
		if err != nil {
			return h, fmt.Errorf("%s: %w", k.Value, err)
		}
		switch k.Value {
		case "name":
			h.Name = s
		case "destination":
			h.Destination = s
		case "identity_file":
			h.IdentityFile = s
		default:
			return h, fmt.Errorf("%s: not a host setting; a host has name, destination and identity_file", k.Value)
		}
	}
	switch {
	case !hostLabel.MatchString(h.Name):
		return h, errors.New("name: want 1 to 40 lower-case letters, digits, - and _")
	case h.Name == LocalHost:
		return h, fmt.Errorf("name: %q is the machine fstui runs on", LocalHost)
	}
	if err := execute.CheckDestination(h.Destination); err != nil {
		return h, fmt.Errorf("destination: %w; give an alias from ~/.ssh/config or user@host", err)
	}
	if h.IdentityFile != "" {
		if err := execute.CheckKeyPath(h.IdentityFile); errors.Is(err, execute.ErrPublicKey) {
			return h, fmt.Errorf("identity_file: %w", err)
		} else if err != nil {
			return h, fmt.Errorf("identity_file: %w; give an absolute path, or one under ~/", err)
		}
	}
	return h, nil
}

// KeyFor is the key file to log in to h with: its own, else
// remote.identity_file, else none (ssh's own choice).
func (c Config) KeyFor(h Host) string {
	if h.IdentityFile != "" {
		return h.IdentityFile
	}
	return c.Remote.IdentityFile
}

// keyPath is what remote.identity_file takes: nothing, an absolute path
// or ~/..., without characters ssh would read as something else.
var keyPath = regexp.MustCompile(`^((/|~/)[^%~"'\s]+)?$`)

// HostNamed returns the host with this name.
func (c Config) HostNamed(name string) (Host, bool) {
	for _, h := range c.Hosts {
		if h.Name == name {
			return h, true
		}
	}
	return Host{}, false
}

// setCheckHosts reads check.hosts: a name or a list of names.
// Whether each names a host is checked when the hosts are known (every
// file read), by CheckedHosts.
func setCheckHosts(_ *applier, c *Config, n *yaml.Node) error {
	names, err := stringList(n)
	if err != nil {
		return err
	}
	for i, name := range names {
		if !hostLabel.MatchString(name) {
			return fmt.Errorf("%q: want host names from hosts:, or %s for this machine", name, LocalHost)
		}
		if slices.Contains(names[:i], name) {
			return fmt.Errorf("%q is listed twice; each host is checked once", name)
		}
	}
	c.Check.Hosts = names
	return nil
}

// CheckedHosts are the hosts fstui check looks at, local first, and a
// problem for each name that is neither local nor a listed host.
func (c Config) CheckedHosts() (local bool, hosts []Host, problems []string) {
	if len(c.Check.Hosts) == 0 {
		return true, nil, nil
	}
	for _, name := range c.Check.Hosts {
		if name == LocalHost {
			local = true
			continue
		}
		if h, ok := c.HostNamed(name); ok {
			hosts = append(hosts, h)
		} else {
			problems = append(problems, fmt.Sprintf("notifications.hosts: no host named %q under hosts:", name))
		}
	}
	return local, hosts, problems
}
