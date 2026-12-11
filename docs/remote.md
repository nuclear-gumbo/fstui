# Other hosts

fstui can show the pools of remote hosts, reached over SSH, and change them: every view works as on the machine it runs on, and `W` switches to write mode there. A Proxmox VE cluster's nodes are found on their own.

## Setting up a host

1. Make sure `ssh HOST` logs in without a password prompt, with a key or through your SSH agent, and that the host's key is in your `known_hosts`: if `ssh HOST` asks "Are you sure you want to continue connecting?", check the fingerprint and answer yes once. fstui never asks for a password, a key passphrase or a new host key; it uses the OpenSSH client with your `~/.ssh/config`, so host aliases, `User`, `Port`, `IdentityFile` and `ProxyJump` all apply.
2. Log in as root, or as a user with `zfs allow` permissions. fstui does not use `sudo`.
3. Add it in the Config view's Hosts tab (`9`, then the last tab): `a`, a name, and the destination; `t` tests the connection. Or name it in `config.yaml`:

   ```yaml
   hosts:
     - name: pve1                 # what fstui shows and --host takes
       destination: root@pve1     # an alias from ~/.ssh/config, or user@host
       identity_file: ~/.ssh/fstui_ed25519   # optional: log in with this key alone
   ```

   Without `identity_file`, fstui uses `remote.identity_file` if it is set, else whatever key your ssh configuration and agent offer. In the Config view, both list the private keys in your `~/.ssh` to choose from. A key file set either way is the only one ssh tries for that host (`IdentitiesOnly`).

Then `fstui --host pve1` opens it, or `H` inside fstui lists the hosts and switches to one. The status bar names the host and says `root over SSH`, or the user ID fstui has there.

### Security keys

A FIDO key (`ed25519-sk`, `ecdsa-sk`) that needs a touch works, with one catch: ssh asks for the touch on the terminal or through `ssh-askpass`, and under fstui it has neither, so nothing says so. When a host's line stays at "reading…", touch the key. One touch per host is enough until the connection has been unused for `remote.persist`. `fstui watch` runs with no one to touch a key: give the machine it runs on a key of its own for the hosts it checks (`remote.identity_file`, or `identity_file` per host), limited on each host with `from=` in `authorized_keys` if you like.

## What fstui checks first

Before it reads a host, fstui checks that:

- the login shell passes arguments on unchanged (sh, bash, dash or zsh; csh and fish are refused);
- `zfs`, `zpool` and `env` are in `/usr/sbin`, `/usr/bin`, `/sbin` or `/bin`, owned by root and writable by no one else, as fstui requires locally;
- the OpenZFS release is 2.3 or newer.

Write mode there also needs `flock`, `logger` and `cat` in those directories, owned the same way: every Linux distribution has them (util-linux and coreutils).

Every command then runs by that absolute path with a fixed environment, and names are quoted so the host's shell cannot read them as anything else. fstui's SSH sessions forward nothing to the host (no agent, X display or ports, whatever your `~/.ssh/config` sets for interactive logins) and run no `LocalCommand`. A host whose key is unknown or has changed is refused, not added.

One SSH connection per host is shared by every read, and by every fstui you run as the same user, such as the `fstui watch` service and fstui on the screen as root. It closes once nothing has used it for `remote.persist` (a minute); fstui never closes it itself, since that would cut off the others' reads. `remote.connect_timeout` and `remote.alive_interval` bound connecting and a quiet connection ([reference](configuration.md#reference)).

## Changes on another host

`W` on another host switches to write mode there, after the same confirmation as locally. Then:

- **One fstui at a time.** fstui holds the host's own write-mode lock (`/run/fstui.lock` for root, `/run/user/UID/fstui.lock` otherwise) through an SSH session for as long as write mode lasts, so an fstui running on that host, or another one reaching it over SSH, stays read-only. If that session ends (the network drops, the host reboots), fstui goes back to read-only at once and says so, and a change running then stops before its next step; `W` takes the lock again.
- **Every change is recorded twice**: in this machine's audit log, with the host named (`host` in the record; the Audit tab shows it before the command), and in the host's own syslog through `logger`, tagged `fstui` like a local record.
- **Saved plans belong to their host.** A plan saved while showing pve1 is applied only while showing pve1: on another host the same dataset names may be different datasets.
- **A dropped connection is not a failure.** If the connection ends while a step runs, fstui cannot know whether the change was made. It says so, stops the plan, reads the pools again and never repeats the step; check what the step did before running it again. A step SSH never started (the host was unreachable or refused the login) is reported as not run.
- **What is offered**: the ZFS changes, checked against what `zfs allow` grants the login on the host when it is not root. Changes that pick disks (create a pool, add, attach, replace) are disabled for now, since fstui does not list another host's disks; ARC and module settings need tools fstui does not check on a host and are refused. The Schedules tab always shows this machine and never changes another.

Changes run as the login on the host; fstui does not use `sudo` there either.

## Proxmox VE

On a Proxmox VE node, run as root, `H` also lists the cluster's other nodes from `/etc/pve`, and reaches them the way the cluster does (by address, with the node's own known-hosts file). From a workstation, a listed host that is a Proxmox VE node adds the other nodes of its cluster to the list, marked "listed by" that host, reached as the same user by node name; your SSH configuration or DNS has to resolve those names. They are that host's word, so fstui connects to one only when you choose it, and the dashboard's hosts panel leaves them out.

## The dashboard

Add `hosts` to `dashboard.panels` for a panel with one line per host: its pools and their health, or why it could not be read, read every `refresh.hosts` (60 seconds) while the dashboard is shown.

## Notifications

`fstui check` and `fstui watch` look at the hosts in `notifications.hosts`; `local` is the machine they run on. In the Hosts tab, `space` ticks a machine in or out of that list.

```yaml
notifications:
  hosts: [local, pve1, pve2]
```

Each host's messages name it ("pve1: tank is DEGRADED"), and what was sent is kept per host. A host that cannot be reached is sent once as a problem of its own, and again when it is back. The heartbeat URL is requested once per check, not per host. See [notifications.md](notifications.md).

## From a machine without storage

fstui needs neither ZFS nor Btrfs on the machine it runs on. With neither there, it opens on the Config view, says there is nothing to show here, and `H` lists your hosts; add them in the Config view's Hosts tab. `fstui check` and `fstui watch` check the hosts in `notifications.hosts`; if `local` is listed, this machine is left out with a notice. The build still needs each filesystem the hosts use ([install.md](install.md#without-zfs-or-without-btrfs)).

## Without other hosts

A build with the tag `fstui_noremote` (Gentoo USE flag `remote` off) leaves all of this out and never runs `ssh`: [install.md](install.md#without-other-hosts).

## Btrfs on other hosts

fstui shows a host's Btrfs filesystems, devices, errors and space from its sysfs, read with `grep`, `ls` and `cat` from the system directories, checked as `zfs` is. Subvolumes, snapshots, scrub status, device sizes and changes need the kernel's ioctls, so they are shown only on the machine fstui runs on. A host with Btrfs and without ZFS is shown with its Btrfs views alone. `fstui check` and `fstui watch` check a host's Btrfs filesystems as they do this machine's, but for scrub errors and age, which need the scrub status read there.
