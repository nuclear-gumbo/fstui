// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"fmt"
	"slices"
	"time"

	"go.yaml.in/yaml/v3"
)

// Checking holds fstui check's own settings.
type Checking struct {
	// Hosts are the machines fstui check looks at, by name: LocalHost and
	// names from hosts:. Nil is this machine only.
	Hosts []string
	// Timeout bounds one fstui check.
	Timeout time.Duration
}

// retiredNotifications reads a notifications: section left from fstui
// before 0.12, which sent messages itself: it says what took its place,
// once, and applies nothing.
func retiredNotifications(a *applier, _ *Config, n *yaml.Node) error {
	a.report(n, "notifications: is no longer read: fstui does not send messages since 0.12. fstui check reports problems for cron mail, a systemd unit or a monitoring system (docs/check.md); notifications.hosts is now check.hosts")
	return nil
}

// namedList reads a list of named items with read. An item with a
// problem, or a name already listed, is reported and left out.
func namedList[T any](a *applier, n *yaml.Node, path, what string, limit int, read func(*yaml.Node) (T, error), name func(T) string) ([]T, error) {
	if n.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("want a list of %ss, each with a name", what)
	}
	if len(n.Content) > limit {
		return nil, fmt.Errorf("at most %d %ss", limit, what)
	}
	var out []T
	for i, item := range n.Content {
		v, err := read(item)
		if err == nil && slices.ContainsFunc(out, func(o T) bool { return name(o) == name(v) }) {
			err = fmt.Errorf("a %s named %q is already listed", what, name(v))
		}
		if err != nil {
			a.report(item, "%s[%d]: %v", path, i, err)
			continue
		}
		out = append(out, v)
	}
	return out, nil
}

// stringList reads one word or a list of words.
func stringList(v *yaml.Node) ([]string, error) {
	switch v.Kind {
	case yaml.ScalarNode:
		return []string{v.Value}, nil
	case yaml.SequenceNode:
		out := make([]string, 0, len(v.Content))
		for _, it := range v.Content {
			if it.Kind != yaml.ScalarNode {
				return nil, fmt.Errorf("want names")
			}
			out = append(out, it.Value)
		}
		return out, nil
	case yaml.DocumentNode, yaml.MappingNode, yaml.AliasNode:
	}
	return nil, fmt.Errorf("want a name or a list of names")
}

// FormatDuration writes a duration as config.yaml takes it: 12h, 90m, 0.
func FormatDuration(d time.Duration) string { return fmtDuration(d) }
