"""Asserts the package built from tests/fixtures/addon.

Usage: python3 -I tests/fixtures/assert-package.py <release dir holding the zip>
"""

import pathlib
import re
import sys
import zipfile

ADDON = "WBTReleaseProcessChecker"

# TOC file name suffix -> its "## Interface" value.
TOCS = {
    "": "120105, 120107",
    "_Vanilla": "11509",
    "_TBC": "20506",
    "_Mists": "50504",
}

# Every file in the zip outside Libs/, relative to the addon folder.
OWN_FILES = {
    "CHANGELOG.md",
    "Core.lua",
    "locale/deDE.lua",
    "locale/enUS.lua",
    "locale/index.xml",
    *(f"{ADDON}{suffix}.toc" for suffix in TOCS),
}

# The external may add files of its own; these have to be among them.
EXTERNAL_FILES = {"Libs/LibDeflate/LibDeflate.lua"}

# The version is a release tag, or "<tag>-<commits since>-g<hash>". The tag is
# "v2" when the moving major tag sits on the same commit as the version tag.
ZIP_NAME = re.compile(rf"{ADDON}-(v\d+(?:\.\d+\.\d+)?(?:-\d+-g[0-9a-f]+)?)\.zip")


def find_zip(release_dir):
    zips = sorted(path.name for path in release_dir.glob("*.zip"))
    if len(zips) != 1:
        sys.exit(f"expected one zip in {release_dir}, found: {zips}")
    match = ZIP_NAME.fullmatch(zips[0])
    if not match:
        sys.exit(f"unexpected zip name {zips[0]!r}, wanted {ZIP_NAME.pattern}")
    return release_dir / zips[0], match[1]


def check_files(names):
    problems = []
    outside = sorted(n for n in names if not n.startswith(f"{ADDON}/"))
    if outside:
        problems.append(f"entries outside the {ADDON} folder: {outside}")
    files = {
        n.removeprefix(f"{ADDON}/")
        for n in names
        if n.startswith(f"{ADDON}/") and not n.endswith("/")
    }
    own = {f for f in files if not f.startswith("Libs/")}
    for label, found in (
        ("missing from the zip", (OWN_FILES - own) | (EXTERNAL_FILES - files)),
        ("must not be in the zip", own - OWN_FILES),
    ):
        if found:
            problems.append(f"{label}: {sorted(found)}")
    return problems


def check_contents(read, version):
    problems = []

    def expect(name, condition, what):
        if not condition:
            problems.append(f"{name}: {what}")

    for suffix, interface in TOCS.items():
        name = f"{ADDON}{suffix}.toc"
        lines = read(name).splitlines()
        expect(name, f"## Interface: {interface}" in lines, "wrong Interface line")
        expect(name, f"## Version: {version}" in lines, f"Version is not {version}")
        expect(name, "Core.lua" in lines, "Core.lua is not listed")
        # The base TOC uses a backslash path, which WoW accepts; packaging
        # keeps it as written.
        locale_index = "locale/index.xml" if suffix else "locale\\index.xml"
        expect(name, locale_index in lines, f"{locale_index} is not listed")
        expect(
            name,
            not any("DebugTools" in line for line in lines),
            "still lists a file that ignore-unless removed",
        )

    core = read("Core.lua")
    expect("Core.lua", f'ns.version = "{version}"' in core, "version not replaced")
    expect("Core.lua", "--[===[@debug@" in core, "@debug@ block not disabled")
    expect("CHANGELOG.md", read("CHANGELOG.md").startswith(f"# {ADDON}"), "no title")
    return problems


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    path, version = find_zip(pathlib.Path(sys.argv[1]))
    with zipfile.ZipFile(path) as package:
        names = package.namelist()
        print("\n".join(sorted(names)))
        problems = check_files(names)
        if not problems:
            problems = check_contents(
                lambda name: package.read(f"{ADDON}/{name}").decode(), version
            )
    if problems:
        sys.exit("\n".join([f"{path.name} is wrong:", *problems]))
    print(f"{path.name}: package is as expected")


main()
