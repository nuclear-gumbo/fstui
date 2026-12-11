// SPDX-License-Identifier: GPL-3.0-or-later

// Package pve reads which nodes a Proxmox VE cluster has, from
// /etc/pve/.members as pmxcfs writes it. The file comes from the cluster
// and is untrusted.
package pve

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

// MembersPath is where a node keeps the list of members.
const MembersPath = "/etc/pve/.members"

// Node is one member of a cluster.
type Node struct {
	Name   string
	ID     int
	Online bool
	IP     netip.Addr // invalid when pmxcfs gave none
}

// Members is a node's view of its cluster. Cluster is empty on a node
// that is not in one; Nodes then holds only Self.
type Members struct {
	Self    string
	Cluster string
	Quorate bool
	Nodes   []Node // by name
}

// nodeName is what Proxmox VE accepts as a node name: a host name.
var nodeName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// ErrMembers is returned for a .members file fstui cannot use.
var ErrMembers = errors.New("not a Proxmox VE membership file")

// ParseMembers reads .members, the JSON pmxcfs writes
// (cfs_create_memberlist_msg in src/pmxcfs/status.c).
func ParseMembers(b []byte) (Members, error) {
	var raw struct {
		NodeName string `json:"nodename"`
		Cluster  *struct {
			Name    string `json:"name"`
			Quorate int    `json:"quorate"`
		} `json:"cluster"`
		NodeList map[string]struct {
			ID     int    `json:"id"`
			Online int    `json:"online"`
			IP     string `json:"ip"`
		} `json:"nodelist"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return Members{}, fmt.Errorf("%w: %w", ErrMembers, err)
	}
	if !nodeName.MatchString(raw.NodeName) {
		return Members{}, fmt.Errorf("%w: node name %q", ErrMembers, raw.NodeName)
	}
	m := Members{Self: raw.NodeName}
	if raw.Cluster == nil {
		m.Nodes = []Node{{Name: raw.NodeName, Online: true}}
		return m, nil
	}
	m.Cluster, m.Quorate = raw.Cluster.Name, raw.Cluster.Quorate == 1
	for n, v := range raw.NodeList {
		if !nodeName.MatchString(n) {
			return Members{}, fmt.Errorf("%w: node name %q", ErrMembers, n)
		}
		node := Node{Name: n, ID: v.ID, Online: v.Online == 1}
		if v.IP != "" {
			ip, err := netip.ParseAddr(v.IP)
			if err != nil {
				return Members{}, fmt.Errorf("%w: address of %s: %w", ErrMembers, n, err)
			}
			node.IP = ip
		}
		m.Nodes = append(m.Nodes, node)
	}
	// pmxcfs lists the node itself whenever it writes a cluster.
	if !slices.ContainsFunc(m.Nodes, func(n Node) bool { return n.Name == m.Self }) {
		return Members{}, fmt.Errorf("%w: %s is not in its own cluster's node list", ErrMembers, m.Self)
	}
	slices.SortFunc(m.Nodes, func(a, b Node) int { return strings.Compare(a.Name, b.Name) })
	return m, nil
}
