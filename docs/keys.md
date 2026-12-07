# Keys

`?` in fstui lists the keys of the current view. Every key below can be rebound in the configuration file ([configuration.md](configuration.md#keys)), except the letters in the change menus.

## Everywhere

| Key | Action |
|---|---|
| `0`-`9` | Dashboard, Pools, Datasets, Snapshots, Volumes, ARC, I/O, Events, Plans, Config |
| `0`-`9` in the Btrfs views | Dashboard, Filesystems, Subvolumes, Snapshots, Devices, Space, Maintenance, Events, Plans, Config |
| `Z`, `B` | The ZFS views, the Btrfs views, when fstui has both ([usage.md](usage.md#zfs-and-btrfs)) |
| `j` `k`, `down` `up` | Move |
| `g` `G`, `home` `end` | First, last |
| `h` `l`, `left` `right` | Previous and next tab; in Datasets, collapse and expand |
| `enter`, `space` | Open |
| `esc`, `q` | Back; quit at the top |
| `ctrl+c` | Quit |
| `?` | Help |
| `H` | Other hosts: list them and switch to one ([remote.md](remote.md)) |
| `r` | Read now |
| `b` | Exact byte counts or IEC units |
| `a` | Changes for the selection |
| `n` | New snapshot of the selected dataset |
| `W` | Write mode on or off |

## In some views

| Key | View | Action |
|---|---|---|
| `x` | Pools | Hide a warning for the session |
| `i` | Pools, History tab | Show or hide internal events |
| `enter`, `r`, `c` | Pools, Tune tab | Show the details; measure again; measure compression per file |
| `s`, `S` | Snapshots, a dataset's Snapshots tab | Sort by the next column; reverse the order |
| `m`, `M` | Datasets, Snapshots | Mark for one change to several; clear the marks |
| `=` | Snapshots | What changed since the snapshot (`zfs diff`) |
| `e` | Snapshots | Estimate the size of a `zfs send` |
| `/` | Events, audit log | Filter by text |
| `P`, `v`, `c` | Events | Next pool, minimum severity, class |
| `f`, `F` | Events | Next saved filter; follow the newest event |
| `p`, `w`, `u`, `d` | Config, General tab | Review the change as a diff, write it, revert to the previous file, discard |
| `t` | Config, Notifications tab | Send a test message to the selected channel |
| `a`, `enter`, `d` | Config, Notifications tab | Add a channel, edit the selected one, remove it (press twice) |
| `s` | Config, Notifications tab | Set up sending: open the Schedules tab on `fstui watch`, its change ready |
| `a`, `enter`, `d` | Config, Hosts tab | Add a host, change the selected one, remove it (press twice) |
| `space`, `t` | Config, Hosts tab | Send notifications about the selected machine or not; test its connection |
| `space`, `enter` | Config, Alerts tab | Turn the selected alert on or off; change its pools, channels and thresholds |
| `a`, `d` | Config, Alerts tab | Add your own alert; remove your own (press twice) |
| `p`, `w` | Config, Notifications and Alerts tabs | Review the changes as a diff, write them |
| `a`, `r` | Config, Schedules tab | Change the selected schedule (write mode); read the schedules again |

In the send size window, `c`, `w` and `I` switch compressed, raw and intermediate snapshots, and `t` sets a capacity.

## Forms and confirmations

| Key | Action |
|---|---|
| `tab`, `down`, `up` | Next or previous field |
| `space` | Switch a field on or off; next choice |
| `enter` | Next field; on the last one, show the change |
| `ctrl+enter` | Show the change from any field (`alt+enter` in terminals that send ctrl+enter as enter) |
| `y` | Choose the change's button in a confirmation |
| `n`, `esc` | Cancel |
| `ctrl+s` | Save the change for later, in Plans |

## Change menus

`a` opens the changes for the selection. Changes that are not possible now are listed below "Unavailable" with the reason.

### Btrfs filesystem

| Key | Change |
|---|---|
| `s` | Scrub |
| `d` | Scrub One Device |
| `r` | Resume the Scrub |
| `c` | Cancel the Scrub |
| `b` | Balance Nearly Empty Block Groups |
| `p` | Pause the Balance |
| `R` | Resume the Balance |
| `C` | Cancel the Balance |

### Pool

| Key | Change |
|---|---|
| `s` | Start a Scrub |
| `p` | Pause the Scrub |
| `r` | Resume the Scrub |
| `S` | Stop the Scrub |
| `e` | Check Known Errors Only |
| `t` | Trim |
| `i` | Initialize Free Space |
| `c` | Clear Errors |
| `A` | Add Devices |
| `C` | Take a Checkpoint |
| `D` | Discard the Checkpoint |
| `L` | Look at the Checkpoint, Read-Only |
| `w` | Rewind to the Checkpoint |
| `X` | Cancel the Removal of a vdev |
| `x` | Export the Pool |
| `u` | Upgrade: Enable New Features |
| `N` | Create a New Pool |
| `I` | Import a Pool |

With no pool imported, the Pools view offers `N` and `I` only.

### Device (Pools, Topology tab, `enter`, then a device)

| Key | Change |
|---|---|
| `o` | Bring Online |
| `f` | Take Offline |
| `c` | Clear Its Errors |
| `a` | Attach a Device: Mirror It, or Widen Its raidz |
| `r` | Replace It |
| `d` | Detach It from Its Mirror |
| `R` | Remove from the Pool (with its mirror, if any) |

### Properties

`e` on a filesystem or volume lists the properties fstui changes, each with its value (sizes in GiB and TiB) and where the value comes from: set here, inherited from a parent, the default, or received. The selected one is explained below the list. `enter` changes it: a property with fixed values (on/off, `sync`, `xattr`…) opens a list to pick from, the others a form filled with the value now (a size such as `750G`, a path). `i` makes a value set here inherit again, `a` adds a user property (`module:name`). Every change goes through the usual confirmation.

### Filesystem

| Key | Change |
|---|---|
| `s` | Create Snapshot |
| `n` | Create Filesystem Below |
| `E` | Create Encrypted Filesystem Below |
| `v` | Create Volume Below |
| `p` | Promote Clone |
| `A` | Abort a Partial Receive |
| `m` | Rename |
| `e` | Properties |
| `o` | Mount |
| `U` | Unmount |
| `D` | Destroy |
| `l` | Load Key |
| `u` | Unload Key |
| `c` | Change Passphrase |

With several filesystems marked, `s` creates one snapshot of each.

### Volume

| Key | Change |
|---|---|
| `s` | Create Snapshot |
| `z` | Resize |
| `p` | Promote Clone |
| `A` | Abort a Partial Receive |
| `m` | Rename |
| `e` | Properties |
| `D` | Destroy |

### Snapshot

| Key | Change |
|---|---|
| `h` | Hold |
| `u` | Release a Hold |
| `b` | Create Bookmark |
| `c` | Clone |
| `r` | Rename |
| `R` | Roll Back to This Snapshot |
| `d` | Destroy |
| `s` | Send to a Dataset |

With several snapshots marked:

| Key | Change |
|---|---|
| `h` | Hold All |
| `u` | Release a Hold on All |
| `d` | Destroy All |
| `s` | Send to a Dataset |

### Tune tab

The changes the findings point to, when there are any: `r` sets a dataset's `recordsize`, `c` its `compression`, `p` a module parameter (`zfs_prefetch_disable`, `zfs_arc_meta_balance`) until the next reboot, `s` the ARC limits.

### ARC

| Key | Change |
|---|---|
| `s` | Set ARC Limits Now |
| `b` | Keep ARC Limits After Reboot |

### Schedule (Config, Schedules tab)

| Key | Change |
|---|---|
| `w`, `m`, `o` | A scrub or trim weekly, monthly, off |
| `n`, `o` | `fstui check` or `fstui watch` on, off |

