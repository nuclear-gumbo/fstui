#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Tests verify-release-tag.sh with throwaway keys: a tag signed by a
# listed key's subkey passes; a wrong commit, an unsigned or lightweight
# tag, a stranger's signature, a key file holding another key and a key
# file no row lists all fail.

set -u

here=$(cd "$(dirname "$0")" && pwd)
verifier=$here/verify-release-tag.sh
t=$(mktemp -d)
# shellcheck disable=SC2329 # run by the EXIT trap
cleanup() {
	for h in "$t/maint" "$t/other"; do gpgconf --homedir "$h" --kill all 2>/dev/null || true; done
	rm -rf "$t"
}
trap cleanup EXIT

gen() { gpg --batch --pinentry-mode loopback --passphrase '' "$@" 2>/dev/null; }
newest() { gpg --with-colons --list-keys 2>/dev/null | awk -F: "/^$1:/"'{s=1; next} s && /^fpr:/{f=$10; s=0} END{print f}'; }
git_t() { git -c user.name=t -c user.email=t@example.invalid -c gpg.format=openpgp "$@"; }

export GNUPGHOME="$t/maint"
mkdir -m 700 "$GNUPGHOME"
gen --quick-generate-key "Test Maintainer <m@example.invalid>" ed25519 cert 1y
primary=$(newest pub)
gen --quick-add-key "$primary" ed25519 sign 1y
sub=$(newest sub)
mkdir -p "$t/policy/.github/release_keys" "$t/repo"
# shellcheck disable=SC2016 # Markdown backticks, not a command
printf '| Maintainer | Primary key fingerprint |\n|---|---|\n| Test | `%s` |\n' "$primary" > "$t/policy/MAINTAINERS.md"
keyfile="$t/policy/.github/release_keys/$(echo "$primary" | tr 'A-F' 'a-f').asc"
gpg --armor --export "$primary" > "$keyfile"

cd "$t/repo" || exit 1
git init -q
git_t commit -q --allow-empty -m one
commit=$(git rev-parse HEAD)
git_t tag -s -u "$sub!" -m signed v1.0.0
git_t tag -a -m unsigned v1.0.1
git_t tag v1.0.2

export GNUPGHOME="$t/other"
mkdir -m 700 "$GNUPGHOME"
gen --quick-generate-key "Stranger <s@example.invalid>" ed25519 sign 1y
stranger=$(newest pub)
git_t tag -s -u "$stranger" -m stranger v1.0.3
gpg --armor --export "$stranger" > "$t/stranger.asc"
unset GNUPGHOME

failed=0
check() {
	want=$1
	shift
	if sh "$verifier" "$@" > /dev/null 2> "$t/err"; then got=pass; else got=fail; fi
	if [ "$got" != "$want" ]; then
		echo "FAIL: want $want, got $got: $* ($(tr '\n' ' ' < "$t/err"))"
		failed=1
	fi
}

check pass check-policy "$t/policy"
check pass verify "$t/policy" "$t/repo" v1.0.0 "$commit"
check fail verify "$t/policy" "$t/repo" v1.0.0 0000000000000000000000000000000000000000
check fail verify "$t/policy" "$t/repo" v1.0.1
check fail verify "$t/policy" "$t/repo" v1.0.2
check fail verify "$t/policy" "$t/repo" v1.0.3
cp "$keyfile" "$t/policy/.github/release_keys/0000000000000000000000000000000000000000.asc"
check fail check-policy "$t/policy"
rm "$t/policy/.github/release_keys/0000000000000000000000000000000000000000.asc"
cp "$keyfile" "$t/keep.asc"
cp "$t/stranger.asc" "$keyfile"
check fail check-policy "$t/policy"
cp "$t/keep.asc" "$keyfile"
check pass verify "$t/policy" "$t/repo" v1.0.0

[ "$failed" -eq 0 ] && echo "verify-release-tag: all cases pass"
exit "$failed"
