# Contributing to fstui

fstui runs as root and changes pools that hold data. Changes are reviewed with that in mind.

## Issues

Report bugs at https://github.com/nuclear-gumbo/fstui/issues. Include:

- the output of `fstui --version`;
- the terminal, its size, and the theme;
- whether fstui ran as root;
- what you did, what you expected, and what happened.

Report security problems privately, as described in [SECURITY.md](SECURITY.md).

## Before you start

Open an issue before any change larger than a fix, so the approach is agreed before you write it.

## Workflow

1. Fork the repository and clone your fork.
2. Create a branch from `main`, named after the change, e.g. `fix-io-peak`.
3. Make the change, with tests.
4. Run `make check`.
5. Open a pull request against `main`.

## Building

Requirements: Go 1.27 or newer, or Nix.

```sh
make build          # bin/fstui
make build-demo     # bin/fstui-demo: recorded output, no ZFS needed
make check          # the full checks
```

`make check` runs gofumpt, the text check (`scripts/check-text.sh`), go vet, staticcheck, golangci-lint, shellcheck, govulncheck, the tests with the race detector, and a build of every module combination. Every finding fails the check; fix them all before opening a pull request. With Nix, `nix develop` provides the tools. CI runs the build, the race tests, the module combinations and golangci-lint on every pull request; the maintainer also runs the integration tests against real ZFS pools before a release.

Build as your own user, never as root.

The demo image: `make build-demo`, then `podman build -f Containerfile.demo -t fstui-demo .`

## Tests

- Unit tests check behaviour against the man pages and the recordings in `testdata/zfs/`.
- Recordings come from real commands (`scripts/capture-golden.sh`). Do not write or edit them by hand.
- The interface is tested as a person uses it: `cmd/fstui/ui_demo_test.go` builds the demo exactly as fstui starts and drives it with keys, clicks and the wheel through `internal/ui/drive`, then checks what the screen shows. A change to a view, window, form or review comes with a scenario there that uses it with the mouse as well as the keyboard. `make check` runs them, under the race detector.
- Integration tests create real pools and run as root. Build them unprivileged:

  ```sh
  make integration-build
  sudo sh scripts/integration.sh bin/integration.test
  ```

  Run them only on a machine or VM you can afford to lose, with OpenZFS 2.3 or newer.

Test pool rules:

- Test pools are named `fstuitest_*` and live on sparse files under `/var/tmp/fstui-test/`. Test code refuses any other pool.
- Each test destroys the pools it creates. `sudo make test-clean` removes leftovers.
- Do not run pool tests in containers. A container shares the host's kernel and pools.
- No test touches a real block device unless you list its `/dev/disk/by-id` path, one per line, in `testdata/allowed-devices.conf` (ignored by git). `scripts/integration.sh` wipes every listed device before the tests (`wipefs -a` on its partitions and the disk) and refuses to run if one is mounted or in an imported pool. List only a disk whose contents you do not need.

Remote hosts are tested against the test machine itself, over SSH as root. The tests run only when `FSTUI_TEST_SSH_HOST` names an alias in root's `~/.ssh/config` that reaches root on the same machine, and `FSTUI_TEST_SSH_BADKEY` one for the same address whose known host key is wrong (the test expects a refusal). Use a key of its own, accepted only from the loopback address and restricted:

```sh
# as root, once
ssh-keygen -t ed25519 -N '' -f ~/.ssh/fstui-test-localhost
printf 'from="127.0.0.1,::1",restrict %s\n' "$(cat ~/.ssh/fstui-test-localhost.pub)" >> ~/.ssh/authorized_keys
cat >> ~/.ssh/config <<'END'
Host fstui-test-localhost
    HostName 127.0.0.1
    User root
    IdentityFile ~/.ssh/fstui-test-localhost
    IdentitiesOnly yes
END
ssh-keyscan -t ed25519 127.0.0.1 >> ~/.ssh/known_hosts   # check the key against /etc/ssh/ssh_host_ed25519_key.pub
```

Then `sudo FSTUI_TEST_SSH_HOST=fstui-test-localhost FSTUI_TEST_SSH_BADKEY=fstui-test-badkey sh scripts/integration.sh bin/integration.test`; the bad-key alias is the same entry with `UserKnownHostsFile` pointing at a file that holds another key for 127.0.0.1.

Schedules under OpenRC and cron run in throwaway rootless containers (Gentoo with OpenRC, Debian with cron), since a development machine usually has only one of them: `sh scripts/test-schedules-container.sh`, as your own user, with Podman. These tests change the system they run on; never run them outside a container.

## Screenshots

The images in `docs/images` are frames of the demo, written by a test and drawn by [freeze](https://github.com/charmbracelet/freeze):

```
FSTUI_VERSION=v0.12.0 FSTUI_SCREENSHOTS=/tmp/shots go test -tags fstui_demo -run TestScreenshots ./cmd/fstui
freeze --language ansi --window=false --background "#1d1f24" --padding 14 --font.size 14 --line-height 1.3 -o pools.svg /tmp/shots/pools.ansi
rsvg-convert -o docs/images/pools.png pools.svg
```

Do the same for `recovery`. A change to a view in an image updates the image in the same change.

## Measuring memory

A build with the tag `fstui_profile` writes a heap profile every 5 seconds to `$FSTUI_HEAPPROFILE`. Release builds do not have it.

```sh
go build -tags fstui_profile -o bin/fstui-profile ./cmd/fstui
FSTUI_HEAPPROFILE=/tmp/heap.pprof bin/fstui-profile --dry-run
go tool pprof -top -inuse_space bin/fstui-profile /tmp/heap.pprof
```

`-sample_index=alloc_space` shows everything allocated since start, which finds short spikes. Measure on a test pool with many snapshots.

## Commits

Use [Conventional Commits](https://www.conventionalcommits.org/): `type(scope): summary`, or `type: summary` when no scope helps. Types are lowercase: `feat`, `fix`, `refactor`, `perf`, `test`, `docs`, `build`, `ci`, `chore`. The scope is the area changed, such as `plan`, `remote`, `datasets` or `notify`. The summary is concise, imperative and specific, at most 72 characters, with no full stop: `fix(plan): block rollback past a clone`, `docs(readme): fix the Nix example`.

Default to the summary line alone. Add a body only when it carries something a reader would otherwise miss: a non-obvious root cause, a constraint that forced the approach, a behaviour change users will notice, or a `Fixes #N` reference. Do not restate the diff or list the files touched.

- One logical change per commit. Squash fixups before review.
- Commits are authored by the person who makes them, and that person is responsible for every line in them. No credit trailers for tools (`Co-authored-by`, `Generated-by`, `Assisted-by`) and no "Generated with" footers.
- No secrets, serial numbers, host names or other details of a real machine, and no build output.

## Pull requests

Keep each pull request to a single feature, fix or refactor. Unrelated changes, including drive-by cleanups and formatting of code you did not otherwise touch, go in separate pull requests, so each can be reviewed and reverted on its own.

The description states:

- what changed and why, with the related issue;
- how it was tested: unit tests, integration tests (with the OpenZFS version), or by hand (with the terminal);
- for UI changes, a screenshot.

List only what you did.

CI must pass.

## Review

- Review comments do not block a merge unless the reviewer marks the review "Request changes".
- Answer every comment, by changing the code or by saying why not.
- Maintainers may push small fixes, such as commit messages or formatting, to your branch before merging, and will say what they changed. To prevent this, clear "Allow edits and access to secrets by maintainers".

## Releases and signing

A release is published by pushing a tag `vX.Y.Z` whose commit has a dated `CHANGELOG.md` section for X.Y.Z. The tag must be annotated and signed with OpenPGP by a maintainer:

- `MAINTAINERS.md` lists each maintainer with the fingerprint of their primary key, and `.github/release_keys/<fingerprint in lowercase>.asc` holds that public key. `make release-policy` (part of `make check` and CI) checks that the two agree.
- The release workflow reads the list and the verifier (`scripts/verify-release-tag.sh`) from the default branch, never from the tag, and publishes only a tag whose signature is good and made by a listed key or one of its subkeys. Before publishing, it checks that the tag on GitHub is still the one it verified, and the publishing job waits in the `release` environment until a maintainer approves it on GitHub.
- Maintainer keys follow [GLEP 63](https://www.gentoo.org/glep/glep-0063.html): a certify-only primary key, one subkey per purpose, SHA-2 digests, and expiry dates renewed before they pass.
- Changing `MAINTAINERS.md` or a key file is a change of its own, reviewed like any other.


[docs/codebase.md](docs/codebase.md) maps the packages, how a read and a change flow through them, and what to touch to add a setting, a view, a change, a notification type or a backend.

- A number or choice that shapes what fstui shows or does is a setting in `internal/config/settings.go`, not a constant; `make docs` adds it to the reference.
- Only `internal/execute` starts processes: argument lists with `--` before operands, never a shell.
- Text from ZFS is untrusted. Keep it in `termtext.Text` until it is drawn.
- Wrap errors with context and keep the command's error output.
- Check every `zfs` and `zpool` flag against the installed man page.
- Packages depend on each other only as [docs/codebase.md](docs/codebase.md) lays out; golangci-lint's depguard rules enforce the ones it can (only `internal/execute` starts processes, and nothing opens network connections), and review catches the rest.
- Colours come from theme tokens (`internal/theme`). No colour or style is written into a view; if no token fits, add one to the theme with its value in every shipped theme.

### Style

- gofumpt formats; golangci-lint findings fail the build, and functions stay within its length and complexity limits (split a function rather than raise a limit or silence it).
- Go naming: identifiers in `MixedCaps` without `_`, initialisms in one case (`ZFS`, `URL`). New file names are lowercase `snake_case` (`remote_lock.go`).
- Getters are the noun, without `Get`: `Destination()`, not `GetDestination()`.
- Owned text files have no em dashes and no trailing whitespace and end with a newline (`make text`).

### Comments

Comments say what the code cannot: a limit and where it comes from (a man page, OpenZFS source), an order that matters, a check that must come first, why the obvious way would be wrong. Write about the code as it is. History, review findings and how it came to be this way belong in git and the changelog. Cut what only repeats the code.

### Interface text

Menu items, actions, buttons, window titles, settings labels and choices, section and tab titles, column headers and form field labels use Title Case, keeping articles, short conjunctions and short prepositions lowercase unless first or last (`Create Filesystem Below`, `Change Passphrase`, `Set to Default`). Hints, messages, status lines, placeholders, help text and errors stay in sentence case. Words and units a command prints (`zfs`, `ONLINE`, `GiB`) keep their own spelling.

### Documentation

A change to behaviour, a setting or a key updates the user guides in `docs/` in the same change; a change to how packages fit together updates [docs/codebase.md](docs/codebase.md). Keep code references and links in the docs accurate. A change a user would notice adds a line to `CHANGELOG.md` under "Unreleased".

## Responsibility

You are responsible for every line you submit, however it was produced. Understand it, review it before submitting, and be able to answer questions about it.

## License

fstui is licensed under GPL-3.0-or-later. Contributions are accepted under the same license.
