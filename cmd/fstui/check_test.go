// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"strings"
	"testing"

	"github.com/nuclear-gumbo/fstui/internal/check"
	"github.com/nuclear-gumbo/fstui/internal/problem"
)

// The exit status is what monitoring systems expect: 0 nothing wrong,
// 1 a warning, 2 an error, 3 unread; the worst problem decides.
func TestCheckStatus(t *testing.T) {
	warn := problem.Problem{Key: "a", Severity: problem.Warning, Text: "tank is 85% full"}
	bad := problem.Problem{Key: "b", Severity: problem.Error, Text: "tank is DEGRADED"}
	for _, tc := range []struct {
		res  check.Result
		want int
	}{
		{check.Result{}, checkOK},
		{check.Result{Problems: []problem.Problem{{Key: "r", Severity: problem.Info, Text: "resilvering"}}}, checkOK},
		{check.Result{Problems: []problem.Problem{warn}}, checkWarning},
		{check.Result{Problems: []problem.Problem{warn, bad}}, checkError},
		{check.Result{Problems: []problem.Problem{bad}, Unread: true}, checkUnread},
	} {
		if got := statusOf(tc.res); got != tc.want {
			t.Errorf("%+v: status %d, want %d", tc.res.Problems, got, tc.want)
		}
	}
}

// The report puts errors first; with --new it is empty when nothing
// changed, and names what cleared; text from a label is made safe.
func TestCheckReport(t *testing.T) {
	warn := problem.Problem{Key: "a", State: "warning", Severity: problem.Warning, Text: "tank is 85% full"}
	bad := problem.Problem{Key: "b", State: "DEGRADED", Severity: problem.Error, Text: "evil\x1b[2J is DEGRADED"}
	res := check.Result{Problems: []problem.Problem{warn, bad}}
	out := resultText(check.Run{}, res, false)
	if strings.Index(out, "DEGRADED") > strings.Index(out, "85%") || strings.Contains(out, "\x1b") {
		t.Errorf("report:\n%q", out)
	}
	res.Was = map[string]check.Open{"a": {State: "warning", Text: warn.Text}, "b": {State: "DEGRADED", Text: bad.Text}}
	if out := resultText(check.Run{}, res, true); out != "" {
		t.Errorf("nothing changed, yet:\n%s", out)
	}
	res.Problems = []problem.Problem{bad}
	if out := resultText(check.Run{}, res, true); !strings.Contains(out, "cleared  tank is 85% full") || strings.Contains(out, "DEGRADED") {
		t.Errorf("one cleared:\n%s", out)
	}
	if out := resultText(check.Run{}, check.Result{}, false); !strings.HasPrefix(out, "No problems.") {
		t.Errorf("nothing wrong:\n%s", out)
	}
}
