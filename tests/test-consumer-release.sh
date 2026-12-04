#!/usr/bin/env bash
# Runs the install and semantic-release steps of ci.yml's release job the way a
# consuming repository does: WBT checked out in .wbt/ under a root that pins a
# different Node version. semantic-release runs as a dry run against a throwaway
# local repository, so nothing is published.
#
# Needs volta, jq, git and python3 with PyYAML.
set -euo pipefail

# A Node version older than semantic-release accepts, so the run fails if a step
# falls back to the consumer's version.
consumer_node=22.14.0

wbt=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "${tmp}"' EXIT

# step_script prints the "run" block of a step in the release job.
step_script() {
	python3 -I - "${wbt}/.github/workflows/ci.yml" "$1" <<'PY'
import sys
import yaml

with open(sys.argv[1]) as workflow:
    steps = yaml.safe_load(workflow)["jobs"]["release"]["steps"]
scripts = [step["run"] for step in steps if step.get("name") == sys.argv[2]]
if len(scripts) != 1:
    sys.exit(f"expected one release step named {sys.argv[2]!r}, found {len(scripts)}")
print(scripts[0].rstrip())
PY
}

install=$(step_script "Install dependencies")
release=$(step_script "Run semantic-release")

# The dry run flags are appended to the last command of the release step.
if [[ ${release} != *semantic-release ]]; then
	echo "the release step must end with the semantic-release command" >&2
	exit 1
fi

# Keep semantic-release from reading the branch and repository of this CI run.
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
cp "${wbt}/package.json" "${wbt}/package-lock.json" "${wbt}/.releaserc.json" .wbt/
printf '{"private":true,"volta":{"node":"%s"}}\n' "${consumer_node}" >package.json
printf '.wbt/\n' >.gitignore

git add -A
git -c user.name=test -c user.email=test@example.invalid -c core.hooksPath=/dev/null \
	-c commit.gpgsign=false commit -qm "feat: consumer release test"
git remote add origin "file://${tmp}/origin.git"
git -c core.hooksPath=/dev/null push -q origin main

bash -e -c "${install}"

# The GitHub plugin needs a real repository and token, so it is left out.
bash -e -c "${release} --dry-run --no-ci --repository-url 'file://${tmp}/origin.git' \
	--plugins @semantic-release/commit-analyzer @semantic-release/release-notes-generator" |
	tee "${tmp}/release.log"

if ! grep -q "Release note for version 1.0.0" "${tmp}/release.log"; then
	echo "semantic-release did not reach the release notes" >&2
	exit 1
fi
echo "consumer release steps passed"
