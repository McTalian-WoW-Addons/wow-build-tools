#!/usr/bin/env bash
# Writes "upload=true" or "upload=false" to GITHUB_OUTPUT: whether this run of
# wbt-fixtures-upload.yml uploads to WoWInterface. Its test project is public, so
# a push uploads only when the WoWInterface upload code differs between the
# commits before and after it, however many commits it brought. A manual run
# always uploads.
#
# When the pushed range cannot be read this fails rather than guess. Re-running a
# failed run decides on the same range again.
#
# Environment: GITHUB_EVENT_NAME, GITHUB_SHA, GITHUB_OUTPUT and, on a push,
# BEFORE_SHA. Needs the history back to BEFORE_SHA.
set -euo pipefail

fail() {
	echo "::error::$*; run the workflow manually to upload to WoWInterface" >&2
	exit 1
}

# What `wbt upload wowi` runs, tests aside.
paths=(
	'cmd/upload.go'
	'cmd/upload_wowi.go'
	'internal/httpclient'
	'internal/upload/upload.go'
	'internal/upload/wowi.go'
	':(exclude)*_test.go'
)

case ${GITHUB_EVENT_NAME:?} in
workflow_dispatch) upload=true ;;
push)
	: "${GITHUB_SHA:?}"
	[[ ${BEFORE_SHA-} =~ ^[0-9a-f]{40}$ ]] || fail "the push names no earlier commit: '${BEFORE_SHA-}'"
	git merge-base --is-ancestor "${BEFORE_SHA}" "${GITHUB_SHA}" ||
		fail "${BEFORE_SHA} is not a known ancestor of ${GITHUB_SHA}"
	# --no-renames also lists the old name of a file moved out of these paths.
	changed=$(git diff --name-only --no-renames "${BEFORE_SHA}" "${GITHUB_SHA}" -- "${paths[@]}")
	if [[ -n ${changed} ]]; then
		printf 'WoWInterface upload code changed:\n%s\n' "${changed}"
		upload=true
	else
		echo "WoWInterface upload code is unchanged"
		upload=false
	fi
	;;
*) fail "unexpected event: ${GITHUB_EVENT_NAME}" ;;
esac

echo "upload=${upload}" >>"${GITHUB_OUTPUT:?}"
