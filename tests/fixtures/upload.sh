#!/usr/bin/env bash
# Uploads the fixture package to the test project of one distro, as an alpha.
# wbt-fixtures-upload.yml runs it with that distro's token and nothing else.
#
# Usage: tests/fixtures/upload.sh <curse|wago|wowi> <wbt binary> <release dir>
#
# It uses `wbt upload`, which takes the project ID from its flag and reads no
# TOC or .pkgmeta, and has no GitHub upload. It refuses any ID but the test
# project's, and fails when wbt would have skipped the upload and exited 0.
#
# Environment: CURSE_PROJECT_ID and CF_API_KEY, WAGO_PROJECT_ID and
# WAGO_API_TOKEN, or WOWI_PROJECT_ID and WOWI_API_TOKEN; GITHUB_SHA,
# GITHUB_RUN_NUMBER and GITHUB_RUN_ATTEMPT.
set -euo pipefail

fail() {
	echo "::error::$*" >&2
	exit 1
}

[[ $# -eq 3 ]] || fail "usage: $0 <curse|wago|wowi> <wbt binary> <release dir>"
distro=$1

# The test projects of "WBT Release Process Checker". The workflow names them
# too; changing a target takes both.
case ${distro} in
curse)
	id_var=CURSE_PROJECT_ID test_id=1853737 id_flag=--curseId
	token_var=CF_API_KEY success="Successfully uploaded to CurseForge!"
	;;
wago)
	id_var=WAGO_PROJECT_ID test_id=aN0ajQ6j id_flag=--wagoId
	token_var=WAGO_API_TOKEN success="Successfully uploaded to Wago.io!"
	;;
wowi)
	id_var=WOWI_PROJECT_ID test_id=27348 id_flag=--wowiId
	token_var=WOWI_API_TOKEN success="Successfully uploaded to WoW Interface!"
	;;
*) fail "unknown distro: ${distro}" ;;
esac

project_id=${!id_var-}
[[ ${project_id} == "${test_id}" ]] ||
	fail "${id_var} is '${project_id}', but only the test project ${test_id} may be uploaded to"
[[ -n ${!token_var-} ]] || fail "${token_var} is empty or not set"
: "${GITHUB_SHA:?}" "${GITHUB_RUN_NUMBER:?}" "${GITHUB_RUN_ATTEMPT:?}"

wbt=$(realpath -e "$2")
release_dir=$(realpath -e "$3")
chmod +x "${wbt}"

shopt -s nullglob
zips=("${release_dir}"/*.zip)
[[ ${#zips[@]} -eq 1 ]] || fail "expected one zip in ${release_dir}, found ${#zips[@]}"

fixture=$(cd "$(dirname "$0")/addon/WBTReleaseProcessChecker" && pwd)
interfaces=$(sed -n 's/^## Interface:\(.*\)$/\1/p' "${fixture}"/*.toc |
	tr -d ' \r' | tr ',' '\n' | sort -un | paste -sd, -)
[[ ${interfaces} =~ ^[0-9]+(,[0-9]+)*$ ]] || fail "no interface versions in ${fixture}: '${interfaces}'"

# Unique per attempt, so that a re-run never repeats an earlier file's name. It
# says "alpha" because WoWInterface has no release type.
version="alpha-${GITHUB_SHA:0:7}-${GITHUB_RUN_NUMBER}.${GITHUB_RUN_ATTEMPT}"

# wbt loads a .env file from its working directory.
work=$(mktemp -d)
trap 'rm -rf "${work}"' EXIT
printf 'Automated upload test of wow-build-tools at %s. Not for players.\n' "${GITHUB_SHA}" >"${work}/changelog.md"

args=(upload "${distro}" "${id_flag}" "${test_id}"
	--input "${zips[0]}"
	--label "WBTReleaseProcessChecker-${version}"
	--interface-versions "${interfaces}"
	--changelog "${work}/changelog.md")
if [[ ${distro} == wowi ]]; then
	args+=(--project-version "${version}")
else
	args+=(--release-type alpha)
fi

cd "${work}"
CI=true "${wbt}" --boring "${args[@]}" 2>&1 | tee "${work}/output.log"
grep -qF "${success}" "${work}/output.log" || fail "wbt exited 0 without uploading"
