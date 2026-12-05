<!-- filepath: /home/mctalian/code/wow-build-tools/toc/update/README.md -->

# WoW Build Tools - TOC Update

GitHub Action to automatically update the interface version(s) in your World of Warcraft addon TOC files.

## Usage

```yaml
- name: Update TOC files
  uses: McTalian-WoW-Addons/wow-build-tools/toc/update@v2
```

## What It Does

This action updates your addon TOC files with the latest interface versions based on the selected release channel(s). It automatically detects all TOC files in your addon directory and updates the appropriate interface version fields.

## Inputs

### `addon-dir`

**Optional** - Addon directory. List several, one per line, to update them all;
`versions-added` and `versions-removed` are then totals, and `result-json` is
`{"total_added", "total_removed", "addons": {<dir>: <result>}}`.

**Default**: `"."`

### `beta`, `ptr`

**Optional** - Set to `true` to include Beta or PTR interface versions.

**Default**: `"false"`

### `debug`, `verbose`, `no-color`, `no-emoji`

**Optional** - Set to `true` to control the output.

**Default**: `"false"`

## Examples

### Basic usage

```yaml
- name: Update TOC files
  uses: McTalian-WoW-Addons/wow-build-tools/toc/update@v2
```

### Update for PTR versions

```yaml
- name: Update TOC files
  uses: McTalian-WoW-Addons/wow-build-tools/toc/update@v2
  with:
    ptr: true
```

### Update for Beta versions

```yaml
- name: Update TOC files
  uses: McTalian-WoW-Addons/wow-build-tools/toc/update@v2
  with:
    beta: true
```

### Automatic updates with pull request

```yaml
name: Update TOC

on:
  schedule:
    - cron: 0 12 * * * # Runs daily at 12:00 UTC
  workflow_dispatch:

jobs:
  update-toc:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4

      - name: Update TOC files
        uses: McTalian-WoW-Addons/wow-build-tools/toc/update@v2

      - name: Create Pull Request
        uses: peter-evans/create-pull-request@v5
        with:
          commit-message: "chore: update TOC interface versions"
          title: "Update TOC interface versions"
          branch: update-toc
```

## License

MIT
