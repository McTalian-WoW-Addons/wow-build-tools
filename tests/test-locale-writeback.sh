#!/usr/bin/env bash
# Runs scripts/locale/writeback.sh, the locale steps of ci.yml, against throwaway
# local repositories. Nothing leaves the temporary directory.
#
# Needs git and go.
set -euo pipefail

wbt=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "${tmp}"' EXIT

(cd "${wbt}" && go build -o "${tmp}/wow-build-tools" .)

for name in $(compgen -e); do
	case "${name}" in
	CI | GITHUB_* | GH_TOKEN) unset "${name}" ;;
	*) ;;
	esac
done
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@t.invalid GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@t.invalid
export WBT="${tmp}/wow-build-tools" LOCALE_DIRS="Addon/locale" ATTEMPTS=3

fail() {
	echo "FAIL: $*" >&2
	exit 1
}

g() { git -c user.name=t -c user.email=t@t.invalid -c commit.gpgsign=false -c core.hooksPath=/dev/null "$@"; }

# new_repo makes origin.git and a clone "$1" at a commit tagged v1.0.0 whose
# enUS.lua has KeyA under the token region.
new_repo() {
	rm -rf "${tmp}/origin.git" "$1"
	git init -q --bare -b main "${tmp}/origin.git"
	git init -q -b main "$1"
	cd "$1"
	mkdir -p Addon/locale
	cat >Addon/locale/enUS.lua <<'LUA'
local L = {}

--#region @project-version@
L["KeyA"] = "a"
--#endregion
LUA
	g add -A
	g commit -qm "feat: first"
	g tag v1.0.0
	g remote add origin "file://${tmp}/origin.git"
	g push -q origin main --tags
}

# repair: a key from the earlier tag is moved before the next release, a new key stays.
new_repo "${tmp}/repair"
cat >Addon/locale/enUS.lua <<'LUA'
local L = {}

--#region @project-version@
L["KeyA"] = "a"
L["KeyB"] = "b"
--#endregion
LUA
g add -A
g commit -qm "feat: second"
g push -q origin main
before=$(git rev-parse HEAD)
"${wbt}/scripts/locale/writeback.sh" repair
after=$(git rev-parse HEAD)
remote=$(git --git-dir="${tmp}/origin.git" rev-parse main)
[[ ${after} != "${before}" ]] || fail "repair made no commit"
[[ ${after} == "${remote}" ]] || fail "repair not pushed"
grep -q -A2 '^--#region v1.0.0' Addon/locale/enUS.lua || fail "no v1.0.0 region"
token_block=$(grep -A3 '^--#region @project-version@' Addon/locale/enUS.lua)
grep -q KeyB <<<"${token_block}" || fail "KeyB left the token region"
subject=$(git log -1 --format=%s)
[[ ${subject} == "chore(locale):"* ]] || fail "repair commit type"
"${wbt}/scripts/locale/writeback.sh" repair
count=$(git rev-list --count HEAD)
[[ ${count} == 3 ]] || fail "second repair committed again"

# repair is skipped on a release commit
new_repo "${tmp}/head-tagged"
head=$(git rev-parse HEAD)
"${wbt}/scripts/locale/writeback.sh" repair
now=$(git rev-parse HEAD)
[[ ${now} == "${head}" ]] || fail "repair committed on a tagged HEAD"

# an unprefixed release tag on HEAD also skips the repair
new_repo "${tmp}/head-unprefixed"
g tag -d v1.0.0 >/dev/null
g tag 1.0.0
head=$(git rev-parse HEAD)
"${wbt}/scripts/locale/writeback.sh" repair
now=$(git rev-parse HEAD)
[[ ${now} == "${head}" ]] || fail "repair committed on an unprefixed release"

# repair_fixture makes a clone whose HEAD, the tip of origin, has KeyA from
# v1.0.0 still under the token, with a release config for "release publish".
repair_fixture() {
	new_repo "$1"
	printf 'source: commits\nrules: {feat: minor}\nbranches: [main]\n' >.wbt-release.yaml
	g add -A
	g commit -qm "feat: second"
	g push -q origin main
	mkdir -p "${tmp}/origin.git/hooks"
}

# repair, rejected because the branch moved: the unpushed repair commit is
# dropped, so "release publish" takes the benign "moved" path.
repair_fixture "${tmp}/repair-moved"
start=$(git rev-parse HEAD)
other=$(git --git-dir="${tmp}/origin.git" commit-tree 'main^{tree}' -p main -m "feat: other run")
printf '#!/bin/sh\nunset GIT_QUARANTINE_PATH GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES\ngit --git-dir=%s update-ref refs/heads/main %s\nexit 1\n' \
	"${tmp}/origin.git" "${other}" >"${tmp}/origin.git/hooks/pre-receive"
chmod +x "${tmp}/origin.git/hooks/pre-receive"
"${wbt}/scripts/locale/writeback.sh" repair || fail "a repair that lost the race must not fail"
now=$(git rev-parse HEAD)
[[ ${now} == "${start}" ]] || fail "the rejected repair commit stayed on HEAD"
status=0
out=$("${WBT}" release publish --dry-run --repo-url https://github.com/o/r 2>&1) || status=$?
[[ ${status} == 0 ]] || fail "release publish refused after a rejected repair: ${out}"
grep -q "has moved past HEAD" <<<"${out}" || fail "release publish did not take the moved path: ${out}"

# repair, rejected while the branch did not move (no bypass): fails, HEAD restored
repair_fixture "${tmp}/repair-denied"
start=$(git rev-parse HEAD)
printf '#!/bin/sh\nexit 1\n' >"${tmp}/origin.git/hooks/pre-receive"
chmod +x "${tmp}/origin.git/hooks/pre-receive"
if "${wbt}/scripts/locale/writeback.sh" repair; then
	fail "a refused repair push must fail, or the release stamps the old keys"
fi
now=$(git rev-parse HEAD)
[[ ${now} == "${start}" ]] || fail "the refused repair commit stayed on HEAD"

# repair, HEAD behind the tip (a re-run after the release commit): nothing is
# committed, and "release publish" is left to resume or release nothing
repair_fixture "${tmp}/repair-behind"
start=$(git rev-parse HEAD)
g commit -q --allow-empty -m "chore(release): 1.1.0 [skip ci]"
g push -q origin main
g reset -q --hard "${start}"
out=$("${wbt}/scripts/locale/writeback.sh" repair)
grep -q "not the tip" <<<"${out}" || fail "repair did not skip behind the tip: ${out}"
now=$(git rev-parse HEAD)
[[ ${now} == "${start}" ]] || fail "repair committed behind the tip"

# default dirs: an extra addon folder without locale/enUS.lua is skipped, the
# primary and an explicit LOCALE_DIRS must still exist
repair_fixture "${tmp}/dirs"
mkdir -p Mod
start=$(git rev-parse HEAD)
out=$(ADDON_NAME=Addon ADDON_NAMES="Mod" LOCALE_DIRS="" "${wbt}/scripts/locale/writeback.sh" repair) ||
	fail "an extra folder without locale files must be skipped: ${out}"
grep -q "Mod: no Mod/locale/enUS.lua" <<<"${out}" || fail "skip not reported: ${out}"
now=$(git rev-parse HEAD)
[[ ${now} != "${start}" ]] || fail "the primary was not repaired"
if ADDON_NAME=Nope ADDON_NAMES="" LOCALE_DIRS="" "${wbt}/scripts/locale/writeback.sh" repair >/dev/null 2>&1; then
	fail "a wrong primary locale path must fail"
fi
if LOCALE_DIRS="Typo/locale" "${wbt}/scripts/locale/writeback.sh" repair >/dev/null 2>&1; then
	fail "an explicit LOCALE_DIRS typo must fail"
fi

# writeback: nothing under the token in the tag, so no commit
new_repo "${tmp}/wb-none"
cat >Addon/locale/enUS.lua <<'LUA'
local L = {}

--#region v1.0.0
L["KeyA"] = "a"
--#endregion
LUA
g add -A
g commit -qm "chore: tidy"
g tag -d v1.0.0 >/dev/null
g tag v1.0.0
g push -qf origin main --tags
sha=$(git --git-dir="${tmp}/origin.git" rev-parse main)
"${wbt}/scripts/locale/writeback.sh" writeback
now=$(git --git-dir="${tmp}/origin.git" rev-parse main)
[[ ${now} == "${sha}" ]] || fail "write-back committed with nothing to move"

# writeback: key in the tag moves, key merged after the tag stays; the first
# push is rejected and the retry succeeds
new_repo "${tmp}/wb-retry"
cat >Addon/locale/enUS.lua <<'LUA'
local L = {}

--#region @project-version@
L["KeyA"] = "a"
L["KeyB"] = "b"
--#endregion
LUA
g add -A
g commit -qm "feat: key b after the tag"
g push -q origin main
cat >"${tmp}/origin.git/hooks/pre-receive" <<HOOK
#!/bin/sh
if [ ! -e "${tmp}/rejected-once" ]; then
	touch "${tmp}/rejected-once"
	exit 1
fi
HOOK
mkdir -p "${tmp}/origin.git/hooks"
chmod +x "${tmp}/origin.git/hooks/pre-receive"
"${wbt}/scripts/locale/writeback.sh" writeback
[[ -e "${tmp}/rejected-once" ]] || fail "hook never rejected"
final=$(git --git-dir="${tmp}/origin.git" show main:Addon/locale/enUS.lua)
grep -q '^--#region v1.0.0' <<<"${final}" || fail "no write-back on origin"
token_block=$(grep -A3 '^--#region @project-version@' <<<"${final}")
grep -q KeyB <<<"${token_block}" || fail "KeyB left the token region"

# writeback: every attempt rejected fails the script, so the job can warn
new_repo "${tmp}/wb-fail"
mkdir -p "${tmp}/origin.git/hooks"
printf '#!/bin/sh\nexit 1\n' >"${tmp}/origin.git/hooks/pre-receive"
chmod +x "${tmp}/origin.git/hooks/pre-receive"
if ATTEMPTS=2 "${wbt}/scripts/locale/writeback.sh" writeback; then
	fail "write-back must fail when no push is accepted"
fi

echo "locale writeback script: ok"
