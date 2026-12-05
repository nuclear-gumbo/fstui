// SPDX-License-Identifier: GPL-3.0-or-later

package check

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nuclear-gumbo/fstui/internal/execute"
)

// ZEDConfig is OpenZFS's ZFS Event Daemon configuration.
const ZEDConfig = "/etc/zfs/zed.d/zed.rc"

// ZED is what ZED does with kernel events on this system: whether it
// runs, and the channels its zed.rc sets.
type ZED struct {
	Running  bool
	Channels []string
}

// zedChannels are the zed.rc settings that make ZED notify, and their
// names. ZED_EMAIL_ADDR="root" is Debian's default, mail to root on this
// host, and does not count: often nothing reads it.
var zedChannels = []struct{ key, name string }{
	{"ZED_EMAIL_ADDR", "email"},
	{"ZED_NTFY_TOPIC", "ntfy"},
	{"ZED_GOTIFY_URL", "Gotify"},
	{"ZED_PUSHOVER_TOKEN", "Pushover"},
	{"ZED_PUSHBULLET_ACCESS_TOKEN", "Pushbullet"},
	{"ZED_SLACK_WEBHOOK_URL", "Slack"},
}

// zedUID is whom a zed process must run as to count: root. Any user can
// start a program named zed; only root's could be the real one.
const zedUID = 0

// DetectZED looks for zed running as root in /proc and reads the
// channels set in rc. It runs nothing.
func DetectZED(proc, rc string) ZED {
	running := false
	comms, _ := filepath.Glob(filepath.Join(proc, "[0-9]*", "comm"))
	for _, c := range comms {
		b, err := os.ReadFile(c) //nolint:gosec // /proc
		if err != nil || string(bytes.TrimSpace(b)) != "zed" {
			continue
		}
		// Not the owner of /proc/PID: a process that is not dumpable
		// shows as root's there, and any user can make theirs so.
		dir := filepath.Dir(c)
		if uid, ok := effectiveUID(filepath.Join(dir, "status")); ok && uid == zedUID && zedProgram(filepath.Join(dir, "exe")) {
			running = true
			break
		}
	}
	b, _ := os.ReadFile(rc) //nolint:gosec // OpenZFS's configuration; missing means no channels
	return ZEDFrom(running, b)
}

// ZEDFrom is what ZED does, from whether it runs and its zed.rc: for a
// remote host, both read over ssh.
func ZEDFrom(running bool, rc []byte) ZED {
	z := ZED{Running: running}
	set := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(rc))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if k, v, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") {
			set[k] = strings.Trim(v, `"'`)
		}
	}
	for _, c := range zedChannels {
		if v := set[c.key]; v != "" && (c.key != "ZED_EMAIL_ADDR" || v != "root") {
			z.Channels = append(z.Channels, c.name)
		}
	}
	return z
}

// SendsEvents reports whether ZED tells someone about kernel events.
func (z ZED) SendsEvents() bool { return z.Running && len(z.Channels) > 0 }

// Describe says what ZED does with kernel events, for the Notifications
// tab.
func (z ZED) Describe() string {
	switch {
	case z.SendsEvents():
		return "ZED is running and sends kernel events by " + strings.Join(z.Channels, ", ") + "; under events: auto, fstui leaves them to it."
	case z.Running:
		return "ZED is running but sends no notifications (" + ZEDConfig + "); fstui sends kernel events under events: auto."
	}
	return "ZED is not running; fstui sends kernel events under events: auto or on."
}

// zedProgram reports whether exe, a process's /proc/PID/exe, is a
// program named zed in a place only root can change. The name in comm
// comes from the path run, so a setuid program started through a link
// named zed would pass the other checks.
var zedProgram = func(exe string) bool {
	target, err := os.Readlink(exe)
	if err != nil || filepath.Base(target) != "zed" {
		return false
	}
	_, err = execute.Trusted(target)
	return err == nil
}

// effectiveUID reads a process's effective user ID from its
// /proc/PID/status line "Uid: real effective saved filesystem".
func effectiveUID(status string) (uint32, bool) {
	b, err := os.ReadFile(status) //nolint:gosec // /proc
	if err != nil {
		return 0, false
	}
	for line := range strings.Lines(string(b)) {
		if rest, ok := strings.CutPrefix(line, "Uid:"); ok {
			f := strings.Fields(rest)
			if len(f) < 2 {
				return 0, false
			}
			n, err := strconv.ParseUint(f[1], 10, 32)
			return uint32(n), err == nil
		}
	}
	return 0, false
}
