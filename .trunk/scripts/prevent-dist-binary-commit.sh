#!/bin/sh
# Pre-commit guard: refuse to commit a locally built binary in dist/.
# A merge may carry a binary that one of its sides already has (for example the
# one a release commit on main rebuilt); anything else is refused.
set -eu

for f in dist/wow-build-tools dist/wow-build-tools.exe; do
	changed=$(git diff --cached --name-only --diff-filter=ACMR -- ":(top)${f}")
	[ -n "${changed}" ] || continue

	if git rev-parse -q --verify MERGE_HEAD >/dev/null; then
		staged=$(git rev-parse ":${f}")
		for ref in HEAD MERGE_HEAD; do
			# `continue 2` moves on to the next binary.
			[ "${staged}" != "$(git rev-parse -q --verify "${ref}:${f}" || true)" ] || continue 2
		done
	fi

	echo "error: refusing to commit generated binary ${f}"
	echo "error: unstage it with: git restore --staged ${f}"
	exit 1
done
