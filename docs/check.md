# fstui check

`fstui check` looks at every pool and Btrfs filesystem once, prints what is wrong, and exits. It changes nothing and sends nothing: cron, a systemd unit or a monitoring system acts on its output and its exit status.

```
$ sudo fstui check
error    tank is DEGRADED: 1 device OFFLINE
warning  backup is 85% full
ZED is running and sends ZFS events by email.
```

Run it as root to see kernel events and pool history.

## What it reports

The problems the views show, at the same thresholds (`thresholds:` in [configuration.md](configuration.md)):

- a pool that is not ONLINE, and files with data errors;
- a pool past `thresholds.capacity_warn` (a warning) or `capacity_error` (an error), and free space fragmented past `fragmentation_warn`;
- a scrub older than `scrub_overdue_days`, and a checkpoint held longer than `checkpoint_age`;
- the zfs commands and the kernel module at different versions;
- a Btrfs filesystem missing a device, with device errors, short of unallocated space, with RAID5 or RAID6 metadata, with an unfinished conversion, with errors from its last scrub, or not scrubbed for `scrub_overdue_days`;
- kernel events at error level since the last `fstui check --new`. Until it has run once none are reported, since the kernel keeps events from long before.

## Exit status

| Status | Meaning |
|---|---|
| 0 | Nothing wrong (information, such as a resilver running, is not a problem). |
| 1 | A warning. |
| 2 | An error. Wrong options also exit 2, with a message on stderr. |
| 3 | A pool, filesystem or host could not be read at all. |

These are the statuses monitoring systems that run plugins expect (Nagios, Icinga, Checkmk and others), so `fstui check` can be one of their checks as it is.

## Only what changed: `--new`

`fstui check --new` prints the problems that are new since the last run, or have changed (a pool going from nearly full to full), and `cleared` lines for those that went away. When nothing changed it prints nothing. The exit status is the same as without `--new`. The last run's problems are kept in the state directory (`~/.local/state/fstui/check`, or `/var/lib/fstui/check` as root). Only `--new` changes them: a `fstui check` by hand reads them and leaves them, so it hides nothing from a scheduled one.

## Running it on a schedule

The Schedules tab of the Config view (`9`) turns a schedule of `fstui check --new` on or off, every `schedules.check_every`:

- **cron** mails what a job prints, to root or `MAILTO`, when the machine can send mail: you hear of a problem once, and once more when it clears.
- **systemd** runs `fstui-check.timer`. Its output is in the journal (`journalctl -u fstui-check`), and `fstui-check.service` is marked failed while a problem is open, so `systemctl --failed` lists it. For mail, add an `OnFailure=` unit of your own that sends it.

ZFS's own ZED can mail ZFS events as they happen (`/etc/zfs/zed.d/zed.rc`); `fstui check` says whether it does.

## Other hosts

`check.hosts` lists the machines it looks at, by name from `hosts:`, with `local` for this one; unset, it looks at this machine only. In the Config view's Hosts tab, `space` ticks a machine in or out. Each host's report is headed by its name, and a host that cannot be reached is reported as a problem of its own.

```yaml
check:
  hosts: [local, pve1, pve2]
  timeout: 5m     # a check that takes longer is stopped and reported
```

## Before 0.12

fstui 0.8 to 0.11 sent messages itself (ntfy, webhooks, email and others) and ran `fstui watch` as a service. Both are gone. A `notifications:` section is reported once and otherwise ignored, and `secrets.yaml` is no longer read. `notifications.hosts` is now `check.hosts`. A `fstui watch` service left on shows in the Schedules tab, to be turned off.
