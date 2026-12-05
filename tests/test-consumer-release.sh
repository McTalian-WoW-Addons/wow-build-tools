#!/usr/bin/env bash
# Runs the release step of ci.yml's release job the way a consuming repository
# does, with WBT checked out in .wbt/. It runs as a dry run against a throwaway
# local repository, so nothing is published.
#
# Needs jq, git, go and python3 with PyYAML.
set -euo pipefail

wbt=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "${tmp}"' EXIT

# shellcheck source=tests/release-step.sh
source "${wbt}/tests/release-step.sh"
publish=$(release_publish_step "${wbt}")

# Built outside the consumer, as the binary in .wbt/dist is.
(cd "${wbt}" && go build -o "${tmp}/wow-build-tools" .)

# Keep release publish from reading the branch and repository of this CI run.
for name in $(compgen -e); do
	case "${name}" in
	CI | GITHUB_* | GH_TOKEN) unset "${name}" ;;
	*) ;;
	esac
done

git init -q --bare -b main "${tmp}/origin.git"
git init -q -b main "${tmp}/consumer"
cd "${tmp}/consumer"

mkdir .wbt
printf '.wbt/\n' >.gitignore

git add -A
git -c user.name=test -c user.email=test@example.invalid -c core.hooksPath=/dev/null \
	-c commit.gpgsign=false commit -qm "feat: consumer release test"
git remote add origin "file://${tmp}/origin.git"
git -c core.hooksPath=/dev/null push -q origin main

# A binary without "release publish" must fail the step with an explanation.
mkdir -p .wbt/dist
printf '#!/bin/sh\necho "Compute and validate releases"\n' >.wbt/dist/wow-build-tools
chmod +x .wbt/dist/wow-build-tools
if bash -e -c "${publish}" >"${tmp}/old.log" 2>&1 || ! grep -q "has no 'release publish'" "${tmp}/old.log"; then
	cat "${tmp}/old.log" >&2
	echo "the wbt release step did not reject a binary without release publish" >&2
	exit 1
fi

cp "${tmp}/wow-build-tools" .wbt/dist/wow-build-tools
DRY_RUN=true bash -e -c "${publish} --repo-url https://github.com/example/consumer" |
	tee "${tmp}/publish.log"

if ! grep -q "would create the GitHub release: tag_name v1.0.0" "${tmp}/publish.log"; then
	echo "release publish did not reach the GitHub release" >&2
	exit 1
fi
pushed=$(git ls-remote --tags origin)
if [[ -n ${pushed} ]]; then
	echo "a dry run pushed a tag" >&2
	exit 1
fi
echo "consumer release steps passed"
