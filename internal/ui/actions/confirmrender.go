// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package actions

import (
	"cmp"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nuclear-gumbo/fstui/internal/format"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/execute"
	"github.com/nuclear-gumbo/fstui/internal/mutate"
	"github.com/nuclear-gumbo/fstui/internal/termtext"
	"github.com/nuclear-gumbo/fstui/internal/theme"
	"github.com/nuclear-gumbo/fstui/internal/ui"
)

// MaxModalWidth keeps previews readable on wide terminals.
const MaxModalWidth = 100

// Render implements ui.Modal.
func (c *Confirm) Render(d ui.Display, width, height int) string {
	w := min(width, MaxModalWidth)
	iw, _ := ui.Inner(w, height)
	// Entries may hold several lines (a wrapped message): count lines.
	body := c.body(d, iw)
	c.footZones = c.footZones[:0]
	foot := c.footer(d, iw)
	room := max(height-3-len(foot), 1) // the border, and a blank line above the footer
	c.scroll = min(c.scroll, max(len(body)-room, 0))
	shown := body[c.scroll:min(len(body), c.scroll+room)]
	lines := append(append(shown, ""), foot...)
	c.zones = c.zones[:0]
	for _, z := range c.footZones {
		z.line += len(shown) + 1
		c.zones = append(c.zones, z)
	}
	// The title is the change itself; nothing has happened yet.
	title := fit(safe(c.plan.Summary), iw-2)
	return ui.Panel{Title: title, Focused: true}.Render(d, strings.Join(lines, "\n"), w, min(height, len(lines)+2))
}

// body is the scrollable part: what the plan does and why it may not run.
func (c *Confirm) body(d ui.Display, w int) []string {
	p := c.plan
	st := func(t theme.Token) lipgloss.Style { return d.Palette.Style(t) }
	var out []string
	// add wraps s, keeping its leading spaces on every line it wraps to.
	add := func(style lipgloss.Style, s string) {
		text := strings.TrimLeft(s, " ")
		indent := s[:len(s)-len(text)]
		for _, l := range strings.Split(ansi.Wrap(text, max(w-len(indent), 1), " /@"), "\n") {
			out = append(out, style.Render(indent+l))
		}
	}
	section := func(title string, style lipgloss.Style, items []string) {
		if len(items) == 0 {
			return
		}
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, st(theme.Muted).Render(title))
		for _, it := range items {
			add(style, "  "+it)
		}
	}
	section("Outcome", lipgloss.NewStyle(), texts(p.Preview.Affects))
	section("Destroyed", st(theme.Error), texts(p.Preview.Destroys))
	if p.Preview.Frees > 0 {
		section("Space freed", lipgloss.NewStyle(), []string{format.Size(uint64(p.Preview.Frees), d.Exact)})
	}
	if len(p.Blocked) == 0 { // nothing happens to a blocked change
		section("Cannot be undone", st(theme.Warn), p.Irreversible)
	}
	cmds := make([]string, 0, len(p.Steps)+len(p.Streams)+len(p.After))
	for _, a := range p.Steps {
		cmds = append(cmds, a.String())
	}
	// A stream's two sides, with fstui copying between them.
	for _, s := range p.Streams {
		cmds = append(cmds, s.Send.String()+" | "+s.Receive.String())
	}
	for _, a := range p.After {
		cmds = append(cmds, a.String())
	}
	heading := "Command"
	if len(cmds) > 1 {
		heading = "Commands"
	}
	section(heading, st(theme.Muted), cmds)
	// zfs's own output, when it says more than the list taken from it.
	if raw := strings.TrimSpace(p.Preview.Output.Raw()); raw != "" && len(p.Preview.Destroys) == 0 {
		// Split before sanitising, which would show the newlines and
		// tabs as escapes; each line is sanitised on its own.
		var lines []string
		for _, l := range strings.Split(raw, "\n") {
			lines = append(lines, termtext.New(strings.ReplaceAll(l, "\t", "  ")).Display())
		}
		section(cmp.Or(p.Preview.OutputTitle, "Dry run"), st(theme.Muted), lines)
	}
	if c.stage == finished {
		out = append(out, "")
		out = append(out, c.result(d, w)...)
	}
	return out
}

func texts(ts []termtext.Text) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.Display()
	}
	return out
}

// result reports what ran, what failed and what did not run.
func (c *Confirm) result(d ui.Display, w int) []string {
	r := c.report
	ok, bad, muted := d.Palette.Style(theme.OK), d.Palette.Style(theme.Error), d.Palette.Style(theme.Muted)
	var sc *mutate.StateChangedError
	switch {
	case errors.As(c.err, &sc):
		out := []string{d.Palette.Style(theme.Warn).Render(fit("Nothing was done: this changed since you looked.", w))}
		for _, l := range sc.Changes {
			out = append(out, fit("  "+safe(l), w))
		}
		return out
	case errors.Is(c.err, execute.ErrStopped):
		return wrapStyled(d.Palette.Style(theme.Warn), "Stopped. What arrived is kept where the receiving pool allows it, and the snapshots stay held: sending the same snapshots to the same target again resumes it.", w)
	case c.err == nil && r.DryRun:
		return []string{ok.Render(fit("Dry run: written to the audit log, nothing changed.", w))}
	case c.err == nil && r.Simulated:
		return []string{ok.Render(fit("Done. This is the demo: only its own copy of the pools changed.", w))}
	case c.err == nil:
		out := []string{ok.Render("Done.")}
		for _, s := range r.Ran { // what the tool said although it worked, unless expected
			msg := strings.TrimSpace(s.Stderr.Raw())
			if msg != "" && (s.Argv.Done == "" || !strings.Contains(msg, s.Argv.Done)) {
				out = append(out, muted.Render(fit(string(s.Argv.Tool)+" says: "+safe(msg), w)))
			}
		}
		return out
	case r.Failed == nil && len(r.Ran) == 0:
		return []string{bad.Render(fit(safe(c.err.Error()), w))}
	}
	// Something failed: say what ran, what failed and why, what did not run.
	var out []string
	for _, s := range r.Ran {
		out = append(out, ok.Render(fit("ran: "+s.Argv.String(), w)))
	}
	if r.Failed != nil {
		out = append(out, bad.Render(fit(fmt.Sprintf("failed (exit %d): %s", r.Failed.ExitCode, r.Failed.Argv), w)))
		for _, l := range strings.Split(strings.TrimSpace(r.Failed.Stderr.Display()), "\n") {
			out = append(out, bad.Render(fit("  "+l, w)))
		}
	} else {
		out = append(out, bad.Render(fit(safe(c.err.Error()), w)))
	}
	for _, a := range r.NotRun {
		out = append(out, muted.Render(fit("not run: "+a.String(), w)))
	}
	return out
}

func fit(s string, w int) string { return ansi.Truncate(s, w, "…") }

// Sentence starts s with a capital letter: errors are lower case by Go
// convention, messages on screen are sentences.
func Sentence(s string) string {
	if s == "" || strings.HasPrefix(s, "fstui") { // a name stays as it is
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// safe makes text from errors and reasons fit to show: they can carry
// names, property values and command output, which are untrusted.
func safe(s string) string { return termtext.New(s).Display() }

// progress is a running transfer's footer: the stream, how much of it
// has been copied, the rate, and how to stop.
func (c *Confirm) progress(d ui.Display, w int) []string {
	muted, accent := d.Palette.Style(theme.Muted), d.Palette.Style(theme.Accent)
	pr, streams := c.plan.Progress, c.plan.Streams
	i := min(int(pr.Stream.Load()), len(streams)-1)
	moved := uint64(max(pr.Moved.Load(), 0))
	done := uint64(max(pr.Done.Load(), 0)) + moved
	var total uint64
	for _, s := range streams {
		total += s.Estimate
	}
	out := []string{accent.Render(fit(fmt.Sprintf("Stream %d of %d: %s of about %s", i+1, len(streams),
		format.Size(moved, false), format.Size(streams[i].Estimate, false)), w))}
	if secs := c.now().Sub(c.started).Seconds(); secs >= 1 && done > 0 {
		rate := float64(done) / secs
		line := format.Size(uint64(rate), false) + "/s"
		if total > done {
			line += ", about " + format.Age(time.Duration(float64(total-done)/rate)*time.Second) + " left"
		}
		out = append(out, muted.Render(fit(line, w)))
	}
	if c.stopping {
		return append(out, d.Palette.Style(theme.Warn).Render(fit("Stopping. What arrived is kept and can be resumed.", w)))
	}
	return append(out, muted.Render(fit("s stops it, as quitting does; what arrived is kept, and sending again resumes it", w)))
}

// footer is the fixed part: the mode, and how to confirm.
func (c *Confirm) footer(d ui.Display, w int) []string {
	muted, warn := d.Palette.Style(theme.Muted), d.Palette.Style(theme.Warn)
	switch c.stage {
	case running:
		if c.stop != nil {
			return c.progress(d, w)
		}
		return []string{warn.Render("Running. This cannot be stopped part way; wait for the result.")}
	case finished:
		if c.changed && c.rebuild != nil {
			return []string{c.hint(muted, 0, "r looks again at the system as it is now.", "r", " esc closes.", "esc")}
		}
		return []string{c.hint(muted, 0, "esc closes", "esc")}
	case reviewing:
	}
	if err := c.blocked(); err != nil {
		out := wrapStyled(warn, Sentence(safe(err.Error())), w)
		if c.saved != "" {
			out = append(out, d.Palette.Style(theme.Accent).Render(fit(safe(c.saved), w)))
		}
		if c.save != nil && len(c.plan.Blocked) == 0 && c.saved == "" {
			return append(out, c.hint(muted, len(out), "ctrl+s saves it for later, in Plans.", "ctrl+s", " esc closes.", "esc"))
		}
		return append(out, c.hint(muted, len(out), "esc closes", "esc"))
	}
	var out []string
	if c.saved != "" {
		out = append(out, d.Palette.Style(theme.Accent).Render(fit(safe(c.saved), w)))
	}
	if line := modeLine(c.run.CurrentMode()); line != "" {
		out = append(out, d.Palette.Style(theme.Accent).Render(fit(line, w)))
	}
	switch c.tier {
	case mutate.High:
		return append(out, c.highFooter(d, w, len(out))...)
	case mutate.Medium:
		return append(out, c.buttons(d, len(out)), muted.Render("y selects "+c.verb()+", enter presses the selected button, esc or n cancels"))
	case mutate.Low:
	}
	return append(out, c.buttons(d, len(out)), d.Palette.Style(theme.Accent).Bold(true).Render("y")+muted.Render(" or enter: "+strings.ToLower(c.verb())+", n or esc: cancel"))
}

// hint draws footer line `line` from parts, text then the key a click on
// that text stands for, and makes each part clickable.
func (c *Confirm) hint(style lipgloss.Style, line int, parts ...string) string {
	var b strings.Builder
	x := 0
	for i := 0; i+1 < len(parts); i += 2 {
		w := lipgloss.Width(parts[i])
		c.footZones = append(c.footZones, zone{line: line, x0: x, x1: x + w, key: parts[i+1]})
		b.WriteString(parts[i])
		x += w
	}
	return style.Render(b.String())
}

// buttons are Cancel and the verb, on footer line `line`. A click on
// Cancel cancels; on the verb it goes as y does, and on the verb that
// already has the focus as enter does: in the medium tier that is two
// clicks, as it is two keys.
func (c *Confirm) buttons(d ui.Display, line int) string {
	focus := d.Palette.Style(theme.Accent).Bold(true).Reverse(true)
	plain := d.Palette.Style(theme.Muted)
	cancelText, verbText := " Cancel ", " "+c.verb()+" "
	if c.verb() == "Cancel" { // cancelling a scrub or a balance: two Cancels would mislead
		cancelText = " Go Back "
	}
	cancel, confirm := focus.Render(cancelText), plain.Render(verbText)
	if c.confirm || c.tier == mutate.Low {
		cancel, confirm = plain.Render(cancelText), focus.Render(verbText)
	}
	verbKey := "y"
	if c.confirm {
		verbKey = "enter"
	}
	cw := lipgloss.Width(cancelText)
	c.footZones = append(c.footZones,
		zone{line: line, x0: 0, x1: cw, key: "n"},
		zone{line: line, x0: cw + 2, x1: cw + 2 + lipgloss.Width(verbText), key: verbKey})
	return cancel + "  " + confirm
}

func (c *Confirm) highFooter(d ui.Display, w, line int) []string {
	muted := d.Palette.Style(theme.Muted)
	want := termtext.New(c.expected()).Display()
	state := d.Palette.Style(theme.Warn).Render("does not match")
	if c.matches() {
		state = d.Palette.Style(theme.OK).Render("matches; enter to proceed")
	}
	typed := termtext.New(c.typed).Display()
	return []string{
		fit("To proceed, type "+lipgloss.NewStyle().Bold(true).Render(want), w),
		fit("> "+typed+ui.Cursor(d)+"  "+state, w),
		c.hint(muted, line+2, "esc cancels", "esc"),
	}
}

// modeLine says what confirming will do in dry-run mode; read-only
// mode blocks the plan and says so there.
func modeLine(mode execute.Mode) string {
	if mode == execute.DryRun {
		return "Dry run: nothing will change. The command goes in the audit log."
	}
	return ""
}

// verb is the word on the button that proceeds: the first word of
// the change's summary ("Destroy", "Rename"), or Confirm.
func (c *Confirm) verb() string {
	v, _, _ := strings.Cut(c.plan.Summary, " ")
	if v == "" || strings.ContainsFunc(v, func(r rune) bool { return r < 'A' || r > 'z' }) {
		return "Confirm"
	}
	return v
}

// modeWord is the status bar's word for a mode.
func modeWord(mode execute.Mode) string {
	switch mode {
	case execute.Write:
		return "WRITE"
	case execute.DryRun:
		return "DRY RUN"
	case execute.ReadOnly:
	}
	return "READ-ONLY"
}
