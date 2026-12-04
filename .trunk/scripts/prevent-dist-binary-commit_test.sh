#!/bin/sh
# Tests prevent-dist-binary-commit.sh against throwaway repositories.
set -eu

hook="$(cd "$(dirname "$0")" && pwd)/prevent-dist-binary-commit.sh"
tmp=$(mktemp -d)
trap 'rm -rf "${tmp}"' EXIT

# Keep the temp repos independent of the caller's git setup. When this runs from
# a git hook, variables such as GIT_DIR would point back at the real repository.
local_vars=$(git rev-parse --local-env-vars)
# shellcheck disable=SC2086 # one variable name per word
unset ${local_vars}
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@example.invalid
export GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.invalid

bin=dist/wow-build-tools
failures=0

commit_all() {
	git add -A -f
	git commit -qm "$1"
}

# A repo on branch `feature`, with a newer binary released on `main`.
new_repo() {
	rm -rf "${tmp}/repo"
	git init -q -b main "${tmp}/repo"
	cd "${tmp}/repo"
	mkdir dist
	echo v1 >"${bin}"
	commit_all initial
	git switch -qc feature
	echo feature >feature.txt
	commit_all feature
	git switch -q main
	echo v2 >"${bin}"
	commit_all release
	git switch -q feature
}

# Merge `main` into the current branch, stopping before the commit.
start_merge() {
	merge_output=$(git merge --no-ff --no-commit main 2>&1) || {
		echo "${merge_output}"
		exit 1
	}
}

# expect <allow|refuse> <description>
expect() {
	if output=$("${hook}" 2>&1); then
		got=allow
	else
		got=refuse
	fi
	if [ "${got}" = "$1" ]; then
		echo "ok   - $2"
	else
		echo "FAIL - $2: wanted $1, got ${got}"
		echo "${output}"
		failures=$((failures + 1))
	fi
}

new_repo
start_merge
expect allow "merge carrying main's binary"

new_repo
start_merge
echo local >"${bin}"
git add -f "${bin}"
expect refuse "merge with the binary changed to something new"

new_repo
echo local >"${bin}"
git add -f "${bin}"
expect refuse "locally built binary in a normal commit"

new_repo
echo more >>feature.txt
git add feature.txt
expect allow "normal commit without dist/"

new_repo
echo local >dist/wow-build-tools.exe
git add -f dist/wow-build-tools.exe
expect refuse "locally built .exe in a normal commit"

new_repo
start_merge
echo local >dist/wow-build-tools.exe
git add -f dist/wow-build-tools.exe
expect refuse "locally built .exe added during a merge"

if [ "${failures}" -ne 0 ]; then
	echo "${failures} hook test(s) failed"
	exit 1
fi
