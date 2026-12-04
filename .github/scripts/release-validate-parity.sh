#!/usr/bin/env bash
# Checks that "wbt release validate-pr" prints the same result as
# release-validate.mjs. Run from the repo root, with tags fetched, after
# "npm ci".
#
# Usage: release-validate-parity.sh <wow-build-tools binary>
set -euo pipefail

bin=$1
failed=0

# The Node script reads the shared .releaserc.json, so wbt must use the shared
# rules too, not this repository's .wbt-release.yaml. A clone with no checkout
# has the history and no config file.
history=$(mktemp -d)
trap 'rm -rf "${history}"' EXIT
git clone --quiet --no-checkout . "${history}/repo"

# Titles with the "!" breaking marker are not compared: the Node script rejects
# them, and accepting them is an intended change.

# check <base> <head> <title> <squash allowed> <rebase allowed>
check() {
	local node wbt
	# Both exit non-zero for an invalid PR; the results are what is compared.
	node=$(node .github/scripts/release-validate.mjs validate-pr "$@" | jq -S .) || true
	wbt=$("${bin}" release validate-pr --repo-root "${history}/repo" -- "$@" | jq -S .) || true
	if [[ -n ${node} && ${node} == "${wbt}" ]]; then
		echo "ok: $*"
		return
	fi
	echo "DIFFERENT: $*"
	diff <(echo "${node}") <(echo "${wbt}") || true
	failed=1
}

check v1.1.1 v1.2.0 "feat: test feature" true true
check v1.1.1 v1.2.0 "invalid title" true true
check v1.2.2 v1.2.2 "feat: test" true true
check v1.2.2 v1.2.2 "invalid" true true
check v1.1.1 v1.2.0 "feat: test" true false
check v1.1.1 v1.2.0 "invalid" false true
check v1.1.1 v1.2.0 "feat: test" false false
check v1.1.1 v1.2.0 "locale: update zhCN" true false
check v1.1.1 v1.2.0 "toc: bump interface" true false
check v1.1.1 v1.2.0 'Revert "feat: x"' true false

exit "${failed}"
