r"""
multi_addon.py

Drives the reusable workflows for repos with several addon folders. Only used
when a caller sets `addon-names` or `discover-addons`; single-addon callers run
the plain commands in the workflow files.

Configuration (env, so workflow inputs are never interpolated into a shell):
    ADDON_NAME       Primary (core) addon folder. Required.
    ADDON_NAMES      Extra addon folders, space- or newline-separated.
    DISCOVER_ADDONS  "true" adds every top-level <Name>/ holding <Name>/<Name>.toc.
    LOCALE_DIR       Locale directory override for the primary addon only.

Every command covers all folders before failing, and names the ones that failed.
Standard library only.
"""

import argparse
import glob
import os
import re
import subprocess  # trunk-ignore(bandit/B404)
import sys
import zipfile

NAME_RE = re.compile(r"[A-Za-z0-9_!][A-Za-z0-9_!.\-]*")
I18N_DIR = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "i18n")
OUTPUT_DIR = ".i18n-output"


class AddonError(Exception):
    pass


def discover(root="."):
    """Top-level <Name>/ folders holding <Name>/<Name>.toc. Hidden ones don't count."""
    return [
        name
        for name in os.listdir(root)
        if not name.startswith(".")
        and os.path.isfile(os.path.join(root, name, f"{name}.toc"))
    ]


def resolve(primary, names="", discover_addons=False, root="."):
    """Return the addon folders: the primary first, then the rest sorted."""
    primary = primary.strip().rstrip("/")
    if not primary:
        raise AddonError("ADDON_NAME is empty")
    others = {n.rstrip("/") for n in names.split()}
    if discover_addons:
        others.update(discover(root))
    others.discard(primary)
    folders = [primary, *sorted(others)]

    invalid = [n for n in folders if not NAME_RE.fullmatch(n)]
    if invalid:
        raise AddonError(f"Not an addon folder name: {', '.join(invalid)}")
    absent = [n for n in folders if not os.path.isdir(os.path.join(root, n))]
    if absent:
        raise AddonError(f"Addon folder(s) not found: {', '.join(absent)}")
    return folders


def locale_targets(folders, override=""):
    """
    (addon, locale_dir) pairs. The primary is always included (as in a
    single-addon run) and honors the override; others only if they have a
    locale/enUS.lua.
    """
    primary, others = folders[0], folders[1:]
    targets = [(primary, override or f"{primary}/locale")]
    for name in others:
        locale_dir = f"{name}/locale"
        if os.path.isfile(os.path.join(locale_dir, "enUS.lua")):
            targets.append((name, locale_dir))
        else:
            print(f"{name}: no {locale_dir}/enUS.lua, skipping locale check")
    return targets


def run_each(commands):
    """Run every (label, argv); raise naming all the labels that failed."""
    failed = []
    for label, argv in commands:
        print(f"::group::{label}", flush=True)
        # argv lists, no shell; folder names are validated by resolve().
        # trunk-ignore(bandit/B603)
        result = subprocess.run(argv, check=False)
        print("::endgroup::", flush=True)
        if result.returncode != 0:
            failed.append(label)
    if failed:
        raise AddonError(f"Failed for addon folder(s): {', '.join(failed)}")


def i18n_script(name, *args):
    return [sys.executable, os.path.join(I18N_DIR, name), *args]


def cmd_translations(folders, args, env):
    commands = []
    for addon, locale_dir in locale_targets(folders, env.get("LOCALE_DIR", "")):
        # The primary's reports stay at the root of the output dir, so its issue
        # titles match a single-addon run. Others get a subdirectory each.
        output_dir = OUTPUT_DIR
        if addon != folders[0]:
            output_dir = os.path.join(OUTPUT_DIR, addon)
        commands.append(
            (
                addon,
                i18n_script(
                    "missing_translation_check.py",
                    "--locale-dir",
                    locale_dir,
                    "--locale-xml",
                    args.locale_xml,
                    "--output-dir",
                    output_dir,
                ),
            )
        )
    run_each(commands)


def cmd_organize(folders, args, env):
    run_each(
        (
            addon,
            i18n_script(
                "organize_translations.py",
                "--locale-dir",
                locale_dir,
                "--locale-xml",
                args.locale_xml,
                "--check",
            ),
        )
        for addon, locale_dir in locale_targets(folders, env.get("LOCALE_DIR", ""))
    )


def cmd_hardcode(folders, args, env):
    extra = []
    if args.ignore_dirs.split():
        extra += ["--ignore-dirs", "icons", "locale", *args.ignore_dirs.split()]
    if args.ignore_files.split():
        extra += ["--ignore-files", *args.ignore_files.split()]
    run_each(
        (addon, i18n_script("hardcode_string_check.py", "--addon-dir", addon, *extra))
        for addon in folders
    )


def cmd_missing_keys(folders, args, env):
    run_each(
        (
            addon,
            i18n_script(
                "check_for_missing_locale_keys.py",
                "--addon-dir",
                addon,
                "--locale-dir",
                locale_dir,
                "--locale-table",
                args.locale_table,
            ),
        )
        for addon, locale_dir in locale_targets(folders, env.get("LOCALE_DIR", ""))
    )


def cmd_locale_changes(folders, args, env):
    run_each(
        (
            addon,
            [
                sys.executable,
                args.script,
                "--locale-dir",
                locale_dir,
                "--base-ref",
                args.base_ref,
                *(["--token-region"] if args.token_region else []),
            ],
        )
        for addon, locale_dir in locale_targets(folders, env.get("LOCALE_DIR", ""))
    )


def cmd_locale_resolve(folders, args, env):
    run_each(
        (
            addon,
            [
                args.binary,
                "locale",
                "resolve",
                "--dir",
                locale_dir,
                "--bump",
                "auto",
                "--base",
                args.base_ref,
                "--check",
            ],
        )
        for addon, locale_dir in locale_targets(folders, env.get("LOCALE_DIR", ""))
    )


def cmd_locale_check(folders, args, env):
    ignored = [
        arg
        for path in env.get("IGNORE_DELETED", "").splitlines()
        if path.strip()
        for arg in ("--ignore-deleted", path.strip())
    ]
    run_each(
        (addon, [args.binary, "locale", "check", "--dir", locale_dir, *ignored])
        for addon, locale_dir in locale_targets(folders, env.get("LOCALE_DIR", ""))
    )


def zip_folders(path):
    """Top-level folders of a zip that hold a .toc file directly."""
    with zipfile.ZipFile(path) as archive:
        parts = (name.split("/") for name in archive.namelist())
        return {p[0] for p in parts if len(p) == 2 and p[1].lower().endswith(".toc")}


def move_folders_hint(missing):
    return (
        f"missing addon folder(s): {', '.join(missing)}. Add them to "
        "`move-folders` in the primary addon's .pkgmeta so they ship in the package."
    )


def cmd_check_zip(folders, args, env):
    zips = sorted(glob.glob(os.path.join(args.release_dir, "*.zip")))
    if not zips:
        raise AddonError(f"No zip files found in {args.release_dir}")
    problems = []
    for path in zips:
        present = zip_folders(path)
        missing = [f for f in folders if f not in present]
        if missing:
            problems.append(f"{os.path.basename(path)} is {move_folders_hint(missing)}")
        else:
            print(f"{os.path.basename(path)}: contains {', '.join(folders)}")
    if problems:
        raise AddonError("\n".join(problems))


def cmd_toc_check(folders, args, env):
    missing = [
        f for f in folders if not os.path.isdir(os.path.join(args.release_dir, f))
    ]
    if missing:
        raise AddonError(f"{args.release_dir} is {move_folders_hint(missing)}")
    run_each(
        (
            addon,
            [
                args.binary,
                "toc",
                "check",
                "-a",
                os.path.join(args.release_dir, addon),
                "--skip-interface-check",
            ],
        )
        for addon in folders
    )


def cmd_list(folders, args, env):
    print("\n".join(folders))


def parse_args(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[1])
    sub = parser.add_subparsers(dest="command", required=True)

    def add(name, func, *options):
        p = sub.add_parser(name)
        p.set_defaults(func=func)
        for flag, kwargs in options:
            p.add_argument(flag, **kwargs)

    required = {"required": True}
    locale_xml = ("--locale-xml", {"default": "index.xml"})
    base_ref = ("--base-ref", required)
    binary = ("--binary", required)
    release_dir = ("--release-dir", {"default": ".release"})

    add("list", cmd_list)
    add("translations", cmd_translations, locale_xml)
    add("organize", cmd_organize, locale_xml)
    add(
        "hardcode",
        cmd_hardcode,
        ("--ignore-dirs", {"default": ""}),
        ("--ignore-files", {"default": ""}),
    )
    add("missing-keys", cmd_missing_keys, ("--locale-table", {"default": "L"}))
    add(
        "locale-changes",
        cmd_locale_changes,
        ("--script", required),
        base_ref,
        ("--token-region", {"action": "store_true"}),
    )
    add("locale-resolve", cmd_locale_resolve, binary, base_ref)
    add("locale-check", cmd_locale_check, binary)
    add("check-zip", cmd_check_zip, release_dir)
    add("toc-check", cmd_toc_check, binary, release_dir)
    return parser.parse_args(argv)


def main(argv=None, env=os.environ):
    args = parse_args(argv)
    try:
        folders = resolve(
            env.get("ADDON_NAME", ""),
            env.get("ADDON_NAMES", ""),
            env.get("DISCOVER_ADDONS", "").lower() == "true",
        )
        if args.command != "list":
            print(f"Addon folders: {', '.join(folders)}", flush=True)
        args.func(folders, args, env)
    except AddonError as error:
        # %0A keeps a multi-line message inside one workflow annotation.
        print("::error::" + str(error).replace("\n", "%0A"), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
