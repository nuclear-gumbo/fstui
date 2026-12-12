// SPDX-License-Identifier: GPL-3.0-or-later

package check

import (
	"fmt"
	"slices"
	"strings"

	"github.com/nuclear-gumbo/fstui/internal/events"
	"github.com/nuclear-gumbo/fstui/internal/problem"
)

// needed are the metrics the rules compare, so the backend measures only
// those that cost something (I/O waits).
func needed(rs []rule) map[string]bool {
	out := map[string]bool{}
	for _, r := range rs {
		out[r.Metric] = true
	}
	return out
}

// evaluate is what the rules find in the measures and the new kernel
// events.
func evaluate(rs []rule, ms []problem.Measure, evs []events.Event, boot string) []problem.Problem {
	var out []problem.Problem
	for _, r := range rs {
		if r.Metric == "events" {
			out = append(out, eventProblems(r, evs, boot)...)
			continue
		}
		for _, m := range ms {
			if p, ok := fires(r, m); ok {
				out = append(out, p)
			}
		}
	}
	return dedupe(out)
}

// fires reports whether rule r holds for m.
func fires(r rule, m problem.Measure) (problem.Problem, bool) {
	num, word, _ := threshold(r.Metric, r.Value) // the built-in values parse
	sev := severityOf(r.Severity)
	state := r.Severity
	if word != "" {
		v, ok := m.States[r.Metric]
		if !ok || !compareWords(v, r.Op, word) {
			return problem.Problem{}, false
		}
		state = v
	} else {
		v, ok := m.Numbers[r.Metric]
		if !ok || !compare(v, r.Op, num) {
			return problem.Problem{}, false
		}
		if r.ErrorValue != "" {
			if e, _, _ := threshold(r.Metric, r.ErrorValue); compare(v, r.Op, e) {
				sev, state = problem.Error, "error"
			}
		}
	}
	subject := m.Subject
	if subject == "" {
		subject = "system"
	}
	return problem.Problem{
		Key: "rule:" + r.Name + ":" + subject, State: state, Severity: sev,
		Subject: m.Subject, Kind: r.Name, Text: render(r.Text, r, m, ""),
	}, true
}

// eventProblems are the new kernel events, one problem each.
func eventProblems(r rule, evs []events.Event, boot string) []problem.Problem {
	var out []problem.Problem
	for _, e := range evs {
		pool := e.Source.Raw()
		text := e.Source.Display() + ": " + e.Summary.Display()
		if d := e.Device.Display(); d != "" {
			text += " (" + d + ")"
		}
		text += "; " + e.Class.Display()
		out = append(out, problem.Problem{
			Key: fmt.Sprintf("event:%s:%d", boot, e.ID), Severity: severityOf(r.Severity), Subject: pool, Kind: r.Name,
			Text: render(r.Text, r, problem.Measure{Subject: pool}, text),
		})
	}
	return out
}

// dedupe keeps one problem per key.
func dedupe(ps []problem.Problem) []problem.Problem {
	seen := map[string]bool{}
	return slices.DeleteFunc(ps, func(p problem.Problem) bool {
		if seen[p.Key] {
			return true
		}
		seen[p.Key] = true
		return false
	})
}

func compare(v float64, op string, t float64) bool {
	switch op {
	case ">":
		return v > t
	case ">=":
		return v >= t
	case "<":
		return v < t
	case "<=":
		return v <= t
	case "==":
		return v == t
	case "!=":
		return v != t
	}
	return false
}

func compareWords(v, op, t string) bool {
	eq := strings.EqualFold(v, t)
	return op == "==" && eq || op == "!=" && !eq
}

func severityOf(s string) problem.Severity {
	switch s {
	case "error":
		return problem.Error
	case "warning":
		return problem.Warning
	}
	return problem.Info
}

// render fills a rule's placeholders for subject m; detail replaces the
// backend's detail (a kernel event's text).
func render(text string, r rule, m problem.Measure, detail string) string {
	if detail == "" {
		detail = m.Details[r.Metric]
	}
	value := m.States[r.Metric]
	if v, ok := m.Numbers[r.Metric]; ok {
		value = formatValue(r.Metric, v)
	}
	return r.fill(text, m.Subject, value, detail)
}
