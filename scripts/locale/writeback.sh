#!/usr/bin/env bash
# Locale write-back for ci.yml's opt-in "locale-writeback" input.
#
#   writeback.sh repair     before "release publish": move keys that an earlier
#                           tag already shipped from the token region to their
#                           version region, and push that to the branch
#   writeback.sh writeback  after a release: do the same for the tag just
#                           released, retrying when the push is rejected
#
# Both run "wbt locale writeback", which moves keys, not text, so a run with
# nothing to move changes nothing and a repeated run is safe.
#
# Environment:
#   WBT                  wow-build-tools binary
#   LOCALE_DIRS          locale directories, one per line, from the repository
#                        root. Default: ADDON_NAME's locale directory (LOCALE_DIR,
#                        or <ADDON_NAME>/locale) and <name>/locale for each of
#                        ADDON_NAMES, all under PROJECT_ROOT
#   LOCALE_IGNORE_DELETED  optional enUS.lua paths to pass as --ignore-deleted
#   BRANCH               release branch (default main)
#   ATTEMPTS             write-back push attempts (default 3)
set -euo pipefail

mode=${1:-}
branch=${BRANCH:-main}
attempts=${ATTEMPTS:-3}
: "${WBT:?WBT is required}"

if [[ -z ${LOCALE_DIRS:-} ]]; then
	: "${ADDON_NAME:?ADDON_NAME or LOCALE_DIRS is required}"
	prefix=${PROJECT_ROOT:+${PROJECT_ROOT%/}/}
	LOCALE_DIRS="${prefix}${LOCALE_DIR:-${ADDON_NAME}/locale}"
	for name in ${ADDON_NAMES:-}; do
		LOCALE_DIRS+=$'\n'"${prefix}${name}/locale"
	done
fi

if ! "${WBT}" locale writeback --help >/dev/null 2>&1; then
	echo "::error::the wow-build-tools binary at wbt-ref has no 'locale writeback'; use a newer wbt-ref"
	exit 1
fi

git_commit() {
	git -c user.name="${GIT_AUTHOR_NAME:-github-actions[bot]}" \
		-c user.email="${GIT_AUTHOR_EMAIL:-41898282+github-actions[bot]@users.noreply.github.com}" \
		-c commit.gpgsign=false -c core.hooksPath=/dev/null commit -q "$@"
}

# move_keys runs the move in every locale directory and stages the result.
# It sets "changed" when a file was rewritten.
move_keys() {
	local dir args
	changed=false
	while IFS= read -r dir; do
		[[ -n ${dir} ]] || continue
		args=(--dir "${dir}")
		while IFS= read -r ignored; do
			[[ -n ${ignored} ]] && args+=(--ignore-deleted "${ignored}")
		done <<<"${LOCALE_IGNORE_DELETED:-}"
		"${WBT}" locale writeback "${args[@]}"
		git add -- "${dir}"
	done <<<"${LOCALE_DIRS}"
	if ! git diff --cached --quiet; then
		changed=true
	fi
}

latest_tag() {
	git tag --merged HEAD --list 'v*' --sort=-v:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -n1 || true
}

case "${mode}" in
repair)
	# A stable tag on HEAD means there is nothing to release or an unfinished
	# release to resume. A commit here would move the branch past that tag, which
	# "release publish" refuses to finish.
	if git tag --points-at HEAD | grep -qE '^v[0-9]+\.[0-9]+\.[0-9]+$'; then
		echo "HEAD is a release; no locale repair"
		exit 0
	fi
	move_keys
	if [[ ${changed} != true ]]; then
		echo "no released locale keys under the token region"
		exit 0
	fi
	git_commit -m "chore(locale): move released keys to their version region [skip ci]"
	# A rejected push means the branch moved. "release publish" then releases
	# nothing, and the run for the newer commit repairs and releases.
	if git push --no-verify origin "HEAD:refs/heads/${branch}"; then
		echo "pushed the locale repair to ${branch}"
	else
		echo "::warning::${branch} moved while repairing the locale files; the run for the newer commit releases"
	fi
	;;
writeback)
	for ((i = 1; i <= attempts; i++)); do
		git fetch -q --force --tags origin "${branch}"
		git checkout -q --force --detach "origin/${branch}"
		move_keys
		if [[ ${changed} != true ]]; then
			echo "no released locale keys under the token region; no commit"
			exit 0
		fi
		tag=$(latest_tag)
		git_commit -m "chore(locale): write back ${tag:-the release} locale keys"
		if git push --no-verify origin "HEAD:refs/heads/${branch}"; then
			echo "wrote back ${tag:-the release} locale keys to ${branch}"
			exit 0
		fi
		echo "push rejected (attempt ${i} of ${attempts}); ${branch} moved"
		sleep $((i * 2))
	done
	echo "::error::could not push the locale write-back to ${branch} after ${attempts} attempts"
	exit 1
	;;
*)
	echo "usage: $0 repair|writeback" >&2
	exit 2
	;;
esac
