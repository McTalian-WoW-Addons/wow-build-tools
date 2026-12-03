#!/usr/bin/env bash
# Runs "wbt release validate-pr" next to the Node validator and reports any
# difference in labels in the job summary. It never fails the job.
#
# Usage: release-validate-shadow.sh <node-result.json> <validate-pr arguments...>
set -uo pipefail

node_result=$1
shift
bin="$(dirname "$0")/../../dist/wow-build-tools"
summary=${GITHUB_STEP_SUMMARY:-/dev/stdout}

report() {
	printf '%s\n' "$@" >>"${summary}"
}

skip() {
	echo "::notice title=wbt validator shadow run skipped::$1"
	report "### wbt validator (shadow)" "" "Skipped: $1"
	exit 0
}

# Prints what is compared: whether the PR passes, and its labels.
outcome() {
	jq -er 'select(.valid != null) | "valid=\(.valid) labels=\((.labels // []) | sort | join(" "))"' "$1" 2>/dev/null
}

# A binary without the subcommand may still print the help of a parent command.
help=$("${bin}" release validate-pr --help 2>/dev/null)
[[ ${help} == *--commits-file* ]] || skip "the wow-build-tools binary at wbt-ref has no 'release validate-pr' command."

expected=$(outcome "${node_result}") || skip "the Node validator produced no result to compare with."

wbt_result=$(mktemp)
"${bin}" release validate-pr "$@" >"${wbt_result}" 2>&1
cat "${wbt_result}"

if ! actual=$(outcome "${wbt_result}"); then
	echo "::warning title=wbt validator shadow run failed::wbt release validate-pr produced no result; see the job summary."
	output=$(head -c 4000 "${wbt_result}" || true)
	report "### wbt validator (shadow)" "" "Failed to produce a result:" "" '```text' "${output}" '```'
elif [[ ${actual} == "${expected}" ]]; then
	report "### wbt validator (shadow)" "" "Matches the Node validator: \`${actual}\`"
else
	echo "::warning title=wbt validator label difference::Node: ${expected} / wbt: ${actual}"
	report "### wbt validator (shadow)" "" "**Differs from the Node validator.**" "" \
		"| Validator | Outcome |" "| --- | --- |" "| node | \`${expected}\` |" "| wbt | \`${actual}\` |"
fi
exit 0
