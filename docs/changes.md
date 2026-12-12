# Making changes

fstui changes nothing until you switch to write mode, and then runs a change only after showing what it does and getting your confirmation.

## Modes

The status bar shows the mode.

- `READ-ONLY`: fstui starts in this mode. Changes can be looked at and saved for later, not run.
- `WRITE`: `W` switches to write mode after a confirmation, or start with `fstui --write`. Only one fstui at a time can be in write mode; it holds the lock `/run/fstui.lock` (for other users, `$XDG_RUNTIME_DIR/fstui.lock`). `W` again returns to read-only.
- `DRY RUN`: `fstui --dry-run` goes through every step and records the commands in the audit log without running them.

On another host shown over SSH, write mode holds that host's lock and changes run there; see [remote.md](remote.md#changes-on-another-host).

## Choosing a change

Select something and press `a`. The menu lists the changes possible now, and below "Unavailable" the others with the reason, such as a scrub to pause when none is running. `n` goes straight to a new snapshot.

| Selection | Changes |
|---|---|
| Filesystem (Datasets, 2) | create a snapshot, a filesystem, an encrypted filesystem or a volume below it; rename; change its properties (`e` lists them with their values); mount, unmount; load or unload its key, change its passphrase; promote a clone; destroy |
| Volume (Volumes, 4, or Datasets) | create a snapshot, resize, rename, change its properties, promote, destroy |
| File or folder (Recovery, 6) | restore it from a snapshot, beside what is there or in its place once that is moved aside ([recovery.md](recovery.md)) |
| Snapshot (Snapshots, 3) | hold, release a hold, bookmark, clone, rename, roll back to it, destroy |
| Pool (Pools, 1) | start, pause, resume or stop a scrub; check known errors only; trim; initialize free space; clear errors; add devices; take, discard, look at or rewind to a checkpoint; cancel a vdev removal; export; upgrade; create a new pool; import a pool |
| No pool (Pools, 1, when none is imported) | create a new pool; import a pool |
| Device (Pools, `enter`, Topology, `j` `k` to a device) | bring online, take offline, clear its errors; attach a device (a mirror, or one more device in a raidz vdev); replace it; detach it from its mirror; remove it from the pool with its vdev |
| ARC (Performance, 5) | set its limits now, or keep them after reboot in `/etc/modprobe.d/zfs.conf` |
| Schedule (Config, 9, Schedules tab) | a scrub or trim weekly, monthly or off; `fstui check --new` on or off; a `fstui watch` left from before 0.12 off ([configuration.md](configuration.md#schedules)) |
| Btrfs filesystem (Btrfs Filesystems, 1, or Maintenance, 6) | scrub it, or one device of it; resume or cancel a scrub; balance nearly empty block groups; pause, resume or cancel a balance ([Btrfs](#btrfs)) |
| Tune tab (Pools, `enter`, Tune) | what the findings point to: a dataset's `recordsize` or `compression=lz4`; `zfs_prefetch_disable` or `zfs_arc_meta_balance` raised until reboot (never lowered); the ARC limits |

[keys.md](keys.md#change-menus) lists the menu letters.

In Snapshots and Datasets, `m` marks items and `M` clears the marks. With marks, `a` offers what applies to all of them: hold, release or destroy the marked snapshots, or one snapshot of all the marked datasets.

A change with parameters opens a form. Fields marked `*` must be filled. `enter` moves to the next field and, on the last one, shows the change; `ctrl+enter` shows it from any field. Terminals without the kitty keyboard protocol send ctrl+enter as a plain enter; there `alt+enter` does the same, and the key help names the key that works.

## The confirmation window

Before anything runs, the window shows:

- what the change does and what it destroys, from ZFS's own dry run where there is one (`zfs destroy -nvp`);
- what cannot be undone;
- the exact commands.

If something stands in the way, such as a hold, a clone, newer snapshots or a name that exists, the window says so and the change cannot be confirmed.

How much the confirmation asks depends on the risk:

| Asks | For example |
|---|---|
| `y` | create a snapshot, start a scrub |
| `y`, then `enter` | rename, destroy one snapshot, unmount, change a layout property such as recordsize, create a filesystem with a mountpoint or quota, change a schedule |
| typing the name | destroy a dataset, destroy several snapshots ("destroy 3 snapshots"), shrink a volume, take the last redundant device offline, roll back past newer snapshots, create a pool, add a data vdev, write over a device that holds something, widen a raidz vdev, remove a data vdev, rewind to a checkpoint, export, upgrade |

Keys pressed in the first moments after the window opens are ignored, so a key meant for the screen before cannot confirm.

## Disks for a new pool or device

Creating a pool, adding devices, attaching and replacing choose devices from a list read with `lsblk`, named by their `/dev/disk/by-id` paths, with size and model. Nothing is opened to build the list. Devices that cannot be used are listed apart with the reason, and no setting overrides it: mounted, active swap, read-only, smaller than 64 MiB, held by device-mapper, md or LVM, in an imported pool, or a disk with partitions (choose a partition instead).

A device that holds something, such as an old pool's label or a filesystem, can be used only with "overwrite" switched on. It is then listed under what the change destroys, `-f` is passed to `zpool`, and the name must be typed. fstui passes `-f` for nothing else; a new data vdev whose redundancy differs from the pool's is refused instead.

The confirmation shows ZFS's own dry run where one exists (`zpool create -n`, `zpool add -n`, `zpool remove -n`) and the usable capacity. Some rules are checked by fstui because the dry run does not: `zpool remove -n` accepts removing a vdev from a pool with raidz vdevs, which the removal itself refuses.

## Checkpoints

A checkpoint keeps the whole pool as it was, so a change to its devices can be undone. While one exists, ZFS refuses to remove, attach, detach or replace devices, and deleted data frees no space; fstui refuses those changes too and says why.

- `C` takes one. "Take a checkpoint first" in the form for adding devices does it as part of that change.
- `D` discards it, freeing what it held.
- `L` exports the pool and imports it read-only as it was at the checkpoint, to look before deciding. While it is read-only, every other change to it is listed as unavailable with the way back. Exporting and importing it again (`x`, then `I`) returns to the present, with the checkpoint.
- `w` rewinds: the pool is exported and imported at the checkpoint. Everything written since is lost, and the confirmation lists the filesystems, volumes and snapshots created since. A pool that holds the running system's `/` cannot be exported, so it cannot be rewound from that system.

## Sending snapshots

Send to a Dataset (`s` on a snapshot, or on several marked snapshots of one dataset) copies them into another dataset, on the host shown or on another host listed under `hosts:` in `config.yaml` (Target Host): `zfs send` piped into `zfs receive`, with fstui copying the stream between the two and counting it. Between two hosts the stream passes through this machine, so they need no access to each other. The target is created if it does not exist; otherwise the transfer continues from the newest snapshot both have, and skips the marked snapshots the target already has.

- **Never overwritten.** fstui never passes `zfs receive -F`. A target that shares no snapshot with the source is refused. So is one changed since the snapshot both have, even if it took a snapshot of its own afterwards: ZFS refuses that stream too. The confirmation names the rollback that would allow it, and the snapshots that rollback would destroy; it is a change of its own. Snapshots the target took with nothing changed in them are kept.
- **Not mounted.** The receive uses `-u`: a new dataset is not mounted, and takes its mountpoint from the dataset above it.
- **Another host.** The receiving side runs there over ssh, as the login fstui uses for that host. While the streams run, fstui holds that host's write-mode lock, the one a session showing it would take, so another fstui cannot change it meanwhile; if one is in write mode there, the transfer is refused. If the ssh connection holding that lock ends, the stream is stopped, as with `s`, and can be resumed. So is a stream running when write mode ends on the host shown, its own lock lost. Each step is recorded in this machine's audit log and in that host's syslog. The snapshots always come from the host shown; while another host is shown, this machine is not offered as a target.
- **Held while sent.** The snapshots a transfer sends are held with the tag `fstui-send`, and released once everything is received. The tag is fstui's: do not use it for holds of your own, which a transfer would release.
- **Stopping and resuming.** While the streams run, the window shows how much has been copied, the rate and the time left; `s` stops it, and so does quitting (`ctrl+c`), which works once the transfer has stopped. What arrived is kept (`zfs receive -s`, where the pool's `extensible_dataset` feature is enabled), the holds stay, and the audit log records the stream as stopped. Sending the same snapshots to the same target again resumes it first. A resumed stream keeps the options it was started with, which the target gives back: with "Raw" chosen, a stream cut off that was not raw is not resumed, since it would carry the data decrypted, and only a stream of the source's own snapshots is resumed. A partly received stream that this source cannot continue blocks the transfer until it is aborted: Abort a Partial Receive (`A` on the target) deletes what arrived of it (`zfs receive -A`). After a full stream, the target holds nothing else and is destroyed with it, so its name is typed.
- **Encryption.** "Raw" (`-w`) sends an encrypted dataset as it is on disk: it stays encrypted and the target needs no key. Without it, the data is sent decrypted, which needs the key loaded.
- **Options.** "Compressed" (`-c`, on by default) sends blocks as they are compressed on disk. "Every snapshot between" (`-I`) also sends the snapshots between the marked ones.

As a user with delegated rights, sending needs `send`, `hold` and `release` on the source, and the target needs `receive` (or `receive:append`), `create` and `mount`.

## Btrfs

Btrfs changes need root, and run on this machine only.

- **Scrub** reads every block and checks it against its checksum, repairing it from a good copy where there is one (`btrfs scrub start`). It runs in the background at idle I/O priority, as btrfsmaintenance does; `btrfs.scrub_priority: normal` uses best-effort, level 4. "Check Only, Repair Nothing" (`-r`) repairs nothing; `btrfs.scrub_read_only` sets its default. Cancel keeps where it stopped, and Resume carries on from there. The Maintenance view (6) shows its progress and what it found.
- **One device at a time on RAID5 and RAID6.** Upstream asks for scrubs of those one device at a time, so the whole filesystem is not offered; Scrub One Device takes a device ID from the Devices view (4).
- **Balance** rewrites the block groups at most so full into others, and the space they held goes back to unallocated (`btrfs balance start --bg -dusage=N -musage=M`). Usage 0 only removes empty block groups and moves nothing. The form starts at the smallest step of `btrfs.balance_data_usage` and `btrfs.balance_metadata_usage` (0 5 10 and 0 5, as btrfsmaintenance); run it again with the next step if more is needed. A balance without filters is not offered: it rewrites everything, which a filesystem rarely needs.
- **Pause, Resume, Cancel.** Pausing and cancelling wait for the block group being moved. A resumed balance runs on in the background after the change ends, and after fstui quits.

## Running

Just before running, fstui reads the system again and checks that what it showed is unchanged: the same dataset, not destroyed and recreated, with the property not changed by someone else. If anything differs, nothing runs and the window says what changed.

Commands run one at a time, without a time limit, and stop at the first failure. The result lists what ran, what failed with ZFS's message, and what did not run. A started change cannot be stopped part way, with one exception: the streams of a transfer, whose receiving side keeps what arrived (Sending snapshots).

## Saved plans

`ctrl+s` in the confirmation window saves the change, also in read-only mode. Plans (view 8) lists saved changes with their state: saved, applied, or refused and why. `enter` applies one: fstui plans it again against the system as it is then and refuses if anything it depends on has changed. Each saved plan is named by the SHA-256 of its file, for example to refer to it in a change request, and can be applied once.

Saved plans are files in `/var/lib/fstui/plans` (for other users, `$XDG_STATE_HOME/fstui/plans`, by default `~/.local/state/fstui/plans`). They hold the operation and its parameters; the commands are kept only to show what the plan was, and are never run from the file.

## Passphrases

Passphrases are typed into fields that show stars and are cleared after use. They reach `zfs` on its standard input, never on the command line, in the audit log or in a saved plan. A change with a passphrase cannot be saved for later.

## Audit log

Every step is recorded before it runs and after, as one JSON line, in `/var/log/fstui/audit.log` (readable by root only; for other users `$XDG_STATE_HOME/fstui/audit.log`) and in syslog (facility authpriv, tag `fstui`). Under `sudo`, the record names the invoking user. If the log cannot be written, fstui refuses to change anything. Plans (view 8) shows the log in its second tab, with each step's result (success, failed, or stopped for a transfer's stream stopped with `s`, whose record has `"stopped": true` and the resume token in zfs's message); `/` filters it.

## Without root

Datasets whose owner delegated permissions with `zfs allow` can be changed by other users. The menu offers only what was delegated and says what is missing for the rest; the Permissions tab of a dataset shows who may do what. Pool, device, ARC and module parameter changes need root. Linux lets only root mount, so mount and unmount need root, and a filesystem another user creates or clones stays unmounted.

## Builds without changes

`go build -tags fstui_nowrite ./cmd/fstui` leaves out every part of fstui that can change storage, for monitoring hosts. `fstui --version` lists `write` among the modules when it is included.
