#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Owned text files: no em dashes, no trailing whitespace, a final newline.
# Recordings under testdata are command output and are left as they are.

set -eu
cd "$(dirname "$0")/.."

dash=$(printf '\342\200\224')
fail=0
git ls-files | grep -E '\.(go|md|sh|yml|yaml|nix|json|tape)$|^Makefile$|^Containerfile' |
	grep -v -E '^(testdata|vendor)/' > "${TMPDIR:-/tmp}/fstui-text.$$"
while IFS= read -r f; do
	if grep -q "$dash" "$f"; then
		echo "$f: an em dash"
		fail=1
	fi
	if grep -n -E '[[:space:]]+$' "$f" | head -3 | sed "s|^|$f:|" | grep .; then
		fail=1
	fi
	if [ -s "$f" ] && [ "$(tail -c 1 "$f" | od -An -tx1 | tr -d ' ')" != 0a ]; then
		echo "$f: no newline at the end"
		fail=1
	fi
done < "${TMPDIR:-/tmp}/fstui-text.$$"
rm -f "${TMPDIR:-/tmp}/fstui-text.$$"
if [ "$fail" -ne 0 ]; then
	echo "check-text: fix the lines above" >&2
	exit 1
fi
echo "check-text: all pass"
