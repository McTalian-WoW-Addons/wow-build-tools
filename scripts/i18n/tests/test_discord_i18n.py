import os
import sys
import tempfile
import unittest
from unittest import mock

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

import discord_i18n as d  # noqa: E402
import missing_translation_check as m  # noqa: E402


class StubTests(unittest.TestCase):
    def test_stub_format(self):
        ref = {"A": '"Hello"', "B Key": "true", "C": "'it\\'s'", "D": '"x"'}
        lines = m.build_translation_stub(ref, {"D": '"y"'})
        self.assertEqual(
            lines, ['L["A"] = "Hello"', 'L["B Key"] = "B Key"', "L[\"C\"] = 'it\\'s'"]
        )

    def test_write_files(self):
        with tempfile.TemporaryDirectory() as tmp:
            m.write_translator_files(
                tmp, "ruRU.lua", {"A": '"a"', "B": '"b"'}, {"A": '"x"'}
            )
            self.assertEqual(
                open(f"{tmp}/ruRU_missing_keys.lua").read(), 'L["B"] = "b"\n'
            )
            self.assertIn(
                '"progress": 50.0', open(f"{tmp}/ruRU_missing_keys.json").read()
            )


class MarkerTests(unittest.TestCase):
    def test_roundtrip_replaces_marker(self):
        body = d.with_marker("report", {"hash": "a", "messages": ["1"]})
        body = d.with_marker(body, {"hash": "b", "messages": ["2"]})
        self.assertEqual(body.count("wbt-discord"), 1)
        self.assertEqual(d.parse_marker(body), {"hash": "b", "messages": ["2"]})

    def test_no_marker(self):
        self.assertEqual(d.parse_marker("nothing"), {})
        self.assertEqual(d.parse_marker(None), {})

    def test_webhook_fallback(self):
        self.assertEqual(d.webhook_for({"ruRU": "r", "*": "s"}, "deDE"), "s")
        self.assertIsNone(d.webhook_for({"ruRU": "r"}, "deDE"))


class SyncTests(unittest.TestCase):
    meta = {"progress": 50.0, "missing": 1, "total": 2}

    def test_split(self):
        chunks = d.split_stub("aaaa\nbbbb\ncccc\n", max_bytes=10)
        self.assertEqual(chunks, ["aaaa\nbbbb\n", "cccc\n"])

    def test_unchanged_skips(self):
        stub = 'L["A"] = "a"\n'
        state = {"hash": d.content_hash(stub), "messages": ["1"]}
        with mock.patch.object(d, "post_locale") as post:
            new, old = d.sync_locale("u", "ruRU", self.meta, stub, None, state)
        post.assert_not_called()
        self.assertEqual((new, old), (state, []))

    def test_changed_reposts_and_returns_old(self):
        with mock.patch.object(d, "post_locale", return_value=["9"]):
            new, old = d.sync_locale(
                "u",
                "ruRU",
                self.meta,
                "new\n",
                None,
                {"hash": "x", "messages": ["1", "2"]},
            )
        self.assertEqual(new["messages"], ["9"])
        self.assertEqual(old, ["1", "2"])

    def test_partial_post_cleans_up(self):
        calls = iter(["1", RuntimeError("boom")])

        def fake_post(*a, **k):
            r = next(calls)
            if isinstance(r, Exception):
                raise r
            return r

        with mock.patch.object(
            d, "split_stub", return_value=["a", "b"]
        ), mock.patch.object(
            d, "post_message", side_effect=fake_post
        ), mock.patch.object(
            d, "delete_message"
        ) as dele:
            with self.assertRaises(RuntimeError):
                d.post_locale("u", "ruRU", self.meta, "x", None)
        dele.assert_called_once_with("u", "1")


if __name__ == "__main__":
    unittest.main()


class CleanupTests(unittest.TestCase):
    def setUp(self):
        import create_or_update_i18n_issues as c

        self.c = c

    def issue(self, n, state, msgs=None):
        body = "report"
        if msgs:
            body = d.with_marker(body, {"hash": "h", "messages": msgs})
        return {"number": n, "state": state, "body": body}

    def test_closed_and_fully_translated_cleaned(self):
        hooks = {"*": "http://hook"}
        closed = [((None, "ruRU"), self.issue(1, "closed", ["10"]))]
        open_ = {
            (None, "itIT"): self.issue(2, "open", ["20"]),
            (None, "deDE"): self.issue(3, "open", ["30"]),
        }
        with mock.patch.object(d, "delete_old") as dele, mock.patch.object(
            self.c, "update_issue"
        ) as upd:
            self.c.cleanup_stale_discord(
                "o", "r", open_, closed, {(None, "deDE")}, hooks
            )
        self.assertEqual([c.args[1] for c in dele.call_args_list], [["10"], ["20"]])
        self.assertEqual([c.args[2] for c in upd.call_args_list], [1, 2])
        self.assertNotIn("wbt-discord", upd.call_args_list[0].args[3])

    def test_no_webhook_keeps_marker(self):
        closed = [((None, "ruRU"), self.issue(1, "closed", ["10"]))]
        with mock.patch.object(d, "delete_old") as dele, mock.patch.object(
            self.c, "update_issue"
        ) as upd:
            self.c.cleanup_stale_discord("o", "r", {}, closed, set(), {})
        dele.assert_not_called()
        upd.assert_not_called()

    def test_no_marker_noop(self):
        closed = [((None, "ruRU"), self.issue(1, "closed"))]
        with mock.patch.object(d, "delete_old") as dele:
            self.c.cleanup_stale_discord("o", "r", {}, closed, set(), {"*": "u"})
        dele.assert_not_called()
