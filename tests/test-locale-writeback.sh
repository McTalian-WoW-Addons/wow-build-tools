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

# repair with a rejected push: warns and leaves the release to the newer run
new_repo "${tmp}/repair-rejected"
g commit -q --allow-empty -m "feat: second"
g push -q origin main
mkdir -p "${tmp}/origin.git/hooks"
printf '#!/bin/sh\nexit 1\n' >"${tmp}/origin.git/hooks/pre-receive"
chmod +x "${tmp}/origin.git/hooks/pre-receive"
"${wbt}/scripts/locale/writeback.sh" repair || fail "a rejected repair push must not fail"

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
