r"""
discord_i18n.py

Helpers for mirroring a locale's missing keys to a Discord channel through a
channel webhook. Webhooks can delete their own messages, so no bot is needed.

State lives in the GitHub issue body as a hidden marker:

    <!-- wbt-discord: {"hash": "...", "messages": ["123", "456"]} -->

so each run can (a) skip reposting when nothing changed, and (b) delete the
previous messages before/after posting new ones.

Configuration (env):
    DISCORD_WEBHOOK_URLS  JSON object mapping locale -> webhook URL, e.g.
                          {"ruRU": "https://discord.com/api/webhooks/...",
                           "*": "https://..."}   ("*" is an optional fallback)
                          Unset/empty disables the Discord integration.
"""

import hashlib
import json
import os
import re
import time

import requests

MARKER_RE = re.compile(r"<!-- wbt-discord: (\{.*?\}) -->")
# Discord's per-message attachment limit is >= 10 MB for webhooks; stay under.
MAX_FILE_BYTES = 8 * 1024 * 1024
TIMEOUT = 30
MAX_RETRIES = 5


def load_webhooks():
    raw = os.environ.get("DISCORD_WEBHOOK_URLS", "").strip()
    if not raw:
        return {}
    data = json.loads(raw)
    if not isinstance(data, dict):
        raise ValueError("DISCORD_WEBHOOK_URLS must be a JSON object")
    return data


def webhook_for(webhooks, locale):
    return webhooks.get(locale) or webhooks.get("*")


def parse_marker(body):
    """Return the stored state dict from an issue body, or {}."""
    match = MARKER_RE.search(body or "")
    if not match:
        return {}
    try:
        return json.loads(match.group(1))
    except json.JSONDecodeError:
        return {}


def strip_marker(body):
    return MARKER_RE.sub("", body or "").rstrip() + "\n"


def with_marker(body, state):
    return f"{strip_marker(body)}\n<!-- wbt-discord: {json.dumps(state)} -->\n"


def content_hash(stub_text):
    return hashlib.sha256(stub_text.encode("utf-8")).hexdigest()[:16]


def split_stub(stub_text, max_bytes=MAX_FILE_BYTES):
    """Split stub text into chunks <= max_bytes on line boundaries."""
    chunks, current, size = [], [], 0
    for line in stub_text.splitlines(keepends=True):
        n = len(line.encode("utf-8"))
        if current and size + n > max_bytes:
            chunks.append("".join(current))
            current, size = [], 0
        current.append(line)
        size += n
    if current:
        chunks.append("".join(current))
    return chunks


def _request(method, url, **kwargs):
    """requests wrapper that honors Discord 429 rate limits."""
    for _ in range(MAX_RETRIES):
        response = requests.request(method, url, timeout=TIMEOUT, **kwargs)
        if response.status_code != 429:
            return response
        retry_after = float(response.json().get("retry_after", 1))
        time.sleep(retry_after + 0.1)
    response.raise_for_status()
    return response


def post_message(webhook_url, content, filename=None, file_text=None):
    """Post a message (optionally with an attached file); return its id."""
    payload = {"content": content, "allowed_mentions": {"parse": []}}
    kwargs = {"params": {"wait": "true"}}
    if filename is not None:
        kwargs["data"] = {"payload_json": json.dumps(payload)}
        kwargs["files"] = {
            "files[0]": (filename, file_text.encode("utf-8"), "text/plain")
        }
    else:
        kwargs["json"] = payload
    response = _request("POST", webhook_url, **kwargs)
    response.raise_for_status()
    return response.json()["id"]


def delete_message(webhook_url, message_id):
    response = _request("DELETE", f"{webhook_url}/messages/{message_id}")
    if response.status_code not in (204, 404):  # 404: already gone
        response.raise_for_status()


def build_summary(locale, meta, issue_url, part=None, parts=1):
    addon = meta.get("addon")  # set only for non-primary addon folders
    label = f"{addon} {locale}" if addon else locale
    lines = [
        f"**{label}** — {meta['progress']}% translated, "
        f"**{meta['missing']}** of {meta['total']} keys missing",
    ]
    if parts > 1:
        lines[0] += f" (part {part}/{parts})"
    lines.append(
        "Fill in the translations in the attached file and send them back "
        "here or on the issue."
    )
    if issue_url:
        lines.append(f"Issue: {issue_url}")
    return "\n".join(lines)


def post_locale(webhook_url, locale, meta, stub_text, issue_url):
    """Post summary + attached stub file(s); return list of message ids."""
    chunks = split_stub(stub_text)
    ids = []
    try:
        for i, chunk in enumerate(chunks, start=1):
            prefix = f"{meta['addon']}_{locale}" if meta.get("addon") else locale
            name = f"{prefix}_missing_keys.lua"
            if len(chunks) > 1:
                name = f"{prefix}_missing_keys_part{i}.lua"
            ids.append(
                post_message(
                    webhook_url,
                    build_summary(locale, meta, issue_url, i, len(chunks)),
                    name,
                    chunk,
                )
            )
    except Exception:
        for mid in ids:  # don't leave a half-posted set behind
            delete_message(webhook_url, mid)
        raise
    return ids


def sync_locale(webhook_url, locale, meta, stub_text, issue_url, old_state):
    """
    Repost the locale's missing keys if they changed.
    Returns (new_state, old_message_ids_to_delete). Caller must persist
    new_state to the issue *before* calling delete_old, so ids are never lost.
    """
    digest = content_hash(stub_text)
    if old_state.get("hash") == digest and old_state.get("messages"):
        return old_state, []
    ids = post_locale(webhook_url, locale, meta, stub_text, issue_url)
    return {"hash": digest, "messages": ids}, old_state.get("messages", [])


def delete_old(webhook_url, message_ids):
    for mid in message_ids:
        delete_message(webhook_url, mid)
