# Installing fstui

fstui is one static binary, `fstui`. It needs Linux with OpenZFS 2.3 or newer (userland and kernel module; `zfs version` shows both) and a terminal of at least 80 by 24 cells. Building needs Go 1.27 or newer.

## Release binary

Each [release](https://github.com/nuclear-gumbo/fstui/releases) has:

- `fstui-<version>-linux-amd64`: the binary, built without cgo;
- `fstui-<version>.tar.xz`: the source with its Go dependencies, for building offline;
- `SHA256SUMS`: checksums of both.

```sh
v=0.12.0
curl -fLO https://github.com/nuclear-gumbo/fstui/releases/download/v$v/fstui-$v-linux-amd64
curl -fLO https://github.com/nuclear-gumbo/fstui/releases/download/v$v/SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS &&
  sudo install -m 0755 fstui-$v-linux-amd64 /usr/local/bin/fstui
```

The checksum protects the download. That the files were built by this repository's release workflow from the tagged source can be checked too, from 0.9.5 on, with the GitHub CLI:

```sh
gh attestation verify fstui-$v-linux-amd64 --repo nuclear-gumbo/fstui
```

From 0.9.6 on, each release tag is signed with OpenPGP by a maintainer listed in [`MAINTAINERS.md`](../MAINTAINERS.md). To check one in a clone:

```sh
gpg --import .github/release_keys/*.asc
git tag -v v$v
```

`git tag -v` reports a good signature from Graham Cashin. Compare the primary key fingerprint it shows with `MAINTAINERS.md`.

## Go

```sh
go install github.com/nuclear-gumbo/fstui/cmd/fstui@latest
```

The binary lands in `$(go env GOPATH)/bin`. `fstui --version` reports the module version.

## Nix

```sh
nix run github:nuclear-gumbo/fstui
```

On NixOS, add the flake as an input (`inputs.fstui.url = "github:nuclear-gumbo/fstui";`) and `inputs.fstui.packages.x86_64-linux.default` to `environment.systemPackages`. NixOS keeps `zfs` in `/run/current-system/sw/bin`, where fstui does not look yet; see [troubleshooting.md](troubleshooting.md#zfs-or-zpool-is-not-found).

## From source

```sh
git clone https://github.com/nuclear-gumbo/fstui.git
cd fstui
make build
sudo make install
```

`make build` writes `bin/fstui`. `make install` copies it to `/usr/local/bin`, and the manual page `fstui(1)` to `/usr/local/share/man/man1`; it never compiles, so nothing is built as root. `PREFIX`, `BINDIR`, `MANDIR`, `DESTDIR` and a packager's `GOFLAGS` are honoured.

Distribution packages of OpenZFS 2.3: on Debian 13, `zfsutils-linux` and `zfs-dkms` in `contrib`, with Go 1.27 in `trixie-backports`; on Gentoo, `sys-fs/zfs` and `sys-fs/zfs-kmod` 2.3 or newer.

## Debian

On Debian 13 (trixie), OpenZFS is in `contrib`, and Go 1.27 in `trixie-backports`. Enable both in `/etc/apt/sources.list.d/`, then:

```sh
sudo apt install linux-headers-amd64 zfs-dkms zfsutils-linux
sudo apt install -t trixie-backports golang-go
sudo apt install make xz-utils curl
```

The release binary (above) needs none of the Go tools. To build from the release's source, which carries its Go dependencies, offline and as your user:

```sh
v=0.12.0
curl -fLO https://github.com/nuclear-gumbo/fstui/releases/download/v$v/fstui-$v.tar.xz
curl -fLO https://github.com/nuclear-gumbo/fstui/releases/download/v$v/SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
tar -xJf fstui-$v.tar.xz
cd fstui-$v
GOFLAGS="-mod=vendor -trimpath" make build VERSION=$v
sudo make install
```

## Gentoo

fstui is in the [nuclear-gumbo overlay](https://github.com/nuclear-gumbo/gentoo-overlays) as `sys-fs/fstui`, keyworded `~amd64`:

```sh
eselect repository add nuclear-gumbo git https://github.com/nuclear-gumbo/gentoo-overlays.git
emaint sync -r nuclear-gumbo
echo "sys-fs/fstui ~amd64" >> /etc/portage/package.accept_keywords/fstui
emerge --ask sys-fs/fstui
```

The USE flags `zfs`, `btrfs`, `remote` and `write`, all on by default, leave out ZFS, Btrfs, other hosts and changes to storage (below); at least one of `zfs` and `btrfs` is needed. The ebuild builds from the release's source with its vendored modules and runs the tests with `FEATURES=test`.

## Without the code that changes storage

```sh
go build -tags fstui_nowrite -o fstui ./cmd/fstui
```

This binary only reads: write mode, the change menus, schedule changes, saved plans and the audit log are not in it. `fstui check` is, since it changes nothing. `fstui --version` lists the compiled-in modules; `write` is absent from this build.

## Without other hosts

```sh
go build -tags fstui_noremote -o fstui ./cmd/fstui
```

This binary looks at the machine it runs on only: `--host`, the host list (`H`), the Config view's Hosts tab, Proxmox VE discovery and checks of other hosts are left out, and it never runs `ssh`.

## Without ZFS or without Btrfs

```sh
go build -tags fstui_nobtrfs -o fstui ./cmd/fstui
go build -tags fstui_nozfs -o fstui ./cmd/fstui
```

The first binary has no Btrfs views, checks or changes; the second no ZFS ones. Neither contains the other backend's code. A binary with both shows whichever the machine has; with both there, `Z` and `B` switch between them.

These tags choose which filesystems fstui understands, here and on other hosts alike: to look after ZFS hosts from a laptop without ZFS, keep ZFS in the build. On a machine with neither filesystem, fstui still starts, says there is nothing to show here, and offers the host list (`H`) and the Config view; `fstui check` checks the hosts in `check.hosts` and leaves this machine out.

Tags combine: `-tags "fstui_nowrite fstui_noremote"`. The Gentoo ebuild maps the USE flags `zfs`, `btrfs`, `write` and `remote` to these tags.

## Demo container

```sh
podman run -it --rm -e COLORTERM ghcr.io/nuclear-gumbo/fstui-demo
```

The demo runs fstui on output recorded from OpenZFS 2.3.9 pools, with simulated I/O and ARC activity. It runs no `zfs` or `zpool` command, needs no ZFS, and behaves as fstui does on a real system:

- In write mode every change is carried out on the demo's copy of the pools, in memory: snapshots, filesystems and volumes; scrubs, device states and checkpoints; creating, importing, exporting and upgrading pools; adding, attaching, replacing, detaching and removing devices; rewinding to a checkpoint; the ARC limits.
- `B` shows four Btrfs filesystems, from sysfs recorded on Linux 6.12: `home` (RAID1), `photos` (RAID1 with a device missing), `bulk` (RAID5, metadata too) and `system`. Their subvolumes, snapshots, device sizes and scrub history are made up. Scrubs and balances run for a minute or so and end; they can be cancelled, paused and resumed.
- The Tune tab measures kernel statistics replayed from a real pool under known workloads.
- Recovery (`6`) browses made-up files of `tank/home` and its snapshots, in a temporary directory; restores copy files there. On a node of the demo's cluster, its first filesystem gets two snapshots and the same files.
- The Schedules tab changes schedules in a systemd of the demo's own, in a temporary directory removed when fstui exits.
- `fstui check` looks at the demo's pools and Btrfs filesystems, keeping its state apart from a real check's.

`docker run` works the same way. `-e COLORTERM` passes on whether your terminal shows full colour; without it the container sees only `TERM=xterm-256color`, and every colour is drawn from the 256-colour palette, close to but not the theme's own.
