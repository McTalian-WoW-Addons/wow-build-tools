# wow-build-tools

<!-- markdownlint-disable-next-line MD033 -->
<img src="icon.jpg" alt="wow-build-tools" width="200">

This repository aims to be a collection of tools to help with the development of World of Warcraft addons. The main focus is on speed and ease of use, with the goal of making the development process as smooth as possible.

## Installation

The installation process is a one-time thing as the tool is written to self update on stable versions. When a newer release is available, an installed release binary asks whether to update (except when `CI=true`). To update at any time, run:

```bash
wow-build-tools update
```

New versions are published to [GitHub releases](https://github.com/McTalian-WoW-Addons/wow-build-tools/releases) only, not to CurseForge, WoWInterface or Wago.

### Local

Head over to the [releases page](https://github.com/McTalian-WoW-Addons/wow-build-tools/releases) and download the latest release for your operating system and architecture.

- **Windows?** it's likely going to be the `wow-build-tools_windows_amd64.zip` file.
- **Linux or WSL?** you'll likely want the `wow-build-tools_linux_amd64.zip` file.
- **macOS?** you'll want to double-check if you have an Intel (`darwin_amd64.zip`) or Apple Silicon (`darwin_arm64.zip`) processor, and download the appropriate file.

Extract the contents of the zip file to a directory of your choosing, and add that directory to your PATH if you'd like to use the tool from anywhere on your system.

### From source

```bash
make install
```

Builds for the host only and installs `wow-build-tools` plus a short `wbt` symlink to `$(PREFIX)/bin` (default `~/.local/bin`, override with `make install PREFIX=/usr/local`). `wbt` is an install-time alias only; the binary and command name are `wow-build-tools`.

On WSL, `make release WINDOWS_BIN_DIR=/mnt/c/Users/<user>/bin` also cross-compiles and copies the Windows `.exe` there (`make build-windows` builds it alone).

## GitHub Actions

If you're looking to use `wow-build-tools` in a GitHub Action, you can use the following example workflow:

```yaml
name: Package and release

on:
  release:
    types:
      - published

permissions: {}

jobs:
  release:
    runs-on: ubuntu-latest
    permissions:
      contents: write
    env:
      CF_API_KEY: ${{ secrets.CF_API_KEY }} # CurseForge API Key, required for uploading to CurseForge
      WOWI_API_TOKEN: ${{ secrets.WOWI_API_TOKEN }} # WoWInterface API Token, required for uploading to WoWInterface
      WAGO_API_TOKEN: ${{ secrets.WAGO_API_TOKEN }} # Wago.io API Token, required for uploading to Wago.io

    steps:
      - name: Clone project
        uses: actions/checkout@v7
        with:
          fetch-depth: 0

      - name: Package and release
        env:
          # GitHub Token, required for creating releases
          GITHUB_OAUTH: ${{ secrets.GITHUB_TOKEN }}
        uses: McTalian-WoW-Addons/wow-build-tools@v2
```

### WoWInterface: full releases only

WoWInterface has no alpha or beta channel, so only full releases are uploaded there. Alpha and beta builds, untagged ones included, skip it and log why. The Discord announcement of `package-and-distribute.yml` does not link WoWInterface for them.

`wbt upload wowi` without `--manifest` requires `--release-type`: `release` uploads, `alpha` and `beta` skip, and any other value is an error.

### Reusable PR checks: locale changes

The reusable `.github/workflows/pr-checks.yml` workflow can enforce the locale
rules on every pull request (no leftover `--#region next`, new keys in the top
region above the latest release tag, no stale translations after an enUS value
change). It runs `check_locale_changes.py` from
[wow-addon-trunk-configs](https://github.com/McTalian-WoW-Addons/wow-addon-trunk-configs)
against `origin/<PR base branch>`.

The check is opt-in: it runs only when `i18n-enabled` is true **and**
`locale-changes-ref` is set. There is no default ref yet; pin a released
wow-addon-trunk-configs tag that ships `check_locale_changes.py` (or a commit
SHA until one is released). It uses `locale-dir` (default `{addon-name}/locale`),
runs on `pull_request` only, and is part of `Passing PR Checks`.

```yaml
jobs:
  pr-checks:
    uses: McTalian-WoW-Addons/wow-build-tools/.github/workflows/pr-checks.yml@v2
    with:
      addon-name: MyAddon
      rockspec-name: myaddon-1-1.rockspec
      i18n-enabled: true
      locale-changes-ref: v0.3.0 # a tag that includes check_locale_changes.py
```

#### Token region (opt-in)

Set `locale-token-region: true` to switch the locale check to the
`@project-version@` token. New keys (any key the latest release tag does not
have) must sit under `--#region @project-version@`, in every file of the locale
directory; existing regions, with or without a `v`, stay valid. The `next` and
pending-version rules (`locale resolve --check`) are skipped while it is on.
`check_locale_changes.py` still runs, with `--token-region`, from
wow-addon-trunk-configs `v0.5.0` (pinned; `locale-changes-ref` is not needed
and is ignored), so the stale-translation rule stays on. The default is `false`: repos that
do not opt in see no change. If the check stops on a deleted enUS.lua that is
really another file, list its path (from the repository root) in
`locale-ignore-deleted`, one per line. Locally: `wbt locale check --dir <localeDir>`.

#### Token region write-back (opt-in, `ci.yml`)

Set `locale-writeback: true` on the `ci.yml` call to use the token region
through the release. New keys sit under `--#region @project-version@`; the
package already replaces the token with the tag (`v1.42.8`) in every file it
ships, locale files included, drafted releases too. On top of that:

1. Repair, in the release job before `release publish`: keys an earlier tag
   already has, still under the token, move to their version region. The
   commit is `chore(locale): ...`, pushed to the release branch; it releases
   nothing. It is skipped unless HEAD is the branch tip.
2. Write-back, in its own job after a successful release: the same move for the
   new tag, committed to the release branch only if the tagged locale files had
   keys under the token. Otherwise no commit.

- Keys, not text, move: keys merged after the tag stay under the token, so a
  repeated or retried run is safe. A rejected push is retried from the new
  branch head (3 attempts).
- The write-back job is `continue-on-error`, nothing needs it, and a failure
  never stops the release, announcement or distribution. The next release's
  repair fixes whatever it left.
- Only stable tags count (`vX.Y.Z`); pre-release tags are ignored.
- The repair is skipped when HEAD is a release or is not the branch tip, so
  resuming an unfinished release or re-running an overtaken run is unaffected.
  It runs before the release commit (`git.assets`), which then sits on top of
  it. If the branch moves while it pushes, the repair commit is dropped,
  `release publish` releases nothing, and the run for the newer commit does it.
  If the push is refused with the branch unmoved (the App cannot bypass the
  protection), the release job fails rather than stamp released keys with the
  new version.
- Neither commit is `[skip ci]`: a re-run of a failed run, or a release run that
  saw the branch moved by one of them, is picked up by the run they trigger,
  which finds nothing more to move.
- Locale directories: the one of `addon-name` and of each `addon-names` folder;
  set `locale-writeback-dirs` (one per line, from the repository root) for
  anything else, `discover-addons` included. An `addon-names` folder without
  `locale/enUS.lua` is skipped; the primary and explicit dirs must exist. `locale-ignore-deleted` is passed
  as `--ignore-deleted`.
- Needs wow-build-tools at `wbt-ref` v2.8.0 or newer. Repos that do not opt in
  see no change.

Before opting in, per addon repo (not done by this repository): the release App
(`TOC_APP_CLIENT_ID`) must be allowed to push to the release branch past its
protection, since both commits go straight to it. Pair it with
`locale-token-region: true` on `pr-checks.yml`. Locally:
`wbt locale writeback --dir <localeDir> [--check]`.

#### Conflicts in open PRs: `wbt locale merge`

The write-back commit edits the token block, so an open PR that added keys
there can conflict with it when updated from the base branch. Run, mid-merge or
mid-rebase, from the repository root:

```bash
wbt locale merge --dir <localeDir>
git diff && git add <localeDir> && git merge --continue   # or: git rebase --continue
```

It resolves only this: one side differs from the merge base solely by adding
keys (or commented stubs, with the comment lines above them) under the token
region, in a `.lua` file directly in `--dir`. The other side is kept as is and
the keys are added under its token region. Either side may be the adding one,
so merge and rebase give the same result.

| Conflict                                                                | Result                                                                     |
| ----------------------------------------------------------------------- | -------------------------------------------------------------------------- |
| Write-back moved keys out of the token block, PR added keys beside them | Resolved: moved keys stay in their version region, PR keys under the token |
| Keys merged after the tag stay under the token, PR added more keys      | Resolved: both kept                                                        |
| Two PRs add keys to the token block                                     | Resolved: both kept; same key with the same text once                      |
| Same in translation files, stubs included                               | Resolved, per file                                                         |

Refused (non-zero exit, nothing written, the reason names the file): an
existing value changed or a key removed, a key under a version region, any
added line that is not a key, the same key with different text, no token
region on the other side, add/delete conflicts.

It never edits a translated value, writes files without staging them, and
changes nothing unless every conflicted locale file in `--dir` resolves.
Git can also merge cleanly and wrongly (a PR key ending up outside the token
region); `wbt locale check` catches that.

There is no workflow that updates open PRs for you: that would push merge
commits to authors' branches (never possible for forks), for a resolution that
takes one command.

### Reusable workflows: several addon folders

A repo that ships a core addon plus module addons can cover every folder with
the reusable workflows (`pr-checks.yml`, `ci.yml`, `boot-sim.yml`,
`package-and-distribute.yml`, `toc-updater.yml`). `addon-name` stays the primary
(core) addon; add one or both of:

| Input             | Meaning                                                        |
| ----------------- | -------------------------------------------------------------- |
| `addon-names`     | Extra addon folders, space- or newline-separated               |
| `discover-addons` | `true` adds every top-level `<Name>/` with `<Name>/<Name>.toc` |

```yaml
jobs:
  pr-checks:
    uses: McTalian-WoW-Addons/wow-build-tools/.github/workflows/pr-checks.yml@v2
    with:
      addon-name: MyAddon
      discover-addons: true
      rockspec-name: myaddon-1-1.rockspec
      i18n-enabled: true
```

| Area               | Behavior with several folders                                                 |
| ------------------ | ----------------------------------------------------------------------------- |
| Translation checks | Every folder; locale checks only where `<Name>/locale/enUS.lua` exists        |
| `locale-dir`       | Overrides the primary addon's locale directory only                           |
| Translation issues | Primary: `i18n: deDE Translations`. Others: `i18n: <Name> deDE Translations`  |
| Package            | One build of the primary; list the others in `move-folders` in its `.pkgmeta` |
| Boot sim           | Loads every folder in the release directory                                   |
| TOC updates        | Every folder, in one pull request                                             |
| Tests              | `make test-ci` is unchanged and must cover every folder                       |

### Reusable workflows: subfolder addons and runs that publish nothing

| Input           | Workflows                                              | Default | Meaning                                                     |
| --------------- | ------------------------------------------------------ | ------- | ----------------------------------------------------------- |
| `project-root`  | `ci.yml`, `boot-sim.yml`, `package-and-distribute.yml` | root    | Directory holding the addon folder, rockspec and `Makefile` |
| `skip-upload`   | `package-and-distribute.yml`                           | `false` | Package only: no upload, no GitHub release, no announcement |
| `validate-only` | `ci.yml`                                               | `false` | Test and check only: no release job, no translation issues  |
| `artifact-name` | `package-and-distribute.yml`                           | none    | Upload the built zips as a workflow artifact of this name   |

With `project-root`, the `rockspec-name`, `locale-dir` and `boot-sim-mocks`
paths are relative to it. The release job of `ci.yml` releases the whole
repository either way.

`skip-upload` and `validate-only` need no secrets, but GitHub still requires the
caller to grant every permission the called jobs declare.

`tests/fixtures/addon/` is the addon this repository runs these workflows on.
A pull request and the merge queue run the fixtures whose files changed, as
grouped in `.github/changed-files.yml`; every commit merged to `main` runs all
of them and dry runs the release step of `ci.yml`.

### Reusable workflows: one job per distribution channel

Set `per-channel-jobs: true` on `package-and-distribute.yml` to upload to CurseForge, WoWInterface and Wago in separate jobs. It is opt-in and needs no other change.

```yaml
jobs:
  release:
    uses: McTalian-WoW-Addons/wow-build-tools/.github/workflows/package-and-distribute.yml@v2
    secrets: inherit
    permissions:
      contents: write
    with:
      addon-name: MyAddon
      avatar-url: https://example.com/avatar.png
      per-channel-jobs: true
```

| Job            | Environment    | Runs when                                                      |
| -------------- | -------------- | -------------------------------------------------------------- |
| `release`      | none           | Always: packages once and handles the GitHub release as before |
| `curseforge`   | `curseforge`   | The package has a CurseForge project ID                        |
| `wowinterface` | `wowinterface` | A full release with a WoWInterface project ID                  |
| `wago`         | `wago`         | The package has a Wago project ID                              |
| `announce`     | none           | The `release` job succeeded. It does not wait for the channels |

| Difference once on  | Detail                                                                                |
| ------------------- | ------------------------------------------------------------------------------------- |
| A channel fails     | The others and the announcement still happen; the run fails                           |
| `release` job fails | No channel gets the package, also when only the GitHub upload failed                  |
| Retrying            | "Re-run failed jobs" uploads the same zip to the failed channels only                 |
| "Re-run all jobs"   | Uploads to every channel and announces again                                          |
| Environments        | GitHub creates them on first use. Their protection rules must allow your release tags |
| Pinned `wbt-ref`    | Needs a release that has `upload-action`                                              |

A job can fail after its channel has already accepted the file. Check the channel before re-running it.

Outside these workflows, the same split is `wbt build --uploadManifest .release/upload-manifest.json`, then `wbt upload curse|wowi|wago --manifest .release/upload-manifest.json`.

### Reusable workflows: running another wow-build-tools ref

`pr-checks.yml`, `ci.yml`, `boot-sim.yml`, `package-and-distribute.yml` and
`toc-updater.yml` check wow-build-tools out into `.wbt/` and run its action,
binary and scripts from there.

| Input               | Default | Meaning                                                                                                                       |
| ------------------- | ------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `wbt-ref`           | `v2`    | Branch, tag or full commit SHA to check out                                                                                   |
| `build-from-source` | `false` | `true` builds the binary from that ref with Go; needed for a commit that is not a release, as `dist/` only changes at release |

The ref's code runs with the job's token and secrets, including the upload keys
in `package-and-distribute.yml`, so pass only refs you trust.

## Features

I have many plans for this project, and I will communicate those plans at a later date.

### `BigWigsMods/packager` feature parity

To start, I'd like `wow-build-tools` to be as close to a drop-in replacement for `BigWigsMods/packager` as possible. That means, ideally, it should be able to handle all of the same features as `packager` with the same level of ease and speed or better.

For feature parity progress, please see the [BigWigsMods/packager feature parity wiki page](https://github.com/McTalian-WoW-Addons/wow-build-tools/wiki/BigWigs-Packager-Parity)

### Additional features

In addition to feature parity with `BigWigsMods/packager`, I have a few ideas for additional features that I think would be useful for addon authors:

- [x] Autoupdating the tool itself
- [ ] More token replacements
- [x] Use GitHub Release contents as a source for the changelog
- [ ] Guided tour of the tool
- [x] Build-type-scoped ignores (`ignore-unless`, see below)
- [x] Several addon folders in one zip (`move-folders`, see below)

### `ignore-unless` in `.pkgmeta`

Removes paths from the package unless a build type is active. Use it for code that must ship in alpha builds (for example in-game test suites) but should be absent from releases. Disabled `@alpha@` blocks are only commented out, so their text still ships; `ignore-unless` removes the files.

```yaml
ignore-unless:
  alpha:
    - GameTesting
    - Libs/LibGameTest-1.0
```

- Build types: `alpha`, `beta`, `debug` (the same switches as the `@alpha@`, `@beta@` and `@debug@` tokens).
- Paths are relative to the package root and may use globs (`tests/*.lua`). They are applied after externals are fetched, so an external can be listed.
- `.toc` lines and XML `<Script file>` / `<Include file>` elements that reference a removed path are deleted.
- The build logs what was removed, for example `ignore-unless alpha: removed 10 files (115.4 KB), updated references in 2 files`.
- BigWigs packager ignores this key, so it keeps shipping the files.
- [ ] Various warnings and checks to help catch issues with the addon before packaging
  - [x] Missing embedded library Curse attributions
- [ ] Monorepo support
- [x] Automatic propagation of addon changes to all installed and compatible game versions (available via `config` and `link` commands)
- [ ] Option to create a Lua version of the changelog
- [ ] New Addon Scaffolding
- [ ] A badge to proudly display that your addon is built with `wow-build-tools`!

### `move-folders` in `.pkgmeta`

Packages several addon folders into one release zip, following the BigWigs packager's [`move-folders`](https://github.com/BigWigsMods/packager/wiki/Preparing-the-PackageMeta-File). Each entry is `<package-as>/<folder>: <target folder>`.

A repository with a core addon and a module, each in its own folder and with no TOC file at the root, uses one `.pkgmeta` at the repository root:

```text
.pkgmeta
Makefile
docs/
RPGLootFeed/RPGLootFeed.toc
RPGLootFeed_Currency/RPGLootFeed_Currency.toc   # ## Dependencies: RPGLootFeed
RPGLootFeed_spec/
```

```yaml
package-as: RPGLootFeed

externals:
  RPGLootFeed/Libs/LibStub: https://repos.wowace.com/wow/ace3/trunk/LibStub

move-folders:
  RPGLootFeed/RPGLootFeed: RPGLootFeed
  RPGLootFeed/RPGLootFeed_Currency: RPGLootFeed_Currency

ignore:
  - Makefile
  - docs
  - RPGLootFeed_spec
```

```bash
wow-build-tools build
```

The zip holds `RPGLootFeed/` and `RPGLootFeed_Currency/` at the top level.

- The first path segment of every source is the `package-as` name (the TOC name if `package-as` is unset), not a folder in your repository.
- `externals`, `ignore` and `ignore-unless` paths are the paths from before the move. `ignore-unless` can drop a whole module from a build; its entry is then skipped, and its `## Interface` versions do not count towards that build's game versions.
- Whatever you do not ignore or move stays in the package folder.
- A root without TOC files needs `package-as` and an entry whose target is that name. The package's TOC files, including project IDs, are read from that entry's source.
- A moved addon's TOC files are named after the target folder (`<Target>.toc` or `<Target>_<Flavor>.toc`). Their `## Interface` versions count towards the upload's game versions. Project IDs in them are not read. A nested target (`Name/Sub`) is moved and zipped, but its TOC files are not read.
- Keywords are substituted in every folder. The `license-output` file is copied into each moved folder that lacks one. The generated changelog stays in the package folder.
- Moved folders need no `.pkgmeta` of their own, and one inside them is not read. Building a single folder with `wow-build-tools build -t <folder>` still uses that folder's `.pkgmeta`.

Intentional differences from the BigWigs packager:

| Situation                                                                            | BigWigs packager                         | wow-build-tools                            |
| ------------------------------------------------------------------------------------ | ---------------------------------------- | ------------------------------------------ |
| A source folder does not exist                                                       | Skips the entry silently                 | Fails the build, naming the entry and path |
| Two entries use the same target                                                      | The second replaces what the first moved | Fails the build                            |
| One entry would move or delete another's source or result                            | Applied as written                       | Fails the build                            |
| A source does not start with `<package-as>/`                                         | Applied relative to the release folder   | Fails the build                            |
| A target is absolute, `.`, contains `..`, or is the source or inside it              | Applied as written                       | Fails the build                            |
| A target would contain the top directory, or the release folder is the top directory | Applied as written                       | Fails the build                            |
| The source is missing but the target exists                                          | Deletes the target                       | Changes nothing (the build fails)          |
| `@no-lib-strip@` blocks in moved folders, in the nolib zip                           | Not stripped                             | Stripped                                   |

All entries are validated before anything is moved.

## Link Command

The `wow-build-tools build link` command creates symlinks from your built addon(s) into configured WoW client AddOns directories.

By default, linking is TOC-interface aware and only targets compatible client installs.

Compatibility lookup order:

1. TOC files in the project top directory
2. TOC files in the release directory
3. TOC files inside each addon folder in the release directory

If no TOC compatibility can be derived, the command falls back to linking all selected installs.

### Common usage

```bash
# Link using local .release output and TOC-compatible client filtering
wow-build-tools build link

# Force linking into all selected clients (skip TOC compatibility filtering)
wow-build-tools build link --all-flavors

# WSL workflow: use the Windows path to your release directory
wow-build-tools.exe build link -w "C:\\path\\to\\addon\\.release"

# Restrict linking to specific configured clients
wow-build-tools build link --flavor retail --flavor classicEra
```

If a destination already exists as a symlink, it is replaced automatically.
Use `--force` only when overwriting an existing non-symlink file or directory.

## Watch Command

The `wow-build-tools build watch` command rebuilds when addon files change.

Because `watch` is a subcommand of `build`, it also supports build flags like forced build types:

```bash
# Typical active development loop: always build in alpha mode
wow-build-tools build watch --force-alpha

# Alternative forced modes
wow-build-tools build watch --force-beta
wow-build-tools build watch --force-dev
```

To verify the package players download, build it as a release without uploading (all build-type tokens off), then check its includes:

```bash
wow-build-tools build --force-release --skipUpload
```

```bash
wow-build-tools toc check -a .release/MyAddon --skip-interface-check
```

The reusable `boot-sim.yml` workflow does both before simulating a login.

## Boot Sim Command

`wow-build-tools boot-sim` loads an addon through a real Lua interpreter (`lua5.1`, `lua5.4` or `lua` on `PATH`) and fires the login events, to catch Lua errors before a player does. Point it at a built package so externals are resolved.

```bash
wow-build-tools boot-sim -t .release/MyAddon
```

Addons that depend on each other (a core addon plus module addons) are simulated together. Either point at the release directory holding the addon folders:

```bash
wow-build-tools boot-sim -t .release
```

Or repeat `-t`, once per addon directory, in any order:

```bash
wow-build-tools boot-sim -t .release/MyAddon -t .release/MyAddon_Currency
```

One `-t` that directly contains `.toc` files simulates that addon alone and does not check its dependencies. Otherwise:

| Behavior    | Detail                                                                                                                                         |
| ----------- | ---------------------------------------------------------------------------------------------------------------------------------------------- |
| Values      | Each `-t` is an addon directory (has `.toc` files) or a release directory (subfolders without a matching TOC are ignored).                     |
| Addon name  | The folder name; its TOCs are `<Folder>.toc` and `<Folder>_<Flavor>.toc` (or `-<Flavor>`).                                                     |
| Load order  | `## Dependencies` / `## RequiredDeps` load first, otherwise alphabetical. `## OptionalDeps` only affects order.                                |
| Errors      | A dependency cycle or a required dependency that was not passed in fails the run. `Blizzard_*` dependencies are assumed present.               |
| Environment | One shared `_G`; each addon gets its own name and private table as `...`. `ADDON_LOADED` fires per addon, `PLAYER_ENTERING_WORLD` once at end. |
| Flavors     | One session per TOC flavor suffix, plus `base`. An addon without a flavor TOC falls back to `<Folder>.toc`.                                    |
| Flavor gaps | If a dependency has no TOC for a session, a dependent with that flavor's TOC fails; one using its base TOC is skipped.                         |
| Reporting   | Pass or errors per addon. An event handler error counts against the addon that created the frame.                                              |

In GitHub Actions, give the boot-sim action the release directory:

```yaml
- uses: ./.wbt/boot-sim-action
  with:
    topDir: ./.release
```

## Locale Command

New locale keys live in a `--#region <version>` block for the release that ships them. That version is only known late (latest tag plus the bump from the PR's `release:*` label), so authors write new keys in the placeholder region `--#region next` (closed by `--#endregion`, at the top of the locale files) and resolve it afterwards:

```bash
wbt locale resolve --bump minor --dir RPGLootFeed/locale
```

| Flag     | Meaning                                                                      |
| -------- | ---------------------------------------------------------------------------- |
| `--bump` | Required. `major`, `minor` or `patch`, applied to the latest git tag.        |
| `--dir`  | Locale directory (default `.`); also locates the git repo used to find tags. |
| `--tag`  | Use this as the latest tag instead of querying git (e.g. `1.40.0`).          |

Behavior:

- The pending version is the highest `MAJOR.MINOR.PATCH` tag (optional `v` prefix) plus the bump.
- `--bump auto` derives the bump from the commits since `--base`, following the [release config](#release-config). A commit and its revert count for nothing when both are in that range.
- Without `--tag`, warns when `origin` has a newer version tag than the local clone (run `git fetch --tags`). The result and exit code do not change; an unreachable or missing `origin` is ignored.
- `--#region next` is rewritten to `--#region <version>` in every `*.lua` file in `--dir`, including the commented stub translations.
- Idempotent: files without a `next` region are left alone, so re-running is a no-op.
- Refuses (non-zero exit, message naming the file, nothing written) if a region for the pending version already exists with different content. If the existing region has identical content, the `next` region is dropped.
- Refuses on an unterminated `next` region or when no tags exist and `--tag` is not given.

Release-time resolution is not wired into the release pipeline yet: the bump is only known from the PR label, so resolve at PR time and commit the result.

## Release Validation

`release validate-pr` lints a pull request's title and commits, and works out what merging it would release. It prints JSON with the result and the labels the pull request should carry (`squash-valid`, `rebase-valid`, `release:*`), and exits non-zero when no allowed way of merging is valid.

```bash
wbt release validate-pr --repo-root . -- origin/main HEAD "feat: add a thing"
```

| Argument or flag   | Meaning                                                                    |
| ------------------ | -------------------------------------------------------------------------- |
| `<base> <head>`    | The commits to check for a rebase merge (`base..head`).                    |
| `<title>`          | The header a squash merge would commit.                                    |
| `[squash-allowed]` | `false` skips the title check (default `true`).                            |
| `[rebase-allowed]` | `false` skips the commit check (default `true`).                           |
| `--repo-root`      | Repository to read commits from (default: current directory).              |
| `--commits-file`   | JSON array of commit messages to use instead of git; base and head unused. |

The allowed commit types and release rules come from the [release config](#release-config) of `--repo-root`. Two flags replace that lookup:

| Flag               | Meaning                                                     |
| ------------------ | ----------------------------------------------------------- |
| `--config <file>`  | Follow this config file. It must exist.                     |
| `--default-config` | Follow the shared addon rules. Not allowed with `--config`. |

`release-checks.yml` and `release-labels.yml` use them to validate against the base commit's `.wbt-release.yaml`, or the shared rules when it has none. A pull request that changes the file is validated under the old rules until it merges.

The reusable `release-checks.yml` and `release-labels.yml` workflows validate with this command.

## Upgrading from v1

v2 releases and validates pull requests with `wow-build-tools` itself. The reusable workflows no longer use Node or semantic-release.

1. Change every `McTalian-WoW-Addons/wow-build-tools...@v1` reference to `@v2`, and any `wbt-ref: v1` to `v2`.
2. Remove the `release-engine`, `release-shadow` (`ci.yml`) and `release-validator` (`release-checks.yml`, `release-labels.yml`) inputs. A workflow that still passes one fails to start.
3. v1's `ci.yml` overwrote `.releaserc.json` with the shared one, so delete yours; migrating it would change your release rules. If you release from your own `.releaserc`, run `wbt release migrate --config .releaserc`, review what it could not map, and commit `.wbt-release.yaml`. A `release` key in `package.json` also took precedence in v1, but `migrate` does not read it, so translate it into `.wbt-release.yaml` by hand. v2 does not read semantic-release configs.
4. If you pass `args` to the `toc/update` action, switch to its [individual inputs](DEPRECATION.md). v2 ignores `args`.

| Change                                       | v2 behavior                                                                      |
| -------------------------------------------- | -------------------------------------------------------------------------------- |
| Breaking changes                             | A `!` after the type is accepted and always releases a major, `locale!` included |
| Commit subjects                              | Must not start with an uppercase letter                                          |
| Maintenance (`N.x`) branches and prereleases | Not supported                                                                    |
| `toc/update` `args` input                    | Removed                                                                          |
| `github.assets`                              | `release publish` rejects it                                                     |
| Release follow-ups                           | semantic-release's failure issues are not opened                                 |

Stay on `@v1` if you need something in this table that v2 lacks. v1 gets no backports for now.

## Release Commands

`next` and `notes` are read-only: they work out the next release from conventional commits without tagging or publishing anything. [`publish`](#publishing) makes the release.

```bash
wbt release next
wbt release notes
```

- The range runs from the latest `MAJOR.MINOR.PATCH` tag to `HEAD`. Use `--from` and `--to` to replay a past release.
- `next` prints the version, the bump and the commits behind it, and sets the `version`, `bump` and `released` outputs in GitHub Actions.
- `notes` prints markdown in the style of semantic-release's `conventionalcommits` preset. Links point at the `origin` remote unless you pass `--repo-url`.
- Both follow the [release config](#release-config) in your working tree, also when replaying an older range.

### Publishing

```bash
wbt release publish --dry-run
wbt release publish
```

`publish` releases the commits on the checked-out release branch since the latest version tag:

1. If the config has a `git` section and its assets changed, it commits them with `git.message`.
2. It pushes that commit and the `v<version>` tag to `origin` in one atomic push.
3. It creates the GitHub release with the notes, published at once unless you use [draft releases](#draft-releases).

- `--dry-run` prints the version, commit, push and release without changing anything. It checks push access, and GitHub's releases when a token is set.
- Run it again after a failure: it finishes a release that is missing its tag or GitHub release, and never makes one twice. Re-running a failed workflow run works although the branch has moved to the release commit.
- If the branch on `origin` has moved past `HEAD`, it releases nothing, prints a notice and succeeds; the next run releases the newer commits.
- It refuses any branch but the configured release branch, a `HEAD` the branch on `origin` does not contain, and changes to tracked files other than `git.assets`. Fetch tags first.
- A latest tag with no GitHub release, with newer commits after it, stops it: re-run the run that tagged it, or create the release by hand.
- `GITHUB_TOKEN` (or `GH_TOKEN`) creates the release and authenticates git over https. Use a GitHub App or personal token if `release: published` must trigger other workflows.
- `github.assets` and prerelease and maintenance branches are not supported.

The reusable `ci.yml` workflow releases this way. Set `release-dry-run: true` on it to rehearse: it prints the release and checks push access without publishing.

After creating the GitHub release, `publish` does what `@semantic-release/github` does on success. It comments once on each merged pull request of the released commits ("This PR is included in version X") and on each issue that those commits or pull requests close with a keyword such as `closes #1` or `fixes #2` ("This issue has been resolved in version X"), and adds the `released` label to them, creating it if needed. Set `github.successComment` to `false` for no comment, or to a template using `${nextRelease.version}`, `${nextRelease.gitTag}`, `${lastRelease.version}`, `${lastRelease.gitTag}`, `${branch}`, `${release.url}` and `${issue.number}`. `github.releasedLabels` lists the labels (default `[released]`, `[]` for none). A hidden marker in each comment keeps a release from being announced twice on the same item. A failure here only warns (`::warning::` in Actions), and running `publish` again does not retry it once the release exists. The token needs `issues: write` and `pull-requests: write`. `--dry-run` lists what it would comment on and label.

### Draft releases

With draft releases, a GitHub release is published only once `release.json` and the zips are attached to it. It is opt-in:

```yaml
# .wbt-release.yaml
github:
  draft: true
```

| Step | Where                                      | What happens                                                           |
| ---- | ------------------------------------------ | ---------------------------------------------------------------------- |
| 1    | `ci.yml`                                   | `release publish` pushes the tag and creates a draft                   |
| 2    | `ci.yml`                                   | Packages the tag and attaches `release.json` and the zips to the draft |
| 3    | `ci.yml`                                   | `release finalize` publishes it, then comments and labels              |
| 4    | Your `release: published` release workflow | Packages again and uploads to CurseForge, WoWInterface and Wago        |

#### Switching over

1. Check that you release with the reusable `ci.yml`. A workflow of your own that runs `release publish` must also attach the assets and run `release finalize --tag <draft-tag>`, or its releases stay drafts. For a release that is not an addon, name its assets with `--require-asset <name>`, once per asset.
2. Check that your release workflow runs on `release: published`, and not on pushed tags. It does not otherwise change.
3. Check that any pinned `ci.yml`, `package-and-distribute.yml` or `wbt-ref` is v2.4.0 or later. `@v2` and the default `wbt-ref` are.
4. Add `github.draft: true` to `.wbt-release.yaml`. Without that file, add the one below: a config [replaces the defaults](#release-config) as a whole, and this one keeps the shared addon rules.

```yaml
source: commits
rules: { feat: minor, fix: patch, perf: patch, locale: patch, toc: patch }
sections:
  - { type: feat, heading: ✨ Features }
  - { type: fix, heading: 🪲 Bug Fixes }
  - { type: perf, heading: ⚡ Performance }
  - { type: locale, heading: 🌏 i18n Translations }
  - { type: toc, heading: 📋 TOC Version Changes }
branches: [main]
github:
  draft: true
```

| Difference once on | Detail                                                                                                                        |
| ------------------ | ----------------------------------------------------------------------------------------------------------------------------- |
| GitHub assets      | The release workflow leaves a published release that has them as it is                                                        |
| Release notes      | The GitHub release keeps the notes of `release publish`; otherwise the package step replaces them with the packaged changelog |
| Zips               | CurseForge, WoWInterface and Wago get a second build of the tag, which may differ slightly from the attached one              |

#### When a release stays a draft

A failed package or finalize step leaves the release a draft, and nothing reaches CurseForge, WoWInterface or Wago.

| Situation                            | What to do                                                                                                                       |
| ------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------- |
| The failure was temporary            | Re-run the failed jobs. Any later push that releases nothing also finishes the draft                                             |
| The tagged commit cannot be packaged | Push a `fix:`. The new release supersedes the draft, which stays until you delete it. Until then, runs that release nothing fail |
| A newer release superseded a draft   | Delete the old draft; publishing it would upload the older version after the newer one                                           |
| You publish a draft by hand          | The release workflow attaches the assets and uploads. Run `release finalize` for comments and labels                             |

Do not delete the draft of the latest tag: `release publish` then fails until that tag has a release again. To turn drafts off, publish any waiting draft first.

## Release Config

`.wbt-release.yaml` at the top of your git repository configures `release next`, `release notes`, `release publish`, `release validate-pr` and `locale resolve --bump auto`. It is optional: without it the shared addon rules apply, which are the ones v1 applied through its shared `.releaserc.json`.

```yaml
source: commits
preset: conventionalcommits
rules:
  feat: minor
  fix: patch
  perf: patch
  locale: patch
  toc: patch
sections:
  - type: feat
    heading: ✨ Features
  - type: fix
    heading: 🪲 Bug Fixes
branches:
  - main
github: {}
types:
  - feat
  - fix
  - perf
  - chore
  - locale
  - toc
```

| Key            | Meaning                                                                                    |
| -------------- | ------------------------------------------------------------------------------------------ |
| `source`       | Required. Only `commits`.                                                                  |
| `preset`       | Only `conventionalcommits` (default).                                                      |
| `rules`        | Required (`{}` for none). Type in `types` to `major`, `minor` or `patch`.                  |
| `sections`     | Release-notes headings by commit type, in order.                                           |
| `types`        | Commit types `validate-pr` allows (default: the built-in list, including `locale`, `toc`). |
| `branches`     | Release branches, for `publish`. Glob patterns are ignored.                                |
| `git`          | Release commit `assets` and `message`, for `publish`.                                      |
| `github`       | Present: `publish` creates a GitHub release. `assets` is not supported yet.                |
| `github.draft` | `true` for [draft releases](#draft-releases).                                              |

- The file replaces the defaults as a whole: a key you leave out is empty, except `preset` and `types`.
- Unknown keys and invalid values are errors.
- Breaking changes are always major, and a detected revert is at least a patch. A `revert` rule has no effect.

To create the file from a semantic-release config (`.releaserc` or `.releaserc.json`, in JSON form):

```bash
wbt release migrate
```

It writes `.wbt-release.yaml`, never overwrites, and lists every setting it could not map. Use `--output <path>` for another path, or `--output -` to print to stdout.

To check that the file loads, run `wbt release check-config` (`--dir` for another repository). It prints `ok`, or that the defaults apply when there is no file, and otherwise exits non-zero with the error. It also rejects a symlinked file, which cannot be read from the base commit. The reusable `release-checks.yml` workflow runs it on the pull request's copy and fails with either `release-validator`, so a file that does not load cannot pass; titles and labels still follow the base commit's file. It is skipped, with a notice, when the binary at `wbt-ref` does not have the command.

## Inspiration and acknowledgements

My main inspiration comes from my desire to always make developer experience as smooth as possible. I've had a few different roles across different companies and industries that have focused on developer experience, and I've always found it to be a rewarding challenge and a force multiplier for teams. What better way to give back to the WoW community than to align my passions and expertise to help make the development process easier for addon authors?

I was also heavily inspired by [BigWigsMods/packager](https://github.com/BigWigsMods/packager) which provides (to my knowledge) the most widely used tool for packaging addons for distribution via CurseForge, WoWInterface, and Wago.io. Thank you to the authors and contributors of that project for all of their hard work and dedication!
