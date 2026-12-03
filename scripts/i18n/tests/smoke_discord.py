r"""
End-to-end smoke test for the Discord i18n flow.

Real:  missing_translation_check.py + all Discord webhook calls.
Fake:  the GitHub API (in-memory issue store) — no token or repo needed.

The webhook URL is read from DISCORD_SMOKE_WEBHOOK (never hardcode it).
Messages it posts are deleted by the scenarios; a final sweep removes strays.

    DISCORD_SMOKE_WEBHOOK=https://discord.com/api/webhooks/... \
        python3 scripts/i18n/tests/smoke_discord.py
"""

import os
import sys
import tempfile

import requests

HERE = os.path.dirname(os.path.abspath(__file__))
I18N = os.path.dirname(HERE)
sys.path.insert(0, I18N)

import create_or_update_i18n_issues as c  # noqa: E402
import discord_i18n as d  # noqa: E402
import missing_translation_check as m  # noqa: E402

HOOK = os.environ.get("DISCORD_SMOKE_WEBHOOK")
if not HOOK:
    sys.exit("Set DISCORD_SMOKE_WEBHOOK")
os.environ["DISCORD_WEBHOOK_URLS"] = '{"*": "%s"}' % HOOK

ENUS = {
    "Hello": '"Hello"',
    "Bye": '"Goodbye"',
    "Quote": '"Say \\"hi\\""',
    "Bare": "true",
}

XML = (
    '<Ui xmlns="http://www.blizzard.com/wow/ui/">'
    '<Script file="enUS.lua"/><Script file="ruRU.lua"/></Ui>'
)

failures = []


def check(label, ok):
    print(f"  [{'PASS' if ok else 'FAIL'}] {label}")
    if not ok:
        failures.append(label)


def exists(mid):
    return d._request("GET", f"{HOOK}/messages/{mid}").status_code == 200


def write_locales(loc_dir, ru_keys):
    with open(f"{loc_dir}/index.xml", "w") as f:
        f.write(XML)
    with open(f"{loc_dir}/enUS.lua", "w") as f:
        f.write("\n".join(f'L["{k}"] = {v}' for k, v in ENUS.items()) + "\n")
    with open(f"{loc_dir}/ruRU.lua", "w") as f:
        f.write("\n".join(f'L["{k}"] = "x"' for k in ru_keys) + "\n")


def run_check(loc_dir, out_dir):
    os.environ["GITHUB_REPOSITORY"] = "o/r"
    sys.argv = [
        "missing_translation_check.py",
        "--locale-dir", loc_dir,
        "--output-dir", out_dir,
    ]  # fmt: skip
    m.main()


# ---- fake GitHub -----------------------------------------------------------
issues = {}  # number -> issue dict


def fake_get_all(owner, name):
    open_by, closed = {}, []
    for i in issues.values():
        loc = i["title"][len("i18n: ") : -len(" Translations")]
        (
            open_by.__setitem__(loc, i)
            if i["state"] == "open"
            else closed.append((loc, i))
        )
    return open_by, closed


def fake_create(owner, name, locale, body):
    n = len(issues) + 1
    issues[n] = {
        "number": n,
        "title": f"i18n: {locale} Translations",
        "body": body,
        "state": "open",
        "html_url": f"https://example.invalid/issues/{n}",
    }
    return issues[n]


def fake_update(owner, name, number, body):
    issues[number]["body"] = body
    return issues[number]


c.get_all_translation_issues = fake_get_all
c.create_issue = fake_create
c.update_issue = fake_update


def run_flow(out_dir):
    c.process_markdown_files(out_dir, "o", "r")


def msgs(n):
    return d.parse_marker(issues[n]["body"]).get("messages", [])


with tempfile.TemporaryDirectory() as tmp:
    loc, out = f"{tmp}/locale", f"{tmp}/out"
    os.makedirs(loc)

    print("1. first run posts message + file")
    write_locales(loc, ["Hello"])
    run_check(loc, out)
    run_flow(out)
    first = msgs(1)
    check("issue created with marker", len(issues) == 1 and len(first) == 1)
    check("message exists on Discord", bool(first) and exists(first[0]))
    r = d._request("GET", f"{HOOK}/messages/{first[0]}").json()
    check("file attached", r["attachments"][0]["filename"] == "ruRU_missing_keys.lua")
    body = requests.get(r["attachments"][0]["url"], timeout=30).text
    print("     attachment content:\n       " + body.replace("\n", "\n       "))
    check(
        "attachment has enUS literals",
        'L["Bye"] = "Goodbye"' in body
        and 'L["Quote"] = "Say \\"hi\\""' in body
        and 'L["Bare"] = "Bare"' in body,
    )

    print("2. unchanged rerun does nothing")
    run_check(loc, out)
    run_flow(out)
    check("same message ids", msgs(1) == first and exists(first[0]))

    print("3. changed keys: repost + delete old")
    write_locales(loc, ["Hello", "Bye"])
    run_check(loc, out)
    run_flow(out)
    second = msgs(1)
    check("new message id", second and second != first)
    check("new message exists", exists(second[0]))
    check("old message deleted", not exists(first[0]))

    print("4. issue closed (still missing keys): old cleaned, new issue posted")
    issues[1]["state"] = "closed"
    run_check(loc, out)
    run_flow(out)
    check("old message deleted", not exists(second[0]))
    check("closed issue marker stripped", "wbt-discord" not in issues[1]["body"])
    check(
        "new issue created + posted",
        len(issues) == 2 and len(msgs(2)) == 1 and exists(msgs(2)[0]),
    )

    print("5. fully translated: messages removed")
    third = msgs(2)
    write_locales(loc, list(ENUS))
    run_check(loc, out)
    run_flow(out)
    check("message deleted", not exists(third[0]))
    check("marker stripped", "wbt-discord" not in issues[2]["body"])

    # Sweep stray messages if a scenario failed midway.
    for i in issues.values():
        for mid in d.parse_marker(i["body"]).get("messages", []):
            d.delete_message(HOOK, mid)

print()
print("FAILED: " + ", ".join(failures) if failures else "ALL PASSED")
sys.exit(1 if failures else 0)
