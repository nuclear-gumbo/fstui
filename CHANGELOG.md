# Changelog

All notable changes to fstui are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Below 1.0, a minor release may change keys, settings or flags; such changes are listed under "Changed".

## [Unreleased]

## [0.12.1] - 2026-12-12

Security and bug fixes from a review of the whole program.

### Changed

- Creating a filesystem with a mountpoint, quota or reservation asks `y` then `enter`, as setting one does.

### Fixed

- A restore into a folder owned by another user ran with the folder's group. It now runs with that user's own groups.
- Applying a saved plan while the list moved could apply a different one, or crash.
- A change with no form fields whose check failed crashed fstui at the next key.
- A recursive destroy now stops if anything was created below its target after the preview.
- A transfer now stops when write mode ends on the host shown.
- The events view could show a pool or history name a user had put in a property value. It shows the kernel's.
- A mountpoint or hold tag with a line break could add rows that a change relied on. They are refused.
- A Btrfs mount point with a no-break space in its name could break the Btrfs views or forge a mount.
- Recovery, the Btrfs views and the key picker no longer hang on a FIFO put where a folder or file was.
- The key picker lists the keys in the home directory ssh uses, not `$HOME`.
- Pools larger than 184 PB showed a wrong fill level.

## [0.12.0] - 2026-12-12

fstui recovers deleted and changed files from ZFS snapshots, here and on hosts over SSH. It no longer sends notifications: `fstui check` reports problems for cron, systemd or a monitoring system instead.

### Added

- Recovery (`6`) lists your filesystems. Open one to see what was deleted or changed since its snapshots, and each file's versions.
- A file or folder is restored from any of its versions. A restore never replaces anything: it goes beside the current file, or the current file is moved aside first.
- Temporary files, such as editor swap files and partial downloads, are hidden until `.` shows them. `recovery.hide` sets the patterns.
- Run as a user other than root, Recovery shows only what that user may read.
- Recovery works on hosts over SSH. It needs GNU `ls` and `cp` there, and coreutils 9.5 or later to restore.
- `R` in Datasets, or Recover Deleted or Changed Files (`f`) in the changes of a filesystem or snapshot, opens it in Recovery.
- `fstui check --new` prints only what is new or cleared since the last run. Cron then mails a problem once.
- A click on the selected schedule in the Schedules tab opens its changes.
- The version is shown at the right of the status line.

### Changed

- ARC and I/O are now the two tabs of Performance (`5`). `ui.start_view` takes `performance` and `recovery` instead of `arc` and `io`.
- `fstui check` exits 0 when nothing is wrong, 1 for a warning, 2 for an error and 3 when something could not be read.
- The Schedules tab runs `fstui check --new` and keeps its output. Cron mails it. The systemd unit fails while a problem is open.
- `notifications.hosts` is now `check.hosts`. The key action `test_channel` is now `test_host`.
- Messages, hints and empty states are shorter. They no longer repeat the key bar.

### Removed

- fstui no longer sends notifications. Channels, alerts, templates, `secrets.yaml`, the heartbeat and `fstui watch` are gone, with the Notifications and Alerts tabs.
- A `notifications:` section is reported once and otherwise ignored.
- A `fstui watch` service that is still on shows in the Schedules tab, to be turned off.
- fstui opens no network connections of its own.

### Fixed

- A setting or host saved to a file fstui does not read was reported as saved. The save now says the file is ignored, and why. For a folder of yours it names the fix.
- A key file ending in `.pub` is refused. ssh cannot log in with a public key.
- `fstui check` with only other hosts no longer warns that this machine has no ZFS. A single host's report is headed with its name.
- Tune's Write amplification no longer blames record sizes that Record size says fit. When applications write little (`tune.busy_write_mib`), it is not called a mismatch.
- In a host's form, `enter` or a click on Key File lists the keys in `~/.ssh`.
- Cancelling a scrub or balance had two buttons named Cancel. The one that closes the window is now Go Back.
- In the Config view, a click on another tab did nothing while a group of settings was open.
- The demo showed the next run of `fstui check` days away.

## [0.11.4] - 2026-12-11

Everything on screen now takes the mouse, and the Hosts tab no longer crashes.

### Added

- Windows take the mouse: menus, forms, the confirmation, the host list, the properties and pool windows. A click selects, and a click on the selection does what enter does. A confirmation still takes as many steps as with keys. A click outside a list, menu or message closes it.
- Key File, in the Config view and in a host's form, lists the private keys in your `~/.ssh` to choose from.
- Forms and reviews have buttons: Cancel and See What It Does, Done, or Keep the Old File and Write.

### Changed

- The roadmap covers ZFS and Btrfs only, in smaller steps.

### Fixed

- The Config view's Hosts tab crashed after adding a host that the config file already had. This happened when fstui was not reading that file.
- In the host list, enter on the host shown now closes the list. It used to do nothing.
- A Btrfs change's result named zfs for what btrfs said.
- A host without ZFS no longer brings a warning about it. A warning is left for ZFS tools fstui will not run there.
- A machine with nothing to show and no hosts set up opens on the Config view's Hosts tab, where hosts are added. It used to open a host list with only this machine in it.

## [0.11.3] - 2026-12-11

Clearer messages for a machine with nothing to show, and one form for every empty view.

### Changed

- On a machine with nothing to show, fstui opens on the host list. It used to show a warning.
- ZFS that is not installed is no longer a warning at start. A warning is left for ZFS whose tools fstui will not run.
- The host list says what each host has, pools and Btrfs filesystems alike. A host with Btrfs alone used to show a ZFS error.
- Every empty view says what is missing, then how to fill it, in the same form. The Btrfs views now say this too.

## [0.11.2] - 2026-12-11

fstui now works on a machine with no storage of its own, to look after other hosts. Releases now also wait for a maintainer's approval before they are published.

### Fixed

- fstui starts on a machine with neither ZFS nor Btrfs, to look after other hosts: it says there is nothing to show here and offers the host list and the Config view. It used to stop with an error.
- `fstui check` and `fstui watch` check the other hosts in `notifications.hosts` when this machine has nothing to check. They used to stop.
- Builds without ZFS keep other hosts. Before, leaving out ZFS also left out the remote module, so a Btrfs host could not be reached.

### Changed

- SECURITY.md now covers Btrfs and other hosts over SSH.
- A release is published only after a maintainer approves it on GitHub, besides the signed tag.

### Removed

- `--superuser` and `superuser:` in `config.yaml`, the old names of `--expert` and `expert:`, which 0.9.5 announced would stop working in 0.10.0. A `superuser:` line left in a file is now reported as unknown and changes nothing.

## [0.11.1] - 2026-12-10

A security release. fstui is now built with Go 1.27.5, which fixes four problems in Go's standard library.

### Security

- Built with Go 1.27.5, which fixes GO-2026-7038 (memory use when decoding JSON, which fstui reads from zfs and zpool, on other hosts too), GO-2026-7049, GO-2026-7051 and GO-2026-7052 (in the HTTP client the notifications use).

## [0.11.0] - 2026-12-08

fstui now shows Btrfs as well as ZFS. It lists filesystems, subvolumes, snapshots, devices and space, and says what is wrong. In write mode it can scrub and balance. `fstui check` sends alerts for Btrfs too.

ZFS and Btrfs are separate. A machine with only one of them shows only that one. With both, `Z` and `B` switch between them.

Tested on Linux 6.12 with btrfs-progs 6.14, on loop devices, a spare disk and a Debian 13 host over SSH. The ZFS tests ran again on OpenZFS 2.3.9.

### Added

- Btrfs views: Dashboard, Filesystems, Subvolumes, Snapshots, Devices, Space, Maintenance and Events (`docs/usage.md`, ZFS and Btrfs). They read the kernel's records, so a subvolume's name cannot fake a row. Every user may see them. Another user sees the subvolumes below directories it may open.
- The Maintenance view shows each filesystem's last scrub, the errors it found and fixed, and a running balance. It needs root.
- The Events view lists what changed while fstui ran, such as a device going missing or error counts rising.
- The Filesystems view lists what is wrong. That is a missing device, a degraded mount, device errors, RAID5 or RAID6, or a profile conversion that did not finish.
- With ZFS and Btrfs both present, `Z` and `B` switch between their views. `ui.storage` or `--storage` chooses the one shown first.
- Without the ZFS tools, fstui shows Btrfs alone and says why ZFS is missing.
- `refresh.btrfs` and `refresh.btrfs_subvolumes` set how often the Btrfs views read.
- Btrfs device sizes and unallocated space, for every user. Over 50 GiB, a filesystem with less unallocated space than upstream advises is a warning (`thresholds.btrfs_unallocated`).
- `fstui check` and `fstui watch` look at Btrfs too, with seven new alerts. They cover a missing device, device errors, little space left to allocate, RAID5 or RAID6 metadata, an unfinished conversion, errors a scrub found, and an overdue scrub (`docs/notifications.md`). `{name}` is another way to write `{pool}` in a message.
- Btrfs changes in write mode: scrub a filesystem or one device, resume or cancel a scrub, and balance nearly empty block groups. A balance can be paused, resumed and cancelled. They need root (`docs/changes.md`, Btrfs).
- `btrfs.scrub_priority`, `btrfs.scrub_read_only`, `btrfs.balance_data_usage` and `btrfs.balance_metadata_usage` set how scrubs and balances run.
- On a host shown over ssh, fstui shows its Btrfs filesystems, devices, errors and space, read from its sysfs with `grep`. Subvolumes, scrub status and changes are read on the machine fstui runs on only. A host with Btrfs and no ZFS can be shown, and `fstui check` looks at its Btrfs filesystems too. Tested against a Debian 13 host with Btrfs alone, as root and as another user.
- The demo has Btrfs too: four recorded filesystems, one degraded and one RAID5, with scrubs and balances that run in write mode.
- A build tag `fstui_nobtrfs` leaves out Btrfs.

### Changed

- Without `alerts:` in `config.yaml`, the five Btrfs alerts and the two scrub alerts are on by default, as the ZFS ones are. They send nothing on a machine without Btrfs.
- The Gentoo ebuild has two more USE flags, `zfs` and `btrfs`, both on by default.

### Fixed

- A confirmation window too tall for the terminal broke its frame, and its buttons fell outside it. It scrolls inside its frame now.

## [0.10.0] - 2026-12-06

fstui can now send snapshots to another dataset, on the same machine or on another host. A transfer can be stopped and resumed later, and fstui never overwrites the target.

This release also adds a manual page, install steps for Debian and a Gentoo overlay.

Tested with OpenZFS 2.3.9 on Debian 13, including transfers over SSH. The release was built with Nix and, offline, the way Debian and Gentoo build it; the Gentoo package was also tested in a Gentoo container.

### Added

- Snapshots view and a dataset's Snapshots tab: Send to a Dataset (`s` in the change menu of a snapshot, or of several marked snapshots of one dataset) sends them into another dataset, on the host shown or on another host listed under `hosts:` (the stream passes through this machine, and that host's write-mode lock is held while it runs): in full into a new dataset, or from the newest snapshot both have. It never overwrites the target: one that changed since that snapshot is refused, naming the rollback that would allow it. While it runs, the window shows how much has been copied, the rate and the time left; `s`, or quitting, stops it, keeping what arrived, and sending again resumes it. The snapshots are held with the tag `fstui-send` until they are received (`docs/changes.md`, Sending snapshots). The demo sends between its own datasets and pools.
- Install: Debian 13 steps, and `sys-fs/fstui` in the [nuclear-gumbo Gentoo overlay](https://github.com/nuclear-gumbo/gentoo-overlays), with the USE flags `remote` and `write` (`docs/install.md`).
- A manual page, `fstui(1)`, installed by `make install` (under `MANDIR`, by default `/usr/local/share/man`) and by the Nix package.
- Filesystems and volumes: Abort a Partial Receive (`A`) deletes what arrived of a stream cut off (`zfs receive -A`), so another can be received; offered where there is one.

### Fixed

- A rewind to a checkpoint could leave a filesystem, volume or snapshot out of the list of what it destroys if its creation time was not a number or was too large to read as a date. Such objects are now listed as created since the checkpoint. Dates read from ZFS and systemd that large are shown as the latest date instead of wrapping to before 1970.

## [0.9.6] - 2026-12-05

A dataset's properties get a window of their own, and release tags are now signed. Interface labels use Title Case, and the Nix package builds again. Tested with OpenZFS 2.3.9 on Debian 13, over SSH to the same machine; built with Nix and offline as Debian and Gentoo build it.

### Security

- Release tags are annotated and signed with OpenPGP by a maintainer listed in `MAINTAINERS.md`, whose public keys are in `.github/release_keys`. The release workflow publishes only a tag whose signature it verified, with the list and the verifier taken from the default branch, and checks that the tag is unchanged before publishing. `docs/install.md` shows how to check a tag.

### Changed

- A dataset's properties have a window of their own: `e` in its change menu lists every property fstui changes, with its value (sizes in GiB and TiB) and where it comes from, and explains the selected one. `enter` changes it from a list of its values or a form filled with the value now; `i` makes it inherit; `a` adds a user property. This replaces "Set a property" and "Inherit a property", which asked for the property's name. After a change, or a form or confirmation closed without one, the window comes back with its values read again.
- Menu items, buttons, window and tab titles, column headers, settings labels and form fields use Title Case ("Create Snapshot", "Hide Advisory Warnings"); hints and messages stay in sentence case. View names in the view bar and panel titles are shown as written ("Pools", "I/O").
- Datasets view: when a dataset's own quota or refquota decides its available space, rather than its pool, AVAIL is marked (`*`, in the warning colour) and the detail says which limit it is, so a dataset at its quota is not mistaken for a full pool.

### Fixed

- In a container or build sandbox, fstui refused its state directory and skipped its config files because `/` showed as owned by uid 65534, the kernel's stand-in for an owner outside the user namespace; the Nix package's tests failed the same way. That owner is accepted inside a user namespace. On the host, uid 65534 is the user nobody and is still refused, and `zfs` and `zpool` must still belong to root everywhere.
- The terminal is restored in more cases when fstui stops on an error, and text fields keep the cursor in place with wide characters (Bubble Tea 2.1.2, Bubbles 2.2.2).

## [0.9.5] - 2026-12-03

A security review of everything up to 0.9.3, its findings fixed. Tested with OpenZFS 2.3.9 on Debian 13, over SSH to the same machine.

### Security

- A change that mounts (mount, create, clone, rename) is checked again just before it runs for where it will mount: a user with delegated rights could change a mountpoint after the confirmation, so that root mounted their filesystem somewhere else.
- A line break in a property value or hold tag, which `zpool events` prints as it is, could make fstui read events that never happened, stop sending real ones until the next boot, or read no events at all. Events are now read from where `zpool events -H` says each starts; `fstui check` recovers from an event number recorded by an older version.
- Another user could hold write mode's lock and keep every fstui out: a lock file left readable by all (as 0.9.3's write mode on a remote host created it) is replaced, or refused with what to do. On a remote host the lock file is created private.
- A program any user named `zed` made `fstui check` leave kernel events to ZED. Only root's own ZED counts now.
- SSH sessions to remote hosts forward nothing (no agent, X display or ports) and run no `LocalCommand`, whatever `~/.ssh/config` sets for interactive logins: a remote host's root could use a forwarded agent.
- A login shell on a remote host that quotes differently (fish) is refused, as the documentation said; `=` at the start of a word is quoted for zsh.
- Nodes that a remote host's cluster file lists are shown, but connected to only when chosen, and never treated as this machine's own cluster.
- Text from a remote host (states, scan and unit names, permission and property names) reaches the terminal as text, never as control sequences; so do blank-looking and invisible letters and stacks of combining marks anywhere.
- A secret is never quoted: a refused notification or heartbeat URL in configuration problems, a token a server echoes back in its error. A backup of `secrets.yaml` is always private.
- A channel's `ca_file` is read as fstui's own files are: owned by you or root, in directories no one else can write.
- The audit log is checked on what was opened, not on a path checked a moment before; private state directories are refused under a directory others could write.
- No core dumps, which could hold a passphrase; passphrases are cleared on every way out of a form or a confirmation.
- Audit records copied to a remote host's syslog go on `logger`'s input, not its command line, which other users can read.
- Output from a remote host is bounded where it was not: files read there (4 MiB), streamed history and I/O statistics, the datasets one Tune sample reads. Checks of several hosts no longer add up their delays before this machine's own.
- The release workflow builds with no write token in reach of the code it runs, with no cache another run wrote, and publishes build provenance for the binary and the source (`gh attestation verify`). The version given to `make` can no longer run commands. The install instructions install only when the checksum matches.

### Changed

- Superuser mode is now called expert mode: `--expert` and `expert:`. The old names still work, with a notice, until 0.10.0; saving in the Config view replaces the old key.
- Write mode on a remote host needs `ls` there as well (with `flock`, `logger` and `cat`).

### Fixed

- Setting a size property (quota, reservation, record size, volume size) showed the old value in bytes and the new one as typed ("from 536870912000 to 750G"). Both are now in the same units, as zfs reads them: "from 500 GiB to 750 GiB".
- On a remote host that fstui 0.9.3 changed, its lock file can be opened by everyone; fstui 0.9.5 refuses it there until it is removed (`docs/troubleshooting.md`).
- A notice arriving while a change ran, such as write mode ending on a remote host, replaced the change's window and its result was not shown.

## [0.9.3] - 2026-11-29

Changes on other hosts: write mode over SSH, with the host's own lock and a record in its syslog. Tested with OpenZFS 2.3.9 on Debian 13, over SSH to the same machine.

### Added

- Write mode on a host shown over SSH (`W`, after the usual confirmation). fstui holds the host's own write-mode lock for as long as write mode lasts, so an fstui on that host or another one reaching it stays read-only; if the connection holding it ends, fstui goes back to read-only, says so, and stops a running change before its next step. The ZFS changes are offered, checked against what `zfs allow` grants the login there when it is not root. Changes that pick disks are disabled on another host for now, and the Schedules tab never changes one. See `docs/remote.md`.
- Each change on another host is recorded with the host (`host` in the audit log, shown in the Audit tab) and also in that host's syslog through `logger`.
- A step whose SSH connection ended while it ran is reported as having an unknown outcome, never retried; one SSH never started is reported as not run.
- Saved plans are applied only on the host they were saved for: on another host the same names may be other datasets.
- The demo's cluster nodes can be changed too, on their recordings.

### Changed

- Write mode on another host needs `flock` and `logger` there, from the system directories, owned by root.

## [0.9.2] - 2026-11-29

Key files for other hosts, and clearer messages when a host cannot be reached. Changes on other hosts come in 0.9.3. Tested with OpenZFS 2.3.9 on Debian 13, over SSH to the same machine.

### Added

- A key file per host (`identity_file` under `hosts:`, and in the Hosts tab's form) and a default for every host (`remote.identity_file`): fstui logs in with that key alone. `docs/remote.md` also says how keys that need a touch behave under fstui.

### Fixed

- Two hosts at the same address, port and user shared one SSH connection even when they named different keys, so the second host's key was never tried. Connections made with different keys are kept apart now.
- A host that could not be reached showed ssh's line breaks as `\r\n`. The message is one line now, and for an unknown host key or a login that needs a password it says what to do.

## [0.9.1] - 2026-11-22

A fix for a crash when saving in the Config view. Changes on other hosts, announced for 0.9.1, come in 0.9.2. Tested with OpenZFS 2.3.9 on Debian 13.

### Fixed

- Config view: adding a host, a second notification channel or an alert of your own crashed fstui as the saved file was shown (hosts in 0.9.0, channels since 0.8.0, your own alerts since 0.8.1). The tab now shows what it wrote at once.

## [0.9.0] - 2026-11-22

fstui looks at other machines: their pools over SSH, read-only, with your own keys and SSH configuration, chosen with `--host` or `H`, or kept in the Config view's new Hosts tab. On a Proxmox VE node it finds the cluster's other nodes, and `fstui watch` can check every host for one set of notifications. Changes on other hosts come in 0.9.1. Tested with OpenZFS 2.3.9 on Debian 13, over SSH to the same machine, and against the files of a Proxmox VE 9.2 cluster (OpenZFS 2.4.4).

### Added

- Other hosts over SSH, read-only: `hosts:` in `config.yaml` names them, `fstui --host NAME` opens one, and `H` lists them and switches. fstui uses the OpenSSH client with your keys, agent and `~/.ssh/config`, never asks for a password or a new host key, and checks each host's shell and its `zfs`, `zpool` and `env` before reading it. See `docs/remote.md`.
- Config view, Hosts tab: add, change and remove hosts, test a connection (`t`), and tick which machines `fstui watch` sends notifications about (`space`); each change is reviewed as a diff, as for channels.
- Proxmox VE: on a node, as root, `H` lists the cluster's other nodes and reaches them as the cluster does; a listed host that is a node adds its cluster's nodes.
- `notifications.hosts`: `fstui check` and `fstui watch` look at other hosts too. Each host's messages name it, what was sent is kept per host, a host that cannot be reached is reported once, and the heartbeat is requested once per check.
- Dashboard: a `hosts` panel (add it to `dashboard.panels`) with each host's pools and health, read every `refresh.hosts`.
- Settings `remote.connect_timeout`, `remote.alive_interval` and `remote.persist` (Remote hosts group), and `refresh.hosts`.
- `ui.text_width` (Display group): the widest a line of text runs in the Config view before it wraps, 110 columns by default.
- A build tag `fstui_noremote` (Gentoo USE flag `remote`) leaves out other hosts.

### Changed

- Config view, Alerts tab: the built-in alerts have short titles ("A device is offline", "Reads are slow"); the box under the list explains each. On a short terminal the box shortens to the explanation, so the list keeps its rows.
- Config view, General tab: the opening line and each group's description fit 80 columns instead of being cut off.
- The demo has a Proxmox VE cluster of hosts: `H` in the demo lists its nodes, one of which cannot be reached. The demo container's command now passes `COLORTERM`, so a terminal with full colour shows the theme's own colours.

### Fixed

- The `fstui check` and `fstui watch` units written by the Schedules tab now start after the network is up (`network-online.target`), so a check at boot no longer reports hosts or channels as unreachable before the network is there.
- When fstui could not start because of its configuration, the reason could be a file it had ignored (for example one others can write), which it did not say. It now lists such files with the error.

### Upgrading

- To check other hosts from the `fstui-watch` or `fstui-check` service that 0.8 set up on systemd, turn it off and on again in the Schedules tab: the new unit gives ssh a directory for its connections (`RuntimeDirectory=fstui`), which the 0.8 unit's sandbox does not allow. Without other hosts, nothing needs to change.

## [0.8.6] - 2026-11-20

The 0.8 series brings notifications and schedules to fstui, and this is its first public release. In short:

- fstui tells you when a pool needs attention: a pool that is not ONLINE, a device that dropped out, data errors, a pool filling up, slow disks, an overdue scrub, and more. Each alert is turned on per pool and per channel, with its own threshold and message, and you can add your own.
- Messages go to ntfy, a webhook, Gotify, Pushover, Telegram, Discord, Slack, Matrix or email, from `fstui watch`, a service fstui sets up for you on systemd or OpenRC, or from `fstui check` on a timer or cron job. An optional heartbeat URL lets a service outside the host warn you when the host itself goes down.
- View 9 is now Config: grouped settings, channels, alerts and schedules, each change shown as a diff before it is written. Scrub and trim schedules per pool are set there too.
- Every former fixed value is a setting, and settings can be split into drop-in files.

The sections below, from 0.8.0, list every change. Tested with OpenZFS 2.3.9 on Debian 13; schedules also under OpenRC (Gentoo) and cron (Debian) in containers.

### Changed

- Keys are a soft orchid in every shipped theme, a colour nothing else on the screen uses, quiet enough not to pull the eye from the content. A theme file sets it with `key`.
- Dashboard: the I/O panel leaves out the peak columns when it is too narrow for them, so pool names are no longer cut to three letters. The health panel's title says what is new ("2 new warnings").
- Events view: records from ZFS's own pool history read "History: scan done errors=0", so they are not taken for fstui's wording.
- Plans view: with no saved plans, the key bar offers only `r` (refresh).

### Fixed

- Text that was coloured and wrapped lost its colour after the first line, as in the Pools view's "No scrub is scheduled" line. Every wrapped line now keeps it.
- In the I/O view, the read chart's label showed the higher of the two peaks. Each chart now shows its own peak, and the title gives the scale both are drawn to.

## [0.8.5] - 2026-11-20

Keys get a colour of their own.

### Changed

- Keys, in the key bar and wherever text names one, have their own colour token, `key`, instead of the accent, which also marks the selected tab, the cursor and headings. A theme file can set `key` like any other token. 0.8.6 changes its value.

### Fixed

- In a muted sentence, the words after a key showed in the terminal's own colour. They now keep the sentence's colour.

## [0.8.4] - 2026-11-20

Wording and boxes in the Config view.

### Changed

- Config view: keys named in sentences ("`space` turns an alert on or off") are drawn like the key bar's, so they stand out from the words around them.
- Config view, Alerts tab: the box under the list says what each built-in alert means for the pool and why it is worth hearing of, instead of what it measures.

### Fixed

- A box holding a wrapped paragraph cut off its last lines and lost the indent of the wrapped ones.

## [0.8.3] - 2026-11-20

Notifications that say how they are delivered, alerts as a checklist, and room in the Config view.

### Added

- Config view, Notifications tab: "Getting notified" shows where messages go, which alerts are on, and whether anything sends them: the `fstui watch` service, a timer or cron job running `fstui check`, or nothing. When nothing does, `s` opens the Schedules tab on `fstui watch` with its change ready.
- `notifications.heartbeat_url`: requested after every check that read the pools, so Healthchecks or an Uptime Kuma push monitor warns you when the checks stop, as when the host is down.

### Changed

- Config view: the Alerts and Templates tabs are one Alerts tab, a checklist of every kind of alert in groups, in plain words, with its threshold and where it goes. `space` turns one on or off; `enter` opens a form where pools and channels are ticked from lists and "how often" is a choice (once, every hour, every day, every week). Your own alerts, formerly in the Templates tab, are added with `a` in the same form. Configuration files need no change.
- Config view: margins inside the frame, blank lines between sections, the selected setting described in a box of its own, and text no wider than 110 columns. Forms put their fields under headings and scroll when taller than the screen.
- The notification settings say what they do in plain words ("Repeat an open problem every", "Kernel events sent by").

## [0.8.2] - 2026-11-20

### Fixed

- Pasting into a field did nothing, so a password from a password manager could not be entered. A paste is now typed into the field that has focus (a channel's password or token, a passphrase, a name, a filter), without line breaks, so a trailing newline does not finish the form. A paste where no field takes text is ignored. The name typed to confirm a high-risk change still has to be typed.

## [0.8.1] - 2026-11-19

Alerts, and a Config view that reads well.

### Added

- Alerts: what `fstui check` and `fstui watch` send. fstui ships alerts for the usual cases, among them a device down, device errors, low free space, a resilver and slow reads or writes, each turned on for chosen pools and channels, with its own threshold, severity, messages and how often it repeats. `notifications.templates` adds your own and `notifications.alerts` lists the ones turned on; messages take placeholders such as `{pool}` and `{value}`. Without `notifications.alerts`, what 0.8.0 sent is still sent.
- Config view, Alerts and Templates tabs, to set them with a form, a diff and a backup, as for channels. 0.8.3 makes them one tab.

### Changed

- Config view, General tab: the settings are in groups; `enter` opens one. Each setting has a plain name, and the selected one is described below the list.
- Config view, Notifications tab: the channel form works like every other form: typing goes to the selected field, `enter` moves to the next and finishes on the last, a choice changes with `space`, the arrows or its first letter.
- Pools view, Tune tab: "evidence" is now "details", and an answer still missing says what it waits for.
- Plans view, audit log tab: a table with a box per column; RESULT reads success, failed or n/a (the record written before a step runs), with the exit status in the record's own box below.

### Fixed

- Config view, General tab: the list did not scroll past the bottom of the screen.

### Upgrading

- What `fstui check` and `fstui watch` remember is carried over: problems open under 0.8.0 are not sent again, and none is reported as cleared.

## [0.8.0] - 2026-11-18

Notifications and schedules.

### Added

- `fstui check`: looks at every pool once and sends what changed (health, data errors, capacity, fragmentation, overdue scrubs, held checkpoints, kernel events) to ntfy, a webhook, Gotify, Pushover, Telegram, Discord, Slack, Matrix or SMTP. `--test NAME` sends a test message.
- `fstui watch`: the same as a service, every 5 minutes and within 15 seconds of a kernel event.
- Config view, Notifications tab: add, edit, remove and test channels. Passwords and tokens go in `secrets.yaml` (mode 0600) and are never shown.
- Config view, Schedules tab: scrub and trim per pool, `fstui check` and `fstui watch`, on systemd timers, cron or OpenRC. Each change is confirmed and audited.
- Drop-in configuration files in `config.d/`, read in name order after the `config.yaml` beside them.
- Settings for most former fixed values: refresh intervals, timeouts, chart spans, layout widths, notification timing, the Tune tab's limits. `docs/configuration.md` lists them all.

### Changed

- View 9, Settings, is now Config, with tabs.
- The demo does what fstui does on a real system: every pool change (create, import, export, add, attach, replace, detach, remove, rewind) is carried out on its recorded pools, the Tune tab measures replayed kernel statistics, schedules change, and `fstui check` and `fstui watch` run, printing their messages instead of sending them.

### Fixed

- `refresh.arc` had no effect: the ARC view read every second.
- A saved change to `dashboard.panels` or `dashboard.columns` waited for a restart.
- On a pool imported read-only (a look at its checkpoint), changes were offered and then failed with zpool's error; they are now unavailable, with the way back.
- A configuration file reached through a symbolic link was read even when the directory holding the link could be written by others.
- The Tune tab's transaction-group reader could crash on a malformed kernel statistic.

## [0.7.1] - 2026-11-16

Memory and large systems. Measured with 331 datasets and 66,200 snapshots on OpenZFS 2.3.9.

### Changed

- Peak memory across all views: 248 MiB → 59 MiB. Listings are parsed while `zfs` prints them; a snapshot row uses an eighth of the memory.
- History tab keeps the newest 10,000 commands and 10,000 internal events. ZFS logs an internal event for every snapshot, so an old pool's history runs to millions of lines.
- After a slow read, the next waits at least four times as long, so `zfs` is busy at most a fifth of the time.
- View bar at 80 columns: `dash`, `data`, `snaps`, `vols` instead of names cut to four letters.
- Dashboard on short terminals: the health panel gets up to two fifths of the height.
- Tune: shorter findings; module parameters are only raised, never lowered.

### Fixed

- Snapshots view never loaded with tens of thousands of snapshots: `zfs list` ran past the 30 s limit. Listings now get 10 minutes.
- History tab re-rendered every entry on each key press; a very long history could fail at the 256 MiB output limit.
- Switching pools with the Tune tab open could mix the first pool's measurements into the second's.
- Volumes: device path cut from the left (`…/tank/vol`), not the right; block size and allocation columns fit their values.
- Docs: kernel events need root, like pool history.

## [0.7.0] - 2026-11-16

### Added

- Tune tab in each pool's detail: measures the pool while shown and answers five questions, each with a verdict, the deciding figure and what would change it. No root needed.
  - Write amplification, with the cause named: sync writes through the ZIL, read-modify-write, raidz padding.
  - Record size against request size, per dataset.
  - Where memory would buy speed: ARC ghost hits, unused prefetch, metadata misses, L2ARC overhead.
  - What limits the pool: write throttle, slow transaction groups, memory, a slow device, ZFS queues, ZIL stalls.
  - How well data compresses; `c` reads file metadata to find what does not.
- `a` in the Tune tab offers the changes a finding points to: `recordsize`, `compression=lz4`, `zfs_prefetch_disable` or `zfs_arc_meta_balance` until reboot, ARC limits.

### Changed

- Pool detail has six tabs; `h` from Topology goes to Tune.

## [0.6.1] - 2026-11-16

First GitHub release with the 0.6.0 changes below.

### Changed

- The manual moved to `docs/`: install, views, keys, changes, configuration, troubleshooting. The README is an overview.

### Fixed

- `a` in a view without changes showed a seven-line message, wrong since 0.6.0; it now names the views that have changes.
- The empty Plans view named the wrong views; it now says how to save a change.

## [0.6.0] - 2026-11-16

### Added

- Create a pool (`a`, `N` in Pools): disks from `lsblk` by `/dev/disk/by-id` name, with the reason any cannot be used; stripe, mirror, raidz1–3; log, cache, special and spare devices; preview from `zpool create -n`. Needs root.
- Add devices to a pool (`A`), optionally after a checkpoint. Mismatched redundancy and a single special device are refused.
- Checkpoints: take (`C`), discard (`D`), look read-only (`L`), rewind (`w`). Rewinding discards everything written since the checkpoint and lists what it removes; refused for the pool holding `/`.
- Device changes in Topology: attach (`a`), replace (`r`), detach (`d`), remove with its vdev (`R`); cancel a removal on the pool (`X`). A smaller device, or detaching the last online side, is refused.
- RAIDZ expansion: attaching to a raidz member widens the vdev. Data already written keeps its old data-to-parity ratio until rewritten, and the vdev can never be made narrower again. Progress shows in Topology and on the dashboard.
- Import (`I`): read-only, without mounting, or under a new name. A pool last used by another system is not imported, since forcing it can destroy it. Export (`x`): refused for the pool holding `/`.
- Upgrade (`u`): lists the features it enables and those the pool's `compatibility` setting keeps off.
- Send size (`e` in Snapshots): how large a `zfs send` of the marked snapshots would be, from `zfs send -n -P`, as compressed, raw or intermediate streams. `t` sets a capacity, such as a tape, and shows how full it would get. Nothing is sent.
- Pool-wide changes that remove data or cannot be undone (rewind, export, upgrade, removing a data vdev, RAIDZ expansion) ask for the pool name.

### Changed

- Messages name their subject: "tank has no scrub running", not "it has no scrub running".
- 100,000 snapshots: 288 bytes each instead of 442; a redraw takes 7.5 ms instead of 76 ms.

### Fixed

- A `raidz` or `draid` vdev without a parity digit, or a scan without a function name, crashed fstui.
- A change needing `tee`, `cp`, `chmod` or `mv` that fstui did not find stopped halfway; it is now refused before anything runs.

## [0.5.6] - 2026-11-15

Security and bug fixes.

### Security

- `/etc/modprobe.d/zfs.conf`, written when ARC limits are kept after reboot, is always mode 0644. It took fstui's umask before, and could be group-writable.
- fstui keeps its umask at least 022 and marks itself not dumpable: no core dump holds a passphrase, and other processes of the same user cannot read its memory.
- A passphrase reaches only the command that reads it, not the `zfs mount` steps after `zfs load-key`.
- The demo's temporary directory and the saved plans directory are refused unless they belong to the user and nobody else can open them.
- Settings saves exactly the file shown for review.
- Command output is read up to 256 MiB; a larger listing fails with a message.
- Event filter values are sanitised before they are drawn.
- Integration tests refuse a pool directory under `/var/tmp` that another user could control.
- Built with Go 1.27.4.

### Fixed

- If fstui cannot find your config file, Settings says so and edits nothing, instead of editing `/etc/fstui/config.yaml`.
- On a terminal smaller than 80x24, the size message fits the screen.

## [0.5.5] - 2026-11-15

First public release. Earlier versions were not published.

### Added

- Views of pools, datasets, snapshots, volumes, the ARC, I/O and events, and a dashboard.
- Changes to snapshots, filesystems, volumes, encryption keys, scrubs, trim, devices and the ARC's limits, in write mode, each shown with its commands and confirmed first.
- Saved plans, an audit log, dry-run mode, and changes without root through `zfs allow` delegation.
- Themes, key rebinding, a Settings view, mouse support and a plain-character mode.
- A demo container that runs on recorded output without ZFS.
- `fstui --version` reports the module version for binaries built with `go install`.

[Unreleased]: https://github.com/nuclear-gumbo/fstui/compare/v0.12.1...HEAD
[0.12.1]: https://github.com/nuclear-gumbo/fstui/compare/v0.12.0...v0.12.1
[0.12.0]: https://github.com/nuclear-gumbo/fstui/compare/v0.11.4...v0.12.0
[0.11.4]: https://github.com/nuclear-gumbo/fstui/compare/v0.11.3...v0.11.4
[0.11.3]: https://github.com/nuclear-gumbo/fstui/compare/v0.11.2...v0.11.3
[0.11.2]: https://github.com/nuclear-gumbo/fstui/compare/v0.11.1...v0.11.2
[0.11.1]: https://github.com/nuclear-gumbo/fstui/compare/v0.11.0...v0.11.1
[0.11.0]: https://github.com/nuclear-gumbo/fstui/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/nuclear-gumbo/fstui/compare/v0.9.6...v0.10.0
[0.9.6]: https://github.com/nuclear-gumbo/fstui/compare/v0.9.5...v0.9.6
[0.9.5]: https://github.com/nuclear-gumbo/fstui/compare/v0.9.3...v0.9.5
[0.9.3]: https://github.com/nuclear-gumbo/fstui/compare/v0.9.2...v0.9.3
[0.9.2]: https://github.com/nuclear-gumbo/fstui/compare/v0.9.1...v0.9.2
[0.9.1]: https://github.com/nuclear-gumbo/fstui/compare/v0.9.0...v0.9.1
[0.9.0]: https://github.com/nuclear-gumbo/fstui/compare/v0.8.6...v0.9.0
[0.8.6]: https://github.com/nuclear-gumbo/fstui/compare/v0.8.5...v0.8.6
[0.8.5]: https://github.com/nuclear-gumbo/fstui/compare/v0.8.4...v0.8.5
[0.8.4]: https://github.com/nuclear-gumbo/fstui/compare/v0.8.3...v0.8.4
[0.8.3]: https://github.com/nuclear-gumbo/fstui/compare/v0.8.2...v0.8.3
[0.8.2]: https://github.com/nuclear-gumbo/fstui/compare/v0.8.1...v0.8.2
[0.8.1]: https://github.com/nuclear-gumbo/fstui/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/nuclear-gumbo/fstui/compare/v0.7.1...v0.8.0
[0.7.1]: https://github.com/nuclear-gumbo/fstui/compare/v0.7.0...v0.7.1
[0.7.0]: https://github.com/nuclear-gumbo/fstui/compare/v0.6.1...v0.7.0
[0.6.1]: https://github.com/nuclear-gumbo/fstui/compare/v0.5.6...v0.6.1
[0.6.0]: https://github.com/nuclear-gumbo/fstui/compare/v0.5.6...v0.6.0
[0.5.6]: https://github.com/nuclear-gumbo/fstui/compare/v0.5.5...v0.5.6
[0.5.5]: https://github.com/nuclear-gumbo/fstui/releases/tag/v0.5.5
