#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Keeps only what a scenario changes: each SCENARIO directory in DIR loses
# the files identical to BASE's, lists BASE's files it lacks in
# removed.txt, and names BASE in base.txt. internal/recordings merges them
# back. Run by the capture scripts after recording.
#
#   sh scripts/dedupe-recordings.sh DIR BASE SCENARIO...
set -eu

dir=$1
base=$2
shift 2
[ -d "$dir/$base" ] || {
	echo "dedupe-recordings: no $dir/$base" >&2
	exit 1
}
for s in "$@"; do
	[ "$s" = "$base" ] && continue
	[ -f "$dir/$s/base.txt" ] && continue # already reduced
	(
		cd "$dir/$base"
		find . -type f | sort | while read -r f; do
			if [ ! -e "../$s/$f" ]; then
				echo "${f#./}" >> "../$s/removed.txt"
			elif cmp -s "$f" "../$s/$f"; then
				rm "../$s/$f"
			fi
		done
	)
	find "$dir/$s" -depth -type d -empty -delete
	echo "$base" > "$dir/$s/base.txt"
done
