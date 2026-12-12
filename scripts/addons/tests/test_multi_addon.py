import contextlib
import io
import os
import sys
import tempfile
import unittest
import zipfile

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

import multi_addon as m  # noqa: E402


def write(path, text=""):
    os.makedirs(os.path.dirname(path) or ".", exist_ok=True)
    with open(path, "w") as f:
        f.write(text)


class RepoCase(unittest.TestCase):
    """Runs each test inside a throwaway three-addon repo."""

    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.addCleanup(os.chdir, os.getcwd())
        os.chdir(tmp.name)
        for name in ("Core", "Core_Zed", "Core_Alpha"):
            write(f"{name}/{name}.toc")
        write(
            "Core/locale/index.xml",
            '<Ui xmlns="http://www.blizzard.com/wow/ui/">'
            '<Script file="enUS.lua"/><Script file="deDE.lua"/></Ui>',
        )
        write("Core/locale/enUS.lua", 'L["A"] = true\n')
        write("Core/locale/deDE.lua", "")
        for name in ("index.xml", "enUS.lua", "deDE.lua"):
            with open(f"Core/locale/{name}") as f:
                write(f"Core_Alpha/locale/{name}", f.read())
        write("NotAnAddon/readme.md")
        write(".release/Hidden/Hidden.toc")
        write(".hidden/.hidden.toc")

    def run_main(self, *argv, **env):
        env = {"ADDON_NAME": "Core", **env}
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = m.main(list(argv), env)
        return code, out.getvalue(), err.getvalue()


class ResolveTests(RepoCase):
    def test_primary_only(self):
        self.assertEqual(m.resolve("Core"), ["Core"])

    def test_names_primary_first_deduped_sorted(self):
        self.assertEqual(
            m.resolve("Core", "Core_Zed\n Core_Alpha/ Core"),
            ["Core", "Core_Alpha", "Core_Zed"],
        )

    def test_discovery(self):
        self.assertEqual(
            m.resolve("Core_Zed", discover_addons=True),
            ["Core_Zed", "Core", "Core_Alpha"],
        )

    def test_missing_folder(self):
        with self.assertRaisesRegex(m.AddonError, "not found: Nope"):
            m.resolve("Core", "Nope")

    def test_rejects_paths_and_flags(self):
        for bad in ("../x", "-rf", "a;b", "$(id)"):
            with self.assertRaisesRegex(m.AddonError, "Not an addon folder"):
                m.resolve("Core", bad)

    def test_list_command(self):
        code, out, _ = self.run_main("list", DISCOVER_ADDONS="true")
        self.assertEqual((code, out), (0, "Core\nCore_Alpha\nCore_Zed\n"))

    def test_discover_false_string(self):
        self.assertEqual(self.run_main("list", DISCOVER_ADDONS="false")[1], "Core\n")


class LocaleTests(RepoCase):
    def test_targets_skip_addons_without_locale_and_override_primary(self):
        with contextlib.redirect_stdout(io.StringIO()):
            targets = m.locale_targets(["Core", "Core_Alpha", "Core_Zed"], "x/loc")
        self.assertEqual(
            targets, [("Core", "x/loc"), ("Core_Alpha", "Core_Alpha/locale")]
        )

    def test_translations_output_layout(self):
        code, _, err = self.run_main("translations", DISCOVER_ADDONS="true")
        self.assertEqual(code, 0, err)
        self.assertTrue(os.path.isfile(".i18n-output/deDE.lua_missing_keys.md"))
        self.assertTrue(
            os.path.isfile(".i18n-output/Core_Alpha/deDE.lua_missing_keys.md")
        )
        self.assertFalse(os.path.exists(".i18n-output/Core_Zed"))

    def test_failures_cover_all_folders(self):
        for name in ("Core", "Core_Alpha"):
            write(f"{name}/locale/deDE.lua", 'L["Extra"] = "x"\n')
        code, _, err = self.run_main("translations", DISCOVER_ADDONS="true")
        self.assertEqual(code, 1)
        self.assertIn("Core, Core_Alpha", err)

    def test_missing_keys_and_hardcode_name_the_bad_folder(self):
        write("Core_Alpha/a.lua", 'local x = L["Undefined"]\n')
        code, _, err = self.run_main("missing-keys", DISCOVER_ADDONS="true")
        self.assertEqual(code, 1)
        self.assertTrue(err.strip().endswith("Core_Alpha"), err)

    def test_organize_checks_every_locale_dir(self):
        code, _, err = self.run_main("organize", DISCOVER_ADDONS="true")
        self.assertEqual(code, 1)
        self.assertTrue(err.strip().endswith("Core, Core_Alpha"), err)

    def test_locale_check_runs_binary_in_every_locale_dir(self):
        code, _, err = self.run_main(
            "locale-check", "--binary", "false", DISCOVER_ADDONS="true"
        )
        self.assertEqual(code, 1)
        self.assertTrue(err.strip().endswith("Core, Core_Alpha"), err)
        self.assertEqual(self.run_main("locale-check", "--binary", "true")[0], 0)

    def test_locale_check_passes_ignore_deleted_paths(self):
        write(
            "fake.py",
            "#!/usr/bin/env python3\n"
            "import sys\n"
            "want = ['--ignore-deleted', 'A/locale/enUS.lua', "
            "'--ignore-deleted', 'B/locale/enUS.lua']\n"
            "sys.exit(0 if sys.argv[-4:] == want else 1)\n",
        )
        # The fake binary must be executable; it lives in a throwaway temp dir.
        # trunk-ignore(bandit/B103)
        os.chmod("fake.py", 0o755)
        code, _, _ = self.run_main(
            "locale-check",
            "--binary",
            "./fake.py",
            IGNORE_DELETED="A/locale/enUS.lua\n\nB/locale/enUS.lua\n",
        )
        self.assertEqual(code, 0)
        self.assertEqual(self.run_main("locale-check", "--binary", "./fake.py")[0], 1)

    def test_locale_changes_passes_token_region_only_when_asked(self):
        write(
            "script.py",
            "import sys\nsys.exit(0 if '--token-region' in sys.argv else 1)\n",
        )
        args = ("locale-changes", "--script", "script.py", "--base-ref", "main")
        self.assertEqual(self.run_main(*args, "--token-region")[0], 0)
        self.assertEqual(self.run_main(*args)[0], 1)


class PackageTests(RepoCase):
    def make_zip(self, name, *entries):
        os.makedirs(".release", exist_ok=True)
        with zipfile.ZipFile(f".release/{name}", "w") as z:
            for entry in entries:
                z.writestr(entry, "")

    def test_zip_complete(self):
        self.make_zip("a.zip", "Core/Core.toc", "Core_Zed/Core_Zed_Mainline.toc")
        self.assertEqual(self.run_main("check-zip", ADDON_NAMES="Core_Zed")[0], 0)

    def test_zip_missing_folder(self):
        self.make_zip("a.zip", "Core/Core.toc", "Core_Zed/Core_Zed.toc")
        self.make_zip("a-nolib.zip", "Core/Core.toc", "Core/Core_Zed/x.toc")
        code, _, err = self.run_main("check-zip", ADDON_NAMES="Core_Zed")
        self.assertEqual(code, 1)
        self.assertIn("a-nolib.zip is missing addon folder(s): Core_Zed", err)
        self.assertIn("move-folders", err)
        self.assertNotIn("a.zip is missing", err)

    def test_no_zip(self):
        self.assertEqual(self.run_main("check-zip")[0], 1)

    def test_toc_check_missing_package_dir(self):
        os.makedirs(".release/Core")
        code, _, err = self.run_main(
            "toc-check", "--binary", "true", ADDON_NAMES="Core_Zed"
        )
        self.assertEqual(code, 1)
        self.assertIn("move-folders", err)

    def test_toc_check_runs_each(self):
        os.makedirs(".release/Core")
        os.makedirs(".release/Core_Zed")
        code, out, _ = self.run_main(
            "toc-check", "--binary", "true", ADDON_NAMES="Core_Zed"
        )
        self.assertEqual(code, 0)
        self.assertIn("::group::Core_Zed", out)


if __name__ == "__main__":
    unittest.main()
