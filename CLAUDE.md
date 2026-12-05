# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

The caveman response-style directive lives in `AGENTS.md` at repo root (also loaded automatically) — applies here same as the rest of the workspace.

## What this repo is

Go CLI (`github.com/McTalian/wow-build-tools`, Cobra commands in `cmd/`, implementation in `internal/`) that packages and uploads WoW addons to CurseForge/WoWInterface/Wago, and ships as a reusable GitHub Action (`action.yml`) other addon repos in this workspace depend on for CI. Also hosts the shared i18n Python scripts (`scripts/i18n/`) those repos clone at build time.

## Commands

```bash
make build    # dist/ binaries for linux + windows, into .local-dist/
make test     # scripts/test.sh — go test plus a cyclomatic-complexity gate (CC_THRESHOLD=10)
make tools    # install Go tools from go.tools; requires jq
make release  # copy built binaries onto PATH (~/bin and the Windows-side bin)
```

## Workflow

`.claude/settings.json` enables the `wow-dev` plugin, whose hook gates `git commit` and needs `uv`. The hook runs before the whole command, so combining `git add` and `git commit` makes it judge the files staged beforehand: it can wrongly block `feat` or `fix`, or skip the check-result requirement. `.claude/repo.json` lists the paths it treats as shipped.

1. Before branching, committing or opening a PR, load `/wow-dev:git-workflow`.
2. Stage files with `git add` as its own command, new files included.
3. Run `/wow-dev:run-checks`; the hook only accepts a check result it recorded.
4. Run `git commit` as its own command.

## Before committing

Without the plugin, run `make test` and `./trunk check` before every commit — don't rely on git hooks alone. `trunk git-hooks sync` installs a local pre-commit hook (points `core.hooksPath` at `~/.cache/trunk/...`, scoped to this repo only — a fresh clone needs it re-run), but it only runs `trunk fmt` (autofixers). Non-autofixable issues — e.g. a markdownlint content rule like `MD041` — pass silently through commit and only surface at `trunk-check-pre-push` or CI. Nothing runs the Go test suite on commit or push at all.

## Dependency swaps

Renovate flags abandoned/dormant dependencies on the [Dependency Dashboard issue](https://github.com/McTalian-WoW-Addons/wow-build-tools/issues). `renovate.json`'s `abandonmentThreshold` (inherited from `config:best-practices`) drives that; suppress a false positive per-package with a `packageRules` entry setting `"abandonmentThreshold": null` rather than editing the threshold globally.

Before merging a swap (fork migration, replacement library, etc.), use the **dependency-swap-prober** agent (`.claude/agents/dependency-swap-prober.md`) to validate behavioral parity — `go test`/CI only re-runs assertions that already exist, and won't catch drift in code paths nothing currently asserts on (custom `(Un)MarshalYAML`, CLI help text, anything hand-rolled around the dependency's API).
