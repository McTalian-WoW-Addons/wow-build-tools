#!/usr/bin/env bash
# Run `wow-build-tools toc update` for each addon directory and write
# JSON_OUTPUT to $GITHUB_OUTPUT.
#
# Env:
#   WBT_BIN       path to the wow-build-tools binary
#   ADDON_DIRS    addon directories, one per line ("." = current directory)
#   UPDATE_ARGS   other flags for `toc update`, space-separated
#
# Callers of the public action may run bash 3.2 (macOS): no `mapfile`, and under
# `set -u` an array that can be empty must be expanded as ${A[@]+"${A[@]}"}.
set -euo pipefail

TRIMMED=$(sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//' -e '/^$/d' <<<"${ADDON_DIRS}")
DIRS=()
while IFS= read -r line; do
	if [[ -n ${line} ]]; then
		DIRS+=("${line}")
	fi
done <<<"${TRIMMED}"
if [[ ${#DIRS[@]} -eq 0 ]]; then
	DIRS=(.)
fi
read -r -a ARGS <<<"${UPDATE_ARGS-}"

RESULTS=()
for dir in "${DIRS[@]}"; do
	DIR_ARGS=()
	if [[ ${dir} != "." ]]; then
		DIR_ARGS=(-a "${dir}")
	fi
	# Capture JSON from stdout only. Log messages go to stderr and are left
	# to flow into the job log - merging them into $OUTPUT puts them inside
	# the payload and breaks the jq parse later.
	if ! OUTPUT=$("${WBT_BIN}" toc update ${DIR_ARGS[@]+"${DIR_ARGS[@]}"} ${ARGS[@]+"${ARGS[@]}"} --json --no-splash); then
		echo "::error::Failed to update TOC versions in '${dir}'. See the log above for details."
		echo "${OUTPUT}"
		exit 1
	fi
	RESULTS+=("${OUTPUT}")
done

# A single directory passes its result through untouched.
if [[ ${#DIRS[@]} -gt 1 ]]; then
	COMBINED='{"total_added": 0, "total_removed": 0, "addons": {}}'
	for i in "${!DIRS[@]}"; do
		if ! COMBINED=$(jq --arg dir "${DIRS[i]}" --argjson result "${RESULTS[i]}" \
			'.total_added += ($result.total_added // 0)
			| .total_removed += ($result.total_removed // 0)
			| .addons[$dir] = $result' <<<"${COMBINED}"); then
			echo "::error::Invalid JSON output from wow-build-tools for '${DIRS[i]}':"
			echo "${RESULTS[i]}"
			exit 1
		fi
	done
	OUTPUT=${COMBINED}
fi

{
	echo "JSON_OUTPUT<<EOF"
	echo "${OUTPUT}"
	echo "EOF"
} >>"${GITHUB_OUTPUT}"
