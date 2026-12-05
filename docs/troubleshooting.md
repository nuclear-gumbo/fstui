# Troubleshooting

Headings are the messages fstui shows.

## `fstui needs OpenZFS 2.3 or newer`

fstui reads the JSON output that OpenZFS 2.3 added to `zfs` and `zpool`. The message names the userland and kernel versions found; both must be 2.3 or newer. After upgrading the package, the kernel module is the old one until it is reloaded or the machine restarts.

## `zfs` or `zpool` is not found

```
fstui: resolving zfs: not found in system directories
```

fstui runs `zfs` and `zpool` only from `/usr/sbin`, `/usr/bin`, `/sbin` or `/bin`, and only when the file and every directory above it are owned by root and writable by no one else. A copy elsewhere, or one owned by another user, is refused on purpose: fstui may run it as root.

NixOS installs them in `/run/current-system/sw/bin`, which fstui does not search yet.

## `fstui is interactive and needs a terminal`

fstui was started without a terminal, for example from a pipe or a service. `fstui --version` works without one.

## `Terminal is 70x20. fstui needs at least 80x24.`

Make the window larger; the screen comes back as soon as it fits. `q` quits.

## `History needs root` and `ZFS events need root`

`zpool history` and `zpool events` refuse other users. Start fstui with `sudo` to see them.

## `context deadline exceeded after 30s`

A read did not finish in time: by default 30 seconds for most reads (`limits.read_timeout`), 10 minutes for listings of datasets and snapshots (`limits.list_timeout`), which take `zfs` about half a second per thousand snapshots. A pool whose devices stopped answering also hangs `zfs` and `zpool`; `zpool status` in a shell shows whether it is suspended. fstui keeps the last data it read and tries again; `r` tries now.

## A change is listed under "Unavailable"

The reason is next to it: a scrub to pause when none runs, a checkpoint that blocks device changes, a permission that was not delegated. In read-only mode every change can be looked at and saved for later, but not run; `W` switches to write mode.

## `another fstui (PID 1234) is in write mode`

Only one fstui can be in write mode at a time. The other one holds `/run/fstui.lock` (`$XDG_RUNTIME_DIR/fstui.lock` for other users). Leave write mode there with `W`, or quit it.

## `other users can open it, so any of them could hold it`

The write-mode lock file (`/run/fstui.lock`, or `fstui.lock` in your runtime directory) can be opened by other users, so one of them could hold the lock and keep every fstui out of write mode. fstui 0.9.3 left such a file on hosts it changed over SSH. Once no fstui is in write mode, remove it (`rm /run/fstui.lock` as root on that host); fstui creates a private one. A local fstui replaces it by itself when no one holds it.

## `another fstui is in write mode on that host`

The host's lock is held by an fstui running there, or by another one reaching it over SSH. As above: leave write mode in that one, or quit it ([remote.md](remote.md#changes-on-another-host)).

## `write mode ended`: the SSH connection that held the lock ended

The network dropped or the host restarted while fstui held its lock, so another fstui could now take it and fstui went back to read-only. A change that was running stopped before its next step ("write mode ended while the plan ran"). `W` switches back once the host can be reached.

## `the connection ended while the change ran`

The step had started on the host when the SSH connection ended, so fstui cannot tell whether it was done. Nothing more of the plan ran and nothing was retried. Look at the host (fstui reads it again) and run the change again only if it is still needed. The record in the audit log, and in the host's syslog when it got there, shows the step.

## `write mode on HOST needs flock, logger`

Write mode on another host uses `flock` for its lock and `logger` for its syslog record, from the same system directories as `zfs`, owned by root. Install util-linux there.

## `Something changed since you looked, so nothing was done`

Just before running, fstui reads the system again. Something the change depends on differed from what the confirmation showed: a snapshot taken or destroyed, a property set by someone else, a device that changed state, a scrub that finished. The message lists what. Nothing ran; `r` in the window plans the change again against the system as it is.

## `ignored: writable by group or others`

A configuration file, or a directory above it, can be written by someone other than you or root, so fstui does not read it. Fix the mode, for example `chmod 644 ~/.config/fstui/config.yaml` and `chmod 755` on its directories.

## `no secret: add the channel to secrets.yaml, or set secret_file`

The channel needs a password or token and fstui found none for its name. Add `name: the secret` to `secrets.yaml` next to your `config.yaml` (mode 0600), or point the channel's `secret_file` at a file of its own; the Notifications tab (Config, 9) does the first for you ([configuration.md](notifications.md#secrets)).

## `can be read by group or others ... it must be 0600`

`secrets.yaml`, or a channel's `secret_file`, must belong to the user fstui runs as and be readable by no one else: `chmod 600` it. Until then fstui ignores the file.

## `not an https:// URL` and `the server redirected the request`

fstui sends to `https://` addresses only, unless the channel sets `insecure_http: true`, and does not follow redirects, so credentials go only where the configuration says. Use the final `https://` address of the service.

## `another fstui watch is running`

Only one `fstui watch` runs per user; the message names the process that holds `watch.lock` in the state directory. Stop the other one, or its service (Config, 9, Schedules).

## `fstui would run as root from a file others could replace`

A schedule names the fstui that writes it and runs it as root, so fstui refuses while its own file, or a directory above it, belongs to someone other than root or can be written by others. Install fstui under `/usr` (for example `/usr/local/bin/fstui`, owned by root, mode 0755) and change the schedule from that copy.

## `could not be reached: ...`

ssh itself failed before anything ran on the host; the rest of the message is OpenSSH's. Run `ssh DESTINATION true` with the same destination. A password, passphrase or host-key question means fstui cannot log in: use a key or your agent, and accept the host key yourself once after checking it ([remote.md](remote.md#setting-up-a-host)). `No ED25519 host key is known for ADDRESS` means your `known_hosts` has no key for the address the destination resolves to; `ssh-keygen -F ADDRESS` shows what it has. A key that waits for a touch says nothing under fstui ([remote.md](remote.md#security-keys)).

## `the login shell on the host does not quote as a POSIX shell`

The user's login shell on the host changed fstui's test string, so commands would not arrive as fstui built them. Give that user a POSIX shell (sh, bash, dash or zsh).

## `zfs, zpool: not found in a system directory that only root can change`

On that host, the tool is missing, or it or a directory above it can be written by someone other than root. fstui applies the same rule as on this machine.

## Colours or box characters look wrong

- `NO_COLOR` set to anything turns colours off.
- On the Linux console (`TERM=linux`) fstui uses plain characters; elsewhere, `ascii: true` in the configuration does the same.
- fstui asks the terminal for its background colour and uses the theme's dark or light colours to match. A terminal that does not answer gets the dark colours; another theme (Config, 9) or a theme file with a `light` block may read better there ([configuration.md](configuration.md#themes)).

## Creating a pool says it needs `lsblk`

fstui lists disks with `lsblk` from util-linux, in the same system directories as `zfs`. Install util-linux.

## Reporting a bug

Open an issue at https://github.com/nuclear-gumbo/fstui/issues with the output of `fstui --version`, the terminal and its size, and what you saw. Report security problems privately ([SECURITY.md](../SECURITY.md)).
