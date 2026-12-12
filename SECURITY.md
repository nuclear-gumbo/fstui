# Security

fstui is usually run as root on machines that hold important data. Report security problems privately.

## Reporting

Use GitHub's private vulnerability reporting: the **Report a vulnerability** button under the repository's Security tab. You can also send a direct message on Matrix to `@gumbo:goc.dev`, or send me an email to `goc@tuta.com`. Do not open a public issue for a vulnerability.

Include the fstui version (`fstui --version`), what an attacker controls (for example a dataset name, a property value or a configuration file), what happens, and how to reproduce it. You will get an answer, and a fix will be released, credited to you if you wish, before the details are made public.

## Supported versions

Only the latest release. Fixes are released as new versions, not backported.

## Scope

In scope, for example:

- Text from ZFS or Btrfs (pool, dataset and subvolume names, labels, mount points, property values, hold tags, error output), or from another host, reaching the terminal unsanitised: escape sequences, bidirectional text.
- fstui running a program other than the system's tools it names (`zfs`, `zpool`, `btrfs`, and the others in `internal/execute`), found only in the system directories and owned by root, or passing them arguments it did not intend.
- File recovery showing a user names or contents they could not read themselves, reading outside the filesystem, or a restore writing anywhere but the path it showed, replacing a file, or running as root through a folder someone else can change.
- Btrfs read through the kernel's interfaces giving a wrong answer a user can steer: a forged subvolume entry, a path that leads to another filesystem than the one shown or changed, a buffer read past its end.
- A user other than root gaining privileges through fstui: its lock, audit log, saved plans, configuration or theme files.
- A change running without the confirmation it should ask for, or after the system changed since it was shown.
- A passphrase appearing on a command line, in the audit log, in a saved plan or in an error message.
- Other hosts over SSH: connecting to a host or with a key the configuration does not name, accepting an unknown or changed host key, running anything there but the tools its probe found and checked, a command line built from what the host sent, or trusting the host's answers (its file contents, command output and sysfs) beyond the size and format fstui expects. A host is untrusted, its root included.
- Write mode on another host: a change running without that host's lock, or after the lock was lost.
- fstui opening a network connection itself: it reaches other hosts only through `ssh`.
- A schedule, unit, cron line or init script that runs as root something other than a root-owned fstui, or that another user can change.
- The demo build or its container reaching a real pool.

## Known limits

- `zpool history` prints commands and property values as they were given, line breaks included, and has no other output format. A user allowed to set a property can make the pool's History tab show lines that look like further entries. fstui shows the history as text only and acts on none of it. The Events view does not have this limit: it tells the kernel's fields apart from such lines.
