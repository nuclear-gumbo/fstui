// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package actions

import (
	"context"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	tea "charm.land/bubbletea/v2"

	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/ui"
)

func fixed(perms ...string) func(map[string]string) []string {
	return func(map[string]string) []string { return perms }
}

// property needs the permission named by the form's property field;
// nothing before the form is filled.
func property(v map[string]string) []string {
	if v == nil {
		return nil
	}
	return []string{v["property"]}
}

func TestMenuDisablesWhatIsNotDelegated(t *testing.T) {
	built := 0
	build := func(context.Context, map[string]string) (*mutate.Plan, error) {
		built++
		return testPlan(mutate.SnapshotCreate, "tank/a"), nil
	}
	offers := []Offer{
		{Key: "s", Name: "Create snapshot", Need: fixed("snapshot", "mount"), Build: build},
		{Key: "D", Name: "Destroy", Need: fixed("destroy", "mount"), Build: build},
		{
			Key: "e", Name: "Set a property", Need: property, Build: build,
			Fields: []Field{{Name: "property", Label: "Property", Default: "quota"}, {Name: "value", Label: "Value", Default: "1G"}},
		},
	}
	perms := func(context.Context) (map[string]bool, error) {
		return map[string]bool{"snapshot": true, "mount": true, "compression": true}, nil
	}
	m, cmd := NewMenu("tank/a", offers, func(*mutate.Plan, Rebuild) ui.Modal { return nil }, perms)
	if _, c := m.Update(tea.KeyPressMsg{Code: 's', Text: "s"}); c != nil {
		t.Fatal("an offer was chosen before the permissions were known")
	}
	m.Update(cmd())
	if m.offers[0].Disabled != "" || !strings.Contains(m.offers[1].Disabled, "needs root or delegated destroy") || m.offers[2].Disabled != "" {
		t.Fatalf("offers = %+v", m.offers)
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: 'e', Text: "e"})
	f, ok := next.(*Form)
	if !ok {
		t.Fatalf("e opened %T", next)
	}
	f.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl})
	if !strings.Contains(f.err, "delegated quota") || built != 0 {
		t.Fatalf("form err %q, built %d", f.err, built)
	}
}

func TestMenuSaysWhatEachChangeAsks(t *testing.T) {
	offers := []Offer{
		{Key: "s", Name: "Create snapshot", Op: mutate.SnapshotCreate},
		{Key: "D", Name: "Destroy", Op: mutate.DatasetDestroy},
		{Key: "d", Name: "Destroy snapshot", Op: mutate.SnapshotDestroy},
	}
	m, _ := NewMenu("tank/a", offers, nil, nil)
	for _, want := range []string{
		"Confirm with y; some choices ask for y, then enter.",
		"Confirm by typing the name.",
		"Confirm with y, then enter; some choices ask for typing the name.",
	} {
		out := render(m)
		if !strings.Contains(out, want) {
			t.Errorf("menu lacks %q:\n%s", want, out)
		}
		if strings.Contains(out, "tier") {
			t.Error("the menu speaks of tiers")
		}
		m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	}
}

// What cannot be done now is listed apart, after what can, with the
// reason beside each.
func TestMenuListsWhatIsNotPossibleLast(t *testing.T) {
	offers := []Offer{
		{Key: "p", Name: "Pause the scrub", Disabled: "no scrub is running"},
		{Key: "t", Name: "Trim", Op: mutate.TrimStart},
	}
	m, _ := NewMenu("tank", offers, nil, nil)
	out := render(m)
	trim, head, pause := strings.Index(out, "t  Trim"), strings.Index(out, "Unavailable"), strings.Index(out, "no scrub is running")
	if trim < 0 || head < trim || pause < head {
		t.Fatalf("order wrong:\n%s", out)
	}
	if !strings.Contains(out, "> t  Trim") {
		t.Errorf("the cursor does not start on the first possible change:\n%s", out)
	}
}

// A long reason wraps in its own column instead of being cut off.
func TestReasonLinesWrap(t *testing.T) {
	lines := reasonLines(lipgloss.NewStyle(), "  o  Bring online  ", "/dev/disk/by-id/ata-DEMO_TANK_B is already online", 50)
	if len(lines) < 2 || !strings.HasSuffix(strings.TrimSpace(lines[len(lines)-1]), "online") {
		t.Fatalf("lines %q", lines)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > 50 {
			t.Errorf("%q is wider than 50", l)
		}
	}
	if !strings.HasPrefix(lines[1], strings.Repeat(" ", lipgloss.Width("  o  Bring online  "))) {
		t.Errorf("continuation not under the reason: %q", lines[1])
	}
}

// The message for a view without changes names where changes are, briefly.
func TestNoChangesMessage(t *testing.T) {
	out := render((&Session{}).NoChanges("I/O", false, ""))
	for _, want := range []string{"I/O has nothing to change", "Pools (1)", "ARC (5)", "press a"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "ROADMAP") || strings.Contains(out, "does not") {
		t.Errorf("stale wording:\n%s", out)
	}
}
