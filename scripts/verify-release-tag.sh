#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Release signing policy (MAINTAINERS.md):
#
#   verify-release-tag.sh check-policy POLICY
#       every row of POLICY/MAINTAINERS.md has exactly one public key in
#       POLICY/.github/release_keys/<lowercase fingerprint>.asc whose
#       primary key has that fingerprint, and no other key file exists.
#
#   verify-release-tag.sh verify POLICY REPO TAG [EXPECTED_COMMIT]
#       the policy holds, TAG in REPO is an annotated tag on
#       EXPECTED_COMMIT (when given), and its OpenPGP signature is good and
#       made by a listed primary key or one of its subkeys. Prints the tag
#       object's id.
#
# Keys are read into a temporary keyring; no keyserver is asked and the
# caller's own keyring is not touched.

set -eu

die() {
	echo "verify-release-tag: $*" >&2
	exit 1
}

home=$(mktemp -d)
trap 'rm -rf "$home"' EXIT
export GNUPGHOME="$home"
chmod 700 "$home"

# fingerprints prints the primary fingerprints listed in MAINTAINERS.md:
# the second column of each table row that holds 40 hexadecimal digits.
fingerprints() {
	# shellcheck disable=SC2016 # Markdown backticks, not a command
	sed -n 's/^| *[^|]* *| *`\{0,1\}\([0-9A-Fa-f]\{40\}\)`\{0,1\} *|.*$/\1/p' "$1/MAINTAINERS.md" | tr 'a-f' 'A-F'
}

check_policy() {
	policy=$1
	[ -f "$policy/MAINTAINERS.md" ] || die "no MAINTAINERS.md in $policy"
	keys="$policy/.github/release_keys"
	fprs=$(fingerprints "$policy")
	[ -n "$fprs" ] || die "MAINTAINERS.md lists no maintainer"
	for fpr in $fprs; do
		file="$keys/$(echo "$fpr" | tr 'A-F' 'a-f').asc"
		[ -f "$file" ] || die "no public key for $fpr ($file)"
		primaries=$(gpg --batch --with-colons --import-options show-only --import "$file" 2>/dev/null |
			awk -F: '$1 == "pub" { p = 1; next } p && $1 == "fpr" { print $10; p = 0 }')
		[ "$primaries" = "$fpr" ] || die "$file must hold exactly the key $fpr, not: $primaries"
		gpg --batch --quiet --import "$file" 2>/dev/null || die "cannot import $file"
	done
	for file in "$keys"/*.asc; do
		[ -e "$file" ] || continue
		name=$(basename "$file" .asc | tr 'a-f' 'A-F')
		echo "$fprs" | grep -qx "$name" || die "$file belongs to no row of MAINTAINERS.md"
	done
}

verify() {
	policy=$1 repo=$2 tag=$3 expected=${4:-}
	check_policy "$policy"
	[ "$(git -C "$repo" cat-file -t "refs/tags/$tag" 2>/dev/null)" = tag ] ||
		die "$tag is not an annotated tag"
	if [ -n "$expected" ]; then
		commit=$(git -C "$repo" rev-parse "refs/tags/$tag^{commit}")
		[ "$commit" = "$expected" ] || die "$tag points at $commit, not $expected"
	fi
	status=$(git -C "$repo" verify-tag --raw "$tag" 2>&1 >/dev/null) || true
	for bad in BADSIG ERRSIG EXPSIG EXPKEYSIG REVKEYSIG NO_PUBKEY KEYEXPIRED KEYREVOKED; do
		if echo "$status" | grep -q "^\[GNUPG:\] $bad\b"; then
			die "$tag: the signature is not acceptable ($bad)"
		fi
	done
	echo "$status" | grep -q '^\[GNUPG:\] GOODSIG ' || die "$tag carries no good signature"
	# VALIDSIG <key> <date> <time> <expiry> <version> <reserved> <pubkey algo>
	# <hash algo> <class> <primary key fingerprint>
	primary=$(echo "$status" | awk '$1 == "[GNUPG:]" && $2 == "VALIDSIG" { print toupper($12) }')
	[ -n "$primary" ] || die "$tag: no valid signature"
	fingerprints "$policy" | grep -qx "$primary" || die "$tag is signed by $primary, which MAINTAINERS.md does not list"
	git -C "$repo" rev-parse "refs/tags/$tag"
}

case "${1:-}" in
check-policy)
	[ $# -eq 2 ] || die "usage: $0 check-policy POLICY"
	check_policy "$2"
	echo "verify-release-tag: the policy holds"
	;;
verify)
	[ $# -ge 4 ] && [ $# -le 5 ] || die "usage: $0 verify POLICY REPO TAG [EXPECTED_COMMIT]"
	verify "$2" "$3" "$4" "${5:-}"
	;;
*)
	die "usage: $0 check-policy POLICY | verify POLICY REPO TAG [EXPECTED_COMMIT]"
	;;
esac
