// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !fstui_nowrite

package schedule

import "strings"

// hardening confines fstui check to what it needs: it reads pools, and
// writes only its state directory and its runtime directory, which
// holds ssh's sockets for other hosts (ProtectSystem=strict leaves /run
// read-only too). The runtime directory is kept between runs.
const hardening = `NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=read-only
PrivateTmp=yes
StateDirectory=fstui
StateDirectoryMode=0700
RuntimeDirectory=fstui
RuntimeDirectoryMode=0700
RuntimeDirectoryPreserve=yes
`

// network orders the unit after the network is up: it reads other
// hosts, and at boot a check before the network would report them as
// down (systemd.special(7), network-online.target).
const network = `Wants=network-online.target
After=local-fs.target network-online.target`

// checkUnits are fstui-check.service and fstui-check.timer.
func checkUnits(binary, every string) (service, timer string) {
	service = `# Written by fstui: change it in the Schedules tab of the Config view.
[Unit]
Description=fstui check: report what is new or cleared in every pool
` + network + `

[Service]
Type=oneshot
ExecStart=` + systemdQuote(binary) + ` check --new
` + hardening
	timer = `# Written by fstui: change it in the Schedules tab of the Config view.
[Unit]
Description=Run fstui check every ` + every + `

[Timer]
OnBootSec=5m
OnUnitActiveSec=` + every + `

[Install]
WantedBy=timers.target
`
	return service, timer
}

// systemdQuote quotes a path for ExecStart when it needs it.
func systemdQuote(s string) string {
	if !strings.ContainsAny(s, " \t\"'\\$%;") {
		return s
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `$$`, `%`, `%%`)
	return `"` + r.Replace(s) + `"`
}
