# Roadmap

Planned work. [CHANGELOG.md](CHANGELOG.md) lists what has shipped.

fstui supports ZFS and Btrfs. 1.0 means both are stable, with the items below shipped and well tested; there is no date for it. Patch releases fix bugs between milestones, and each milestone is kept small.

## Feature requests

Feature requests are welcome. Open an [issue](https://github.com/nuclear-gumbo/fstui/issues/new/choose) labeled **feature request**, describing what you want to do and why.

## Shipped

- 0.6: pools and devices: create, add, attach, replace, detach and remove devices; RAIDZ expansion; checkpoints; import, export, upgrade; `zfs send` size estimates.
- 0.7: Tune: whether a pool's settings fit how it is used, with the changes a finding points to.
- 0.8: notifications and schedules: alerts for pool problems and kernel events by ntfy, webhook, Gotify, Pushover, Telegram, Discord, Slack, Matrix or email, sent by the `fstui watch` service; scrub and trim schedules on systemd timers, cron or OpenRC; the Config view.
- 0.9: other hosts over SSH, with keys and known hosts only, and changes there; Proxmox VE clusters.
- 0.9.5: a security review of all code to that point, with the findings fixed.
- 0.10: sending snapshots, locally and to other hosts, resumable; a manual page and a Gentoo ebuild.
- 0.11: Btrfs: filesystems, subvolumes, snapshots, devices and space, what is wrong with them, alerts, and scrub and balance.

## Milestones

| Version | Milestone | Scope |
|---|---|---|
| 0.11.5 | UI tests | Every view, window and form tested with the keyboard and the mouse, in CI, and what those tests find fixed. |
| 0.12 | File recovery | Browse what was deleted or changed in a ZFS dataset since its snapshots, and restore files and directories from a snapshot into the dataset. Temporary files and other noise filtered out; nothing shown or restored that the user could not read. The built-in notification senders are removed: `fstui check` stays, for cron mail or a systemd unit. |
| 0.13 | Btrfs changes | Subvolumes and snapshots: create, rename, delete, read-only and default subvolume. |
| 0.14 | Repair | Each filesystem's own checks first, then the repairs its tools run safely on their own: Btrfs `check` (read-only) and scrub, and guided steps for ZFS. |
| 0.15 | Stabilisation | Hardening and polish of ZFS and Btrfs. |
| 0.16 | FreeBSD | FreeBSD support, with ZFS from base and from ports. |
| 1.0 | Stable | ZFS and Btrfs stable, with no known data-safety bugs. |

## Later

- Recovery, after 1.0: last-resort tools that can lose data to save the rest, such as `zpool import -F`, `btrfs rescue` and `btrfs restore`.
- Read-only views of snapshot tools: sanoid, syncoid, zfs-auto-snapshot and zrepl.

## Not scheduled

Other filesystems (XFS, ext4), OpenZFS 2.2 support, LVM.

**Roadmap items may be added or removed.**
