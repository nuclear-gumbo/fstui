# Recovering files

fstui finds files deleted or changed since a ZFS filesystem's snapshots, shows their versions, and restores them into the filesystem. It never replaces anything to do so.

![The Recovery view, a folder with a deleted and a changed file](images/recovery.png)

## Browsing

The Recovery view (`6`) lists the filesystems; `enter` browses one. `R` on a filesystem in Datasets (`2`), or **Recover Deleted or Changed Files** (`f`) in the changes of a filesystem or a snapshot, opens it there too. The browser starts at the filesystem's top folder and lists what is there now and what its snapshots hold:

- **deleted**: in a snapshot, not here now. The SNAPSHOT column names the newest snapshot holding it.
- **changed**: here now, and a snapshot holds another version.
- **new**: here now, in none of the snapshots read.
- Unmarked entries are the same now as in every snapshot holding them.

| Key | Action |
|---|---|
| `enter` | Open a folder (a deleted one too, read from its snapshots), or list a file's versions |
| `backspace` | Up a folder; `esc` too, and at the top it goes back to the list |
| `a` | Restore the selected entry: from the newest snapshot holding another version, or the version selected |
| `.` | Show or hide temporary files |
| `d` | Show deleted entries only, or everything |

A click selects an entry, and a click on the selected entry opens it. A file's versions are listed newest first.

Versions are told apart by size and modification time. A file rewritten with the same size and time counts as the same version.

## What is hidden

Temporary files are hidden until `.` shows them. The summary line counts them. By default they are editor swap and backup files, lock files, partial downloads and caches: `*.swp`, `*~`, `.#*`, `#*#`, `*.tmp`, `*.part`, `*.crdownload`, `.~lock.*#`, `~$*`, `.nfs*`, `.Trash-*`, `.cache`, `__pycache__`, `*.pyc` and a few more. `recovery.hide` replaces the list ([configuration.md](configuration.md)):

```yaml
recovery:
  hide: ["*.swp", "*~", "*.tmp", "*.bak"]
  snapshots: 50   # the newest snapshots read for each folder
```

Each snapshot read is mounted by ZFS until it is unused for five minutes, so fstui reads the newest `recovery.snapshots` (50) for each folder. The summary line says when more exist.

## Who sees what

fstui reads the files through `MOUNTPOINT/.zfs/snapshot` with your own permissions. Run as another user than root, it lists only what you could list yourself in those folders, now and in the snapshots. It counts a snapshot whose copy of a folder you may not open, and shows nothing of it. fstui does not use `zfs diff` to find files, since `zfs diff` names every changed file whatever its permissions.

A symbolic link never leads the browser out of the filesystem.

## Restoring

`a`, or a version chosen in a file's versions, opens the changes for that file or folder as that snapshot holds it. Both need write mode:

- **Restore** puts it back at its own path when nothing is there now, and otherwise beside it as `NAME.restored-SNAPSHOT`. Confirmed with `y`.
- **Restore Replacing the Current** first moves what is there now aside as `NAME.before-restore-YYYYMMDD-HHMMSS`, in the same folder, then restores in its place. Nothing is deleted. Confirmed with `y`, then `enter`.

On another host, fstui reads the folders with `ls` over SSH and restores with that host's `cp` and `setpriv`, under the same rules. The host needs GNU `ls` and `cp`.

A folder is restored whole, with everything in it. A file in a deleted folder is restored once the folder is: fstui says so.

The restore is a copy, shown in full before you confirm and recorded in the audit log:

```
setpriv --reuid=1000 --regid=1000 --init-groups -- cp --archive --no-target-directory --update=none-fail -- /tank/home/.zfs/snapshot/daily-2/documents/report.odt /tank/home/documents/report.odt
```

- `cp --archive` keeps owners, modes, times, links and ACLs. `--update=none-fail` fails rather than replace anything that appeared since you looked. This needs GNU coreutils 9.5 or later (Debian 13, Proxmox VE 9). With an older `cp` the restore is listed as unavailable, with the version found.
- **Who copies.** The folder restored into decides. When someone other than root owns it, the copy runs as that user, with their own groups, through `setpriv`. A folder whose owner has no account on the machine (in `/etc/passwd`, for another host) is refused. They can then write only where they could anyway, so a symbolic link they put on the way leads nowhere new. A file restored this way belongs to them, and the preview says so when it was someone else's. When root owns the folder, every folder from `/` down must belong to root and be writable by no one else, or the restore is refused.
- Just before the copy, fstui reads those folders and the names it creates again, and stops if anything changed.

## When it cannot

The browser says why, in place of the list:

- The filesystem is not mounted, or its key is not loaded.
- Its `snapdir` property is `disabled`, which closes `.zfs/snapshot`. Set it to `hidden`, the default, in its Properties.
- It has no snapshots.

The read-only build (`fstui_nowrite`) browses but does not restore.
