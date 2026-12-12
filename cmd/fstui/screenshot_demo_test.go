// SPDX-License-Identifier: GPL-3.0-or-later

//go:build fstui_demo && !fstui_nowrite

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestScreenshots writes the frames the README and docs show, with
// their colours, to the folder FSTUI_SCREENSHOTS names, for freeze to
// make images of (CONTRIBUTING.md, Screenshots). Skipped without it.
func TestScreenshots(t *testing.T) {
	dir := os.Getenv("FSTUI_SCREENSHOTS")
	if dir == "" {
		t.Skip("FSTUI_SCREENSHOTS is not set")
	}
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("COLORTERM", "truecolor")
	t.Setenv("CLICOLOR_FORCE", "1") // stdout is no terminal here
	if v := os.Getenv("FSTUI_VERSION"); v != "" {
		version = v // as make build sets it
	}
	shots := map[string]func(t *testing.T) string{
		"pools": func(t *testing.T) string {
			d := demoUI(t)
			return d.Key("1").Click("tank").Shows("ata-DEMO_TANK_A").Model().View().Content
		},
		"recovery": func(t *testing.T) string {
			d := demoUI(t)
			d.Key("2").Click("home").Key("R").Shows("deleted  downloads/")
			return d.Click("documents/").Click("documents/").Shows("deleted  report.odt").Model().View().Content
		},
	}
	host, _ := os.Hostname()
	who := strings.Join([]string{"(", os.Getenv("USER"), ")"}, "")
	for name, shot := range shots {
		// The status line names this machine and user; the images show
		// the demo container's.
		frame := strings.Replace(shot(t), host+"  ", "demo  ", 1)
		frame = strings.Replace(frame, who, "(demo)", 1)
		frame = rightEdge(frame, len("demo")-len(host)+len("(demo)")-len(who))
		if err := os.WriteFile(filepath.Join(dir, name+".ansi"), []byte(frame), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// rightEdge keeps the version at the right edge of the status line once
// it grew by grow cells: the gap before it, and before its colour, shrinks.
func rightEdge(frame string, grow int) string {
	i := strings.LastIndex(frame, version)
	j := strings.LastIndex(frame[:i], "\x1b[") // the version's colour
	if i < 0 || j < 0 {
		return frame
	}
	if grow > 0 && j >= grow && strings.TrimLeft(frame[j-grow:j], " ") == "" {
		return frame[:j-grow] + frame[j:]
	}
	return frame[:j] + strings.Repeat(" ", max(-grow, 0)) + frame[j:]
}
