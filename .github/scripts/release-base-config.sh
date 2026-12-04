#!/usr/bin/env bash
# Prints the "release validate-pr" flags, one per line, that make it follow the
# release config of the base commit, so that a pull request cannot change the
# rules it is validated against.
#
# Usage: release-base-config.sh <wow-build-tools binary> <repository> <base commit> <file to write>
#
# Prints nothing for a binary without these flags: it reads no repository config.
# Fails when the base commit cannot be read.
set -euo pipefail

bin=$1 repo=$2 base=$3 out=$4
name=.wbt-release.yaml

help=$("${bin}" release validate-pr --help 2>/dev/null) || exit 0
[[ ${help} == *--default-config* ]] || exit 0

if ! git -C "${repo}" cat-file -e "${base}^{commit}"; then
	echo "release-base-config: base commit ${base} is not in ${repo}" >&2
	exit 1
fi
entry=$(git -C "${repo}" ls-tree "${base}" -- "${name}")
if [[ -z ${entry} ]]; then
	# Without this flag wbt would read the file in the checkout.
	echo --default-config
	exit 0
fi
git -C "${repo}" show "${base}:${name}" >"${out}"
printf '%s\n' --config "${out}"
