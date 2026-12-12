# Using fstui

fstui has ten views, numbered 0 to 9; the number keys switch between them. Lists move with `j` and `k` (or the arrows), `enter` opens the selected item's detail, and `h` and `l` switch the detail's tabs. `?` lists every key of the current view; [keys.md](keys.md) has them all.

With the mouse (`mouse: true`, the default), a click on a view's name switches to it, a click on a row selects it, and the wheel scrolls. Windows (menus, forms, the confirmation, the host list) take the mouse too: a click selects a row, and a click on the selected one does what `enter` does; in a confirmation, a click on a button moves the focus to it and a second click presses it, so confirming takes as many steps as it does with keys, and one that asks for the name typed still asks for it. A click outside a list, menu or message closes it, as `esc` does; outside a form it does nothing, so nothing typed is lost.

On a machine with neither ZFS nor a mounted Btrfs, fstui opens on the host list, or, with no hosts set up yet, on the Config view's Hosts tab, where they are added.

Data is read again in the background: by default pools every 5 seconds, datasets every 15, the ARC every second while shown (`refresh:` in [configuration.md](configuration.md#reference)). After a slow read, fstui waits at least four times as long as it took before the next (`limits.slow_read_factor`). The status bar shows the host, the mode, whether fstui runs as root, and how old the data is. `H` lists other hosts and switches to one ([remote.md](remote.md)). `r` reads now. `b` switches every size between IEC units (`1.5 GiB`) and exact bytes.

## 0 Dashboard

One screen for leaving open: the pools with health, capacity, errors and warnings; recent error and warning events; I/O per pool; the ARC's size and hit ratio; and running scrubs, resilvers, RAIDZ expansions and vdev removals with their progress. `fstui --dashboard` starts here.

## 1 Pools

Every imported pool with health, capacity, fragmentation and device errors. Below the list, warnings: a degraded pool, a pool over the capacity or fragmentation threshold, an overdue scrub, a checkpoint held for long. `x` hides a warning for the session.

The detail has six tabs:

- **Topology**: the device tree with states and error counts; ZFS's explanation of a problem and what to do; scrub, resilver, expansion and removal progress; the checkpoint; which systemd timer or cron job scrubs the pool. `enter` moves into the tree to select a device, whose changes `a` then offers.
- **Capacity**: which datasets hold the space.
- **Properties**: every pool property with its source and a line of help.
- **Features**: feature flags and their states.
- **History**: `zpool history`, newest first; `i` adds internal events. The most recent 10,000 commands and 10,000 internal events are kept (`limits.history_entries`). Reading it needs root.
- **Tune**: whether the pool's settings fit how it is used, measured while the tab is open from `/proc/spl/kstat/zfs` and `zpool iostat`; no root needed. Five questions: write amplification, record size against request size, where memory would buy speed, what limits the pool, how well data compresses. Each gets a verdict (fits, worth a look, mismatch, not enough data yet), the figure behind it and what would change it. Write amplification and what limits the pool need a minute of activity (`tune.min_window`; every limit behind the verdicts is a `tune.` setting).
  `r` measures again, `enter` shows the details, `a` offers the changes the findings point to. `c` reads every file's size and allocation for the compression question: metadata only, at most 200,000 files or 60 seconds (`tune.walk_files`, `tune.walk_time`).

## 2 Datasets

Filesystems and volumes as a tree; `h` and `l` collapse and expand. A dataset can only grow into its pool's free space, so AVAIL is what is left there, unless the dataset's own quota or refquota leaves less: then AVAIL is in the warning colour and marked `*`, and the detail says which limit it is. Change it with `a`, `e` (Properties, [changes.md](changes.md)). The detail's tabs:

- **Capacity**: used space by reason (the dataset's own data, snapshots, children, reservations), written since the last snapshot, compression ratio.
- **Properties**: every property with its source and help.
- **Snapshots**: the dataset's snapshots; `s` and `S` sort.
- **Permissions**: what `zfs allow` delegates on the dataset, and to whom.

`R` on a filesystem, or Recover Deleted or Changed Files in its changes (`a`) or a snapshot's, opens it in Recovery (`6`).

## 3 Snapshots

Every snapshot of every pool, with creation time, used and referenced space, holds and clones. The list is read once when the view opens, which takes `zfs` about half a second per thousand snapshots; `r` reads it again. `s` and `S` sort.

- `m` marks snapshots for one change to several (hold, release, destroy); `M` clears the marks.
- `=` shows what changed between the snapshot and now (`zfs diff`).
- `e` estimates how large a `zfs send` of the marked snapshots, or of the selected one, would be: a full stream of the oldest per dataset, then increments. `c`, `w` and `I` switch to compressed, raw, or every snapshot in between; `t` sets a capacity such as a tape (`18TB` is decimal, `16T` binary) and shows how full it gets. The commands are shown for copying; nothing is sent.

## 4 Volumes

Every volume with its size, used and referenced space, block size, whether it is sparse, encryption, and its device under `/dev/zvol`.

## 5 Performance

Two tabs, ARC and I/O; `h` and `l` or a click switch them.

**ARC**: the ARC's size against its target, minimum and maximum, and the memory available; its size and hit ratio over the last five minutes (`charts.arc_window`); what it holds (data and metadata, recently and frequently used, compressed size); and the L2ARC when there is one. `a` changes the size limits.

**I/O**: read and write rates and their peaks per pool, from `zpool iostat`. The selected pool's rates over the last ten minutes as charts (`charts.io_window`, `charts.io_keep`), and its devices' operations, rates and wait times over the last second.

## 6 Recovery

The filesystems on the left, with the space their snapshots hold. `enter` browses one: what was deleted or changed since its snapshots, each file's versions, and restoring them ([recovery.md](recovery.md)).

## 7 Events

What the kernel reported (`zpool events`), newest first, with the selected event's fields on the right. `/` filters by text; `P`, `v` and `c` step through pools, minimum severities and classes; `f` steps through saved filters ([configuration.md](configuration.md)). `F` follows the newest event; moving away from it pauses, and new events are counted.

## 8 Plans

Two tabs: changes saved for later, and the audit log of every change fstui has run. `enter` on a saved plan makes it, after planning it again against the system as it is then. `/` filters the audit log. [changes.md](changes.md) describes both.

## 9 Config

Three tabs:

- **General**: the settings in groups (display, warnings, refresh, charts, dashboard, events, limits, check, schedules, Tune, remote hosts). `enter` opens a group, which lists each setting by name with its value; the one selected is described below the list, with the file it comes from (the default, or the file that set it, drop-ins included). `enter` edits a value; for a key file (`remote.identity_file`) it lists the private keys in your `~/.ssh` to choose from, with None and Type a Path; `p` shows the change to the file that sets it as a diff, `w` writes it, `u` restores the previous version, `d` discards unsaved edits.
- **Schedules**: the scrub and trim of each pool, and `fstui check --new` ([check.md](check.md)): when they run, when next, and what runs them (a systemd timer, cron). Schedules fstui did not write, such as Debian's monthly scrub, are listed too so nothing runs twice, and so is a `fstui watch` service left from before 0.12, to be turned off. In write mode, `a`, or a click on the selected one, changes it: weekly, monthly or off for a scrub or trim, on or off for the check. Each change shows the files it writes in full and the commands it runs, and asks y then enter ([configuration.md](configuration.md#schedules)).
- **Hosts**: the remote hosts fstui reaches over SSH, and which machines `fstui check` looks at (ticked with `space`; this machine is `local`). `a` adds a host with a name, an SSH destination and optionally a key file (`enter`, `space` or a click on that field lists the keys in `~/.ssh`, with Type a Path), `enter` changes one, `d` twice removes one, `t` tests the connection; `p` reviews the change to `config.yaml` and `w` writes it. Without the remote module this tab is left out ([remote.md](remote.md)).

## ZFS and Btrfs

fstui shows ZFS, Btrfs, or both. With both, the view bar starts with the one shown, `ZFS:` or `Btrfs:`, and `Z` and `B` switch between them. Plans and Config are the same in both. Views with the same number come back where you were.

Which one fstui opens on is `ui.storage` in [configuration.md](configuration.md#reference), or `--storage` for one run: `zfs`, `btrfs`, or `auto`, the first with something to show, ZFS first. Without the ZFS tools or kernel module, the Btrfs views are shown alone, and the status bar says why ZFS is not.

The Btrfs views read the kernel's own records, not the text of the `btrfs` command, and every user may see them, but for Maintenance, which needs root:

- **0 Dashboard**: the filesystems with their state and space, what is wrong, and the latest changes. `fstui --dashboard` starts here.
- **1 Filesystems**: each mounted filesystem, its state, profiles, space and mount points, with what is wrong listed below: a device missing, a degraded mount, device errors, RAID5 or RAID6 for metadata or data, a profile conversion that did not finish, or too little unallocated space for new metadata (upstream's rule: on a filesystem over 50 GiB, 1 GiB times the devices plus two; `thresholds.btrfs_unallocated`).
- **2 Subvolumes** and **3 Snapshots**: by path, with when each was made and whether it is read-only, and what each snapshot was taken of. Root sees them all; another user sees those below directories it may open, and the view says so.
- **4 Devices**: each device's node, size, what is allocated on it, its state and its error counters.
- **5 Space**: what is allocated and used by type and profile, the global reserve, and the space not yet allocated.
- **6 Maintenance**: each filesystem's last scrub (finished, running, aborted or interrupted, when it started, how long it took, the errors it found and fixed) and the balance running or paused, with its progress. Read with `btrfs scrub status` and `btrfs balance status`, which need root.
- **7 Events**: what changed while fstui ran, newest first: a device missing or back, error counts rising, a degraded mount, a balance or device replace starting and ending, a filesystem mounted or gone. Btrfs keeps no event log a program can read, so fstui compares one read with the next (`refresh.btrfs`); `events.retention` changes are kept.

## Without root

Everything is shown to other users except pool history and kernel events, which `zpool history` and `zpool events` refuse them. Changes need root, or permissions delegated with `zfs allow` for dataset and snapshot changes ([changes.md](changes.md#without-root)).
