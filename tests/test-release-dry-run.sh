#!/usr/bin/env bash
# Dry runs the release step of ci.yml's release job on this repository's own
# history and .wbt-release.yaml, with wow-build-tools built from this checkout.
#
# It runs in a throwaway clone whose only remote is a local bare repository, so
# even a release that ignored --dry-run could not reach GitHub through it. Run
# it without GitHub credentials all the same.
#
# Needs the full history, git, go and python3 with PyYAML.
set -euo pipefail

wbt=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "${tmp}"' EXIT

# shellcheck source=tests/release-step.sh
source "${wbt}/tests/release-step.sh"
publish=$(release_publish_step "${wbt}")

shallow=$(git -C "${wbt}" rev-parse --is-shallow-repository)
if [[ ${shallow} != false ]]; then
	echo "the release dry run needs the full history" >&2
	exit 1
fi

(cd "${wbt}" && go build -o "${tmp}/wow-build-tools" .)

# Keep release publish from reading this CI run, and git from using the
# runner's credentials or settings.
for name in $(compgen -e); do
	case "${name}" in
	CI | GITHUB_* | GH_TOKEN | GIT_*) unset "${name}" ;;
	*) ;;
	esac
done
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1

# The origin gets this commit as main, and the tags in its history.
git init -q --bare -b main "${tmp}/origin.git"
refspecs=(HEAD:refs/heads/main)
tags=$(git -C "${wbt}" tag --merged HEAD)
for tag in ${tags}; do
	refspecs+=("refs/tags/${tag}:refs/tags/${tag}")
done
git -C "${wbt}" -c core.hooksPath=/dev/null push -q "file://${tmp}/origin.git" "${refspecs[@]}"
git clone -q "file://${tmp}/origin.git" "${tmp}/clone"
cd "${tmp}/clone"

# The step runs the binary in .wbt/dist; .wbt-release.yaml releases the one in
# dist.
mkdir -p .wbt/dist dist
echo '.wbt/' >>.git/info/exclude
cp "${tmp}/wow-build-tools" .wbt/dist/wow-build-tools
cp "${tmp}/wow-build-tools" dist/wow-build-tools

before=$(git ls-remote origin)
DRY_RUN=true bash -e -c "${publish} --repo-url https://github.com/McTalian-WoW-Addons/wow-build-tools" 2>&1 |
	tee "${tmp}/publish.log"

for line in "dry run: nothing is committed, pushed or published" "push access to origin: ok"; do
	if ! grep -qF "${line}" "${tmp}/publish.log"; then
		echo "the release step did not print: ${line}" >&2
		exit 1
	fi
done
after=$(git ls-remote origin)
if [[ ${after} != "${before}" ]]; then
	echo "the dry run changed its origin" >&2
	exit 1
fi
echo "release step dry run passed"
