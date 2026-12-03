import os
import sys
import tempfile
import unittest
from unittest import mock

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

import create_or_update_i18n_issues as c  # noqa: E402
import discord_i18n as d  # noqa: E402
import missing_translation_check as m  # noqa: E402


def report(directory, locale):
    os.makedirs(directory, exist_ok=True)
    with open(os.path.join(directory, f"{locale}.lua_missing_keys.md"), "w") as f:
        f.write(f"body {directory}")


def issue(number, title, state="open", body=""):
    return {
        "number": number,
        "title": title,
        "state": state,
        "body": body,
        "html_url": f"url/{number}",
    }


class TitleTests(unittest.TestCase):
    def test_legacy_title_unchanged(self):
        self.assertEqual(c.issue_title(None, "deDE"), "i18n: deDE Translations")
        self.assertEqual(c.parse_issue_title("i18n: deDE Translations"), (None, "deDE"))

    def test_addon_title_round_trip(self):
        title = c.issue_title("Core_Alpha", "deDE")
        self.assertEqual(title, "i18n: Core_Alpha deDE Translations")
        self.assertEqual(c.parse_issue_title(title), ("Core_Alpha", "deDE"))

    def test_unrelated_title(self):
        self.assertIsNone(c.parse_issue_title("Translations are broken"))


class ProcessTests(unittest.TestCase):
    def process(self, root, existing, webhooks=None):
        response = mock.Mock()
        response.json.return_value = {"items": existing}
        created, updated = mock.Mock(), mock.Mock()
        created.json.return_value = {"number": 99, "html_url": "url/99"}
        updated.json.return_value = {}
        with (
            mock.patch.object(c.requests, "get", return_value=response),
            mock.patch.object(c.requests, "post", return_value=created) as post,
            mock.patch.object(c.requests, "patch", return_value=updated) as patch,
            mock.patch.object(
                c.discord_i18n, "load_webhooks", return_value=webhooks or {}
            ),
            mock.patch.object(c.discord_i18n, "delete_old") as delete,
            mock.patch("builtins.print"),
        ):
            c.process_markdown_files(root, "o", "r")
        titles = [call.kwargs["json"]["title"] for call in post.call_args_list]
        numbers = [int(call.args[0].rsplit("/", 1)[1]) for call in patch.call_args_list]
        return titles, numbers, delete

    def test_single_addon_matches_existing_issue(self):
        with tempfile.TemporaryDirectory() as tmp:
            report(tmp, "deDE")
            report(tmp, "frFR")
            titles, numbers, _ = self.process(
                tmp, [issue(1, "i18n: deDE Translations")]
            )
        self.assertEqual(titles, ["i18n: frFR Translations"])
        self.assertEqual(numbers, [1])

    def test_same_locale_in_two_addons(self):
        with tempfile.TemporaryDirectory() as tmp:
            report(tmp, "deDE")
            report(f"{tmp}/Core_Alpha", "deDE")
            report(f"{tmp}/Core_Zed", "deDE")
            titles, numbers, _ = self.process(
                tmp,
                [
                    issue(1, "i18n: deDE Translations"),
                    issue(2, "i18n: Core_Alpha deDE Translations"),
                ],
            )
        self.assertEqual(titles, ["i18n: Core_Zed deDE Translations"])
        self.assertEqual(sorted(numbers), [1, 2])

    def test_discord_cleanup_is_per_addon(self):
        marker = d.with_marker("x", {"hash": "h", "messages": ["m1"]})
        with tempfile.TemporaryDirectory() as tmp:
            report(tmp, "deDE")
            _, numbers, delete = self.process(
                tmp,
                [
                    issue(1, "i18n: deDE Translations"),
                    issue(2, "i18n: Core_Alpha deDE Translations", body=marker),
                ],
                {"deDE": "hook"},
            )
        # Only the addon with nothing missing loses its messages.
        delete.assert_called_once_with("hook", ["m1"])
        self.assertIn(2, numbers)

    def test_discord_names_non_primary_addon(self):
        meta = {"progress": 50.0, "missing": 1, "total": 2}
        self.assertTrue(d.build_summary("deDE", meta, None).startswith("**deDE**"))
        self.assertTrue(
            d.build_summary("deDE", {**meta, "addon": "X"}, None).startswith(
                "**X deDE**"
            )
        )


class OutputDirTests(unittest.TestCase):
    def test_rerun_keeps_other_addons_reports(self):
        with tempfile.TemporaryDirectory() as tmp:
            locale = f"{tmp}/locale"
            os.makedirs(locale)
            with open(f"{locale}/index.xml", "w") as f:
                f.write('<Ui xmlns="x"><Script file="enUS.lua"/></Ui>')
            open(f"{locale}/enUS.lua", "w").close()
            out = f"{tmp}/out"
            report(f"{out}/Other", "deDE")
            report(out, "frFR")
            argv = ["x", "--locale-dir", locale, "--output-dir", out]
            with mock.patch.object(sys, "argv", argv), mock.patch("builtins.print"):
                m.main()
            self.assertEqual(os.listdir(out), ["Other"])
            self.assertEqual(len(os.listdir(f"{out}/Other")), 1)


if __name__ == "__main__":
    unittest.main()
