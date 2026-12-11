# Roadmap

Planned work. [CHANGELOG.md](CHANGELOG.md) lists what has shipped.

fstui 1.0 targets a stable, secure release with the following roadmap items shipped. Patch releases fix bugs between them.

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
| 0.12 | XFS and ext4 | Filesystems, space, mount state and health, read-only. |
| 0.13 | Repair | Each filesystem's own checks first, then the repairs its tools run safely on their own: `xfs_repair` and `xfs_scrub`, `e2fsck -p`, Btrfs scrub, and guided steps for ZFS. Btrfs subvolume and snapshot changes. |
| 0.14 | Stabilisation | Hardening and polish across all backends. |
| 0.15 | FreeBSD | FreeBSD support, with ZFS from base and from ports. |
| 1.0 | Stable | All of the above stable on Linux and FreeBSD, with no known data-safety bugs. |

## Later

- Recovery, after 1.0: last-resort tools that can lose data to save the rest, such as `zpool import -F`, `btrfs rescue` and `btrfs restore`, `xfs_repair -L`.
- Read-only views of snapshot tools: sanoid, syncoid, zfs-auto-snapshot and zrepl.

## Not scheduled

OpenZFS 2.2 support, LVM.

**Roadmap items may be added or removed.**
