// SPDX-License-Identifier: GPL-3.0-or-later

// Package drive drives the interface as a person does, for tests: keys,
// clicks and the wheel go to the root model as the terminal would send
// them, the commands they return run, and the screen is checked for what
// it shows. Only tests use it.
package drive

import (
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nuclear-gumbo/fstui/internal/ui"
)

// Driver holds a running model.
type Driver struct {
	t    testing.TB
	m    ui.Model
	msgs chan tea.Msg
	quit bool
}

// settle is how long the screen must stay quiet before a check; maxWait is
// the most a step waits for that.
const (
	settle  = 150 * time.Millisecond
	maxWait = 5 * time.Second
	// steadyFor is how long the screen must stay the same before a click.
	steadyFor = 300 * time.Millisecond
)

// New starts m on a terminal of width x height and waits for its first
// reads.
func New(t testing.TB, m ui.Model, width, height int) *Driver {
	t.Helper()
	d := &Driver{t: t, m: m, msgs: make(chan tea.Msg, 256)}
	d.run(m.Init())
	d.send(tea.WindowSizeMsg{Width: width, Height: height})
	return d
}

// run starts cmd; what it returns comes back as a message.
func (d *Driver) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		if msg := cmd(); msg != nil {
			d.msgs <- msg
		}
	}()
}

// send gives msg to the model, then lets the commands it starts run
// until the screen has been quiet for settle.
func (d *Driver) send(msg tea.Msg) {
	d.update(msg)
	end := time.Now().Add(maxWait)
	for time.Now().Before(end) && !d.quit {
		select {
		case m := <-d.msgs:
			d.update(m)
		case <-time.After(settle):
			return
		}
	}
}

var cmdType = reflect.TypeOf(tea.Cmd(nil))

func (d *Driver) update(msg tea.Msg) {
	if _, ok := msg.(tea.QuitMsg); ok {
		d.quit = true
		return
	}
	// Batches and sequences hold commands, not something for the model:
	// a batch's run at once, a sequence's one after another, each message
	// given before the next command starts, as Bubble Tea runs them.
	if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == cmdType {
		cmds := make([]tea.Cmd, v.Len())
		for i := range cmds {
			cmds[i] = v.Index(i).Interface().(tea.Cmd) //nolint:forcetypeassert // the element type was checked
		}
		_, batch := msg.(tea.BatchMsg)
		d.runAll(cmds, batch)
		return
	}
	next, cmd := d.m.Update(msg)
	d.m = next.(ui.Model) //nolint:forcetypeassert // the root model returns itself
	d.run(cmd)
}

// runAll runs a batch's commands at once, a sequence's one after
// another.
func (d *Driver) runAll(cmds []tea.Cmd, batch bool) {
	if batch {
		for _, c := range cmds {
			d.run(c)
		}
		return
	}
	go func() {
		for _, c := range cmds {
			if c == nil {
				continue
			}
			if m := c(); m != nil {
				d.msgs <- m
			}
		}
	}()
}

// until takes the program's messages until ok holds or maxWait has
// passed, and reports whether ok held: what a check waits for may still
// be on its way, more so in a slow build (the race detector).
func (d *Driver) until(ok func() bool) bool {
	end := time.Now().Add(maxWait)
	for !ok() {
		if time.Now().After(end) || d.quit {
			return ok()
		}
		select {
		case m := <-d.msgs:
			d.update(m)
		case <-time.After(20 * time.Millisecond):
		}
	}
	return true
}

// steady takes the program's messages until the screen has not changed
// for steadyFor, or maxWait has passed: a window whose rows still move
// would take a click on the wrong one.
func (d *Driver) steady() {
	end := time.Now().Add(maxWait)
	last, since := d.Screen(), time.Now()
	for time.Since(since) < steadyFor && time.Now().Before(end) && !d.quit {
		select {
		case m := <-d.msgs:
			d.update(m)
		case <-time.After(20 * time.Millisecond):
		}
		if s := d.Screen(); s != last {
			last, since = s, time.Now()
		}
	}
}

// Wait lets the program run for dur, as a person pausing does: what
// arrives meanwhile is shown.
func (d *Driver) Wait(dur time.Duration) *Driver {
	end := time.Now().Add(dur)
	for time.Now().Before(end) && !d.quit {
		select {
		case m := <-d.msgs:
			d.update(m)
		case <-time.After(time.Until(end)):
		}
	}
	return d
}

// Model is the model as it is now.
func (d *Driver) Model() ui.Model { return d.m }

// Quit reports whether the program ended.
func (d *Driver) Quit() bool { return d.quit }

// Screen is what the terminal shows, without colours.
func (d *Driver) Screen() string { return ansi.Strip(d.m.View().Content) }

// Key presses one key: a name (enter, esc, tab, space, backspace, up,
// down, left, right, ctrl+c, ctrl+s) or a single character.
func (d *Driver) Key(name string) *Driver {
	d.t.Helper()
	d.send(press(name))
	return d
}

// Type types text, a key at a time.
func (d *Driver) Type(text string) *Driver {
	for _, r := range text {
		d.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return d
}

func press(name string) tea.KeyPressMsg {
	codes := map[string]rune{
		"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab, "space": tea.KeySpace,
		"backspace": tea.KeyBackspace, "up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	}
	if c, ok := codes[name]; ok {
		k := tea.KeyPressMsg{Code: c}
		if name == "space" {
			k.Text = " "
		}
		return k
	}
	if r, ok := strings.CutPrefix(name, "ctrl+"); ok {
		return tea.KeyPressMsg{Code: []rune(r)[0], Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(name)[0], Text: name}
}

// Click clicks the nth place (from 1) the screen shows text, at its
// first character; it fails the test if there is no such place.
func (d *Driver) Click(text string, nth ...int) *Driver {
	d.t.Helper()
	d.steady()
	var x, y int
	if !d.until(func() bool { var ok bool; x, y, ok = d.find(text, nth...); return ok }) {
		d.t.Fatalf("no %q on the screen to click:\n%s", text, d.Screen())
	}
	return d.ClickAt(x, y)
}

// ClickAt clicks the cell at column x, row y.
func (d *Driver) ClickAt(x, y int) *Driver {
	d.send(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
	return d
}

// Wheel turns the wheel one step down, or up.
func (d *Driver) Wheel(down bool) *Driver {
	b := tea.MouseWheelUp
	if down {
		b = tea.MouseWheelDown
	}
	d.send(tea.MouseWheelMsg{Button: b})
	return d
}

func (d *Driver) find(text string, nth ...int) (x, y int, ok bool) {
	want := 1
	if len(nth) > 0 {
		want = nth[0]
	}
	seen := 0
	for row, line := range strings.Split(d.Screen(), "\n") {
		from := 0
		for {
			i := strings.Index(line[from:], text)
			if i < 0 {
				break
			}
			if seen++; seen == want {
				return ansi.StringWidth(line[:from+i]), row, true
			}
			from += i + len(text)
		}
	}
	return 0, 0, false
}

// Shows fails the test unless the screen shows every text.
func (d *Driver) Shows(texts ...string) *Driver {
	d.t.Helper()
	all := func() bool {
		for _, text := range texts {
			if !strings.Contains(d.Screen(), text) {
				return false
			}
		}
		return true
	}
	if !d.until(all) {
		s := d.Screen()
		for _, text := range texts {
			if !strings.Contains(s, text) {
				d.t.Errorf("the screen lacks %q:\n%s", text, s)
			}
		}
	}
	return d
}

// Lacks fails the test if the screen shows any of texts.
func (d *Driver) Lacks(texts ...string) *Driver {
	d.t.Helper()
	none := func() bool {
		for _, text := range texts {
			if strings.Contains(d.Screen(), text) {
				return false
			}
		}
		return true
	}
	if !d.until(none) {
		s := d.Screen()
		for _, text := range texts {
			if strings.Contains(s, text) {
				d.t.Errorf("the screen shows %q:\n%s", text, s)
			}
		}
	}
	return d
}
