#!/usr/bin/env bash
# Shadow run of "wow-build-tools release" next to semantic-release (see ci.yml).
# It only reports, in the job summary, and always exits 0.
#
#   release-next-shadow.sh base             before semantic-release: record the range
#   release-next-shadow.sh compare FROM TO  after it: compare versions and notes
#
# SEMANTIC_RELEASE_OUTCOME is the outcome of the semantic-release step, and
# WBT_BIN overrides the binary to run.
set -Eeuo pipefail
trap 'echo "::warning::release shadow run failed at line ${LINENO}"; exit 0' ERR

wbt="${WBT_BIN:-.wbt/dist/wow-build-tools}"
summary="${GITHUB_STEP_SUMMARY:-/dev/stdout}"

# version_tags keeps the MAJOR.MINOR.PATCH tags, lowest version first.
version_tags() {
	{ grep -E '^v?[0-9]+\.[0-9]+\.[0-9]+$' || true; } |
		sed -E 's/^(v?)(.*)$/\2 \1\2/' | sort -V | cut -d' ' -f2
}

skip() {
	echo "::notice::release shadow run skipped: $1"
	printf '## Release shadow run\n\nSkipped: %s.\n' "$1" >>"${summary}"
	exit 0
}

record_base() {
	local from to
	from=$(git tag --merged HEAD | version_tags | tail -n 1)
	to=$(git rev-parse HEAD)
	printf 'from=%s\nto=%s\n' "${from}" "${to}" >>"${GITHUB_OUTPUT:-/dev/stdout}"
}

has_command() {
	local help
	if ! help=$("${wbt}" release "$1" --help 2>/dev/null); then
		return 1
	fi
	[[ ${help} == *"release $1 "* && ${help} == *"--from"* ]]
}

# require_commands skips the run unless the binary has both commands.
require_commands() {
	local name found
	for name in next notes; do
		found=yes
		# shellcheck disable=SC2310 # a missing command is an answer, not a failure
		has_command "${name}" || found=no
		[[ ${found} == yes ]] ||
			skip 'this wow-build-tools release has no "release next" and "release notes" commands yet'
	done
}

# trim drops carriage returns, trailing spaces and trailing blank lines.
trim() {
	sed -e 's/\r$//' -e 's/[[:space:]]*$//' "$1" |
		awk '/^$/ { blank++; next } { while (blank > 0) { print ""; blank-- } print }'
}

compare() {
	local from="$1" to="$2" tag sr_version wbt_version today tmp verdict
	[[ -x ${wbt} ]] || skip "${wbt} is not an executable"
	require_commands
	[[ -n ${from} && -n ${to} ]] || skip "there was no previous version tag to start from"

	today=$(date -u +%F)
	tmp=$(mktemp -d)
	: >"${tmp}/outputs"
	GITHUB_OUTPUT="${tmp}/outputs" "${wbt}" release next --from "${from}" --to "${to}" >"${tmp}/next.txt"
	"${wbt}" release notes --from "${from}" --to "${to}" --date "${today}" >"${tmp}/wbt.md"
	wbt_version=$(sed -n 's/^version=//p' "${tmp}/outputs")

	tag=$(git tag --points-at "${to}" | version_tags | { grep -vxF -- "${from}" || true; } | tail -n 1)
	sr_version="${tag#v}"
	: >"${tmp}/sr.md"
	if [[ -n ${tag} ]]; then
		gh release view "${tag}" --json body --jq .body >"${tmp}/sr.md"
	fi

	if [[ ${SEMANTIC_RELEASE_OUTCOME:-success} != success ]]; then
		verdict="⚠️ semantic-release did not succeed, so this comparison may mean nothing"
	elif [[ ${sr_version} == "${wbt_version}" ]]; then
		verdict="✅ versions match"
	else
		verdict="❌ versions differ"
	fi

	trim "${tmp}/sr.md" >"${tmp}/semantic-release"
	trim "${tmp}/wbt.md" >"${tmp}/wow-build-tools"
	{
		printf '## Release shadow run\n\n%s\n\n' "${verdict}"
		printf '| | semantic-release | wow-build-tools |\n| --- | --- | --- |\n'
		printf '| Version | %s | %s |\n\n' "${sr_version:-no release}" "${wbt_version:-no release}"
		printf '~~~~text\n'
		cat "${tmp}/next.txt"
		printf '~~~~\n\n### Notes\n\n'
		if diff -u --label semantic-release --label wow-build-tools \
			"${tmp}/semantic-release" "${tmp}/wow-build-tools" >"${tmp}/diff"; then
			printf '✅ identical, ignoring trailing whitespace\n'
		else
			printf '~~~~diff\n'
			cat "${tmp}/diff"
			printf '~~~~\n'
		fi
	} >>"${summary}"
	echo "release shadow run: ${verdict}"
	rm -rf "${tmp}"
}

case "${1:-}" in
base) record_base ;;
compare) compare "${2:-}" "${3:-}" ;;
*) skip "unknown mode \"${1:-}\"" ;;
esac
