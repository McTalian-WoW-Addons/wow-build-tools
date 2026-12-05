# Deprecation Tracker

Tracking features and APIs that are deprecated or have been removed.

## Removed in v2.0

### `toc/update` GitHub Action - `args` Input

**Deprecated:** v1.x  
**Removed:** v2.0  
**Reason:** Replaced with individual, type-safe inputs for better usability and validation  
**Migration Path:** Replace `args` input with individual inputs:

| Old Format            | New Inputs              |
| --------------------- | ----------------------- |
| `args: -a addon-name` | `addon-dir: addon-name` |
| `args: -b`            | `beta: true`            |
| `args: -p`            | `ptr: true`             |
| `args: -v`            | `debug: true`           |
| `args: -V`            | `verbose: true`         |
| `args: --no-color`    | `no-color: true`        |
| `args: --no-emoji`    | `no-emoji: true`        |

**Current Behavior:** The input does not exist at `@v2`. Passing it only draws GitHub's unknown input warning, and its flags are ignored.

**Example Migration:**

Before:

```yaml
- uses: McTalian-WoW-Addons/wow-build-tools/toc/update@v1
  with:
    args: -a MyAddon -b -p
```

After:

```yaml
- uses: McTalian-WoW-Addons/wow-build-tools/toc/update@v2
  with:
    addon-dir: MyAddon
    beta: true
    ptr: true
```
