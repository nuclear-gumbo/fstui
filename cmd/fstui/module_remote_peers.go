// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_noremote && !fstui_nozfs && !fstui_demo && !fstui_nowrite

package main

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/nuclear-gumbo/fstui/internal/config"
	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/zfs"
)

// checkHost probes the host and checks its ZFS tools: what must
// hold before anything else is read there.
func checkHost(ctx context.Context, rem *execute.Remote) (execute.Probe, error) {
	p, err := rem.Probe(ctx)
	if err != nil {
		return p, err
	}
	_, err = hostZFS(ctx, rem, p)
	return p, err
}

// peerHosts reaches the hosts listed under hosts: as the receiving side
// of a transfer, each connected and checked (the probe) once and kept
// for the session. self is the host shown, which is not another host.
type peerHosts struct {
	cfg  config.Config
	self string
	mu   sync.Mutex
	open map[string]*peerHost
}

type peerHost struct {
	rem    *execute.Remote
	probe  execute.Probe
	reader *zfs.Reader
}

func newPeerHosts(cfg config.Config, self string) *peerHosts {
	return &peerHosts{cfg: cfg, self: self, open: map[string]*peerHost{}}
}

func (c *peerHosts) get(ctx context.Context, name string) (*peerHost, error) {
	if name == c.self {
		return nil, fmt.Errorf("%s is the host shown; leave the target host empty to send there", name)
	}
	h, ok := c.cfg.HostNamed(name)
	if !ok {
		var names []string
		for _, h := range c.cfg.Hosts {
			if h.Name != c.self {
				names = append(names, h.Name)
			}
		}
		if len(names) == 0 {
			return nil, fmt.Errorf("no host is listed under hosts: in config.yaml, so %q cannot be reached", name)
		}
		return nil, fmt.Errorf("no host %q under hosts: in config.yaml (listed: %s)", name, strings.Join(names, ", "))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if p, ok := c.open[name]; ok {
		return p, nil
	}
	rem, err := connect(c.cfg, execute.Host{Destination: h.Destination, IdentityFile: c.cfg.KeyFor(h)})
	if err != nil {
		return nil, err
	}
	probe, err := checkHost(ctx, rem)
	if err != nil {
		return nil, fmt.Errorf("host %s (%s): %w", name, h.Destination, err)
	}
	p := &peerHost{rem: rem, probe: probe, reader: newReader(rem, c.cfg)}
	c.open[name] = p
	return p, nil
}

// reader is the plan builder's view of a host.
func (c *peerHosts) reader(ctx context.Context, name string) (zfs.TransferTarget, error) {
	p, err := c.get(ctx, name)
	if err != nil {
		return nil, err
	}
	return p.reader, nil
}

// remote is the session's: the host, and where a session there keeps
// write mode's lock.
func (c *peerHosts) remote(ctx context.Context, name string) (*execute.Remote, string, error) {
	p, err := c.get(ctx, name)
	if err != nil {
		return nil, "", err
	}
	return p.rem, remoteLock(p.probe.UID), nil
}
