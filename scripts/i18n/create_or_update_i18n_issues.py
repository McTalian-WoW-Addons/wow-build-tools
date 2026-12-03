r"""
create_or_update_i18n_issues.py

Reads per-locale markdown reports from --output-dir (produced by
missing_translation_check.py) and creates or updates GitHub issues
for each locale with an "i18n" label.

Repo is read from the GITHUB_REPOSITORY environment variable
(automatically set by GitHub Actions).
GITHUB_TOKEN must be set for API authentication.

Usage:
    uv run --with requests --no-project create_or_update_i18n_issues.py \\
        [--output-dir .i18n-output]
"""

import argparse
import json
import os

import discord_i18n
import requests

GITHUB_API_URL = "https://api.github.com"
GITHUB_TOKEN = os.getenv("GITHUB_TOKEN")

headers = {
    "Authorization": f"Bearer {GITHUB_TOKEN}",
    "Accept": "application/vnd.github.v3+json",
}

DEFAULT_GET_TIMEOUT = 10
DEFAULT_PATCH_TIMEOUT = 10


def parse_args():
    parser = argparse.ArgumentParser(
        description=(
            "Create or update GitHub issues for each locale with missing "
            "translation reports."
        )
    )
    parser.add_argument(
        "--output-dir",
        default=".i18n-output",
        help="Directory containing markdown report files (default: .i18n-output)",
    )
    return parser.parse_args()


def get_repo():
    """Read the GitHub repository (owner/name) from the GITHUB_REPOSITORY env var."""
    github_repository = os.environ.get("GITHUB_REPOSITORY")
    if not github_repository:
        raise ValueError("GITHUB_REPOSITORY environment variable is not set")
    parts = github_repository.split("/")
    if len(parts) != 2:
        raise ValueError(f"Invalid GITHUB_REPOSITORY format: {github_repository}")
    return parts[0], parts[1]


def get_all_translation_issues(repo_owner, repo_name):
    """
    Search for 'i18n' issues in any state.
    Returns (open_by_locale, closed_issues): a dict locale -> open issue, and a
    list of (locale, issue) for non-open ones (so Discord state can be cleaned up).
    """
    search_url = f"{GITHUB_API_URL}/search/issues"
    query = f"repo:{repo_owner}/{repo_name} is:issue label:i18n"

    items = []
    page = 1
    while True:
        response = requests.get(
            search_url,
            headers=headers,
            params={"q": query, "per_page": 100, "page": page},
            timeout=DEFAULT_GET_TIMEOUT,
        )
        response.raise_for_status()
        batch = response.json().get("items", [])
        items.extend(batch)
        if len(batch) < 100:
            break
        page += 1

    open_by_locale = {}
    closed_issues = []
    for issue in items:
        title = issue["title"]
        # Strip the 'i18n: ' prefix and ' Translations' suffix to extract the locale
        if title.startswith("i18n: ") and title.endswith(" Translations"):
            locale = title[len("i18n: ") : -len(" Translations")]
            if issue["state"] == "open":
                open_by_locale[locale] = issue
            else:
                closed_issues.append((locale, issue))

    return open_by_locale, closed_issues


def create_issue(repo_owner, repo_name, locale, markdown_content):
    """Create a new GitHub issue for the given locale."""
    issue_url = f"{GITHUB_API_URL}/repos/{repo_owner}/{repo_name}/issues"
    issue_data = {
        "title": f"i18n: {locale} Translations",
        "body": markdown_content,
        "labels": ["i18n"],
    }

    response = requests.post(
        issue_url, headers=headers, json=issue_data, timeout=DEFAULT_GET_TIMEOUT
    )
    response.raise_for_status()
    print(f"Issue created: {response.json().get('html_url')}")
    return response.json()


def update_issue(repo_owner, repo_name, issue_number, markdown_content):
    """Update an existing GitHub issue with new markdown content."""
    issue_url = f"{GITHUB_API_URL}/repos/{repo_owner}/{repo_name}/issues/{issue_number}"

    response = requests.patch(
        issue_url,
        headers=headers,
        json={"body": markdown_content},
        timeout=DEFAULT_PATCH_TIMEOUT,
    )
    response.raise_for_status()
    print(f"Issue updated: {response.json().get('html_url')}")
    return response.json()


def read_discord_inputs(output_directory, locale):
    """Return (meta, stub_text) for a locale, or (None, None) if unavailable."""
    meta_path = os.path.join(output_directory, f"{locale}_missing_keys.json")
    stub_path = os.path.join(output_directory, f"{locale}_missing_keys.lua")
    if not (os.path.exists(meta_path) and os.path.exists(stub_path)):
        return None, None
    with open(meta_path, encoding="utf-8") as f:
        meta = json.load(f)
    with open(stub_path, encoding="utf-8") as f:
        return meta, f.read()


def release_discord_messages(
    repo_owner, repo_name, locale, issue, webhooks, new_body=None
):
    """
    Delete the Discord messages recorded in an issue's marker and strip the
    marker from the issue. Skipped (marker kept) when no webhook is configured.
    """
    state = discord_i18n.parse_marker(issue.get("body"))
    if not state:
        return
    webhook_url = discord_i18n.webhook_for(webhooks, locale)
    if not webhook_url:
        print(f"No webhook for {locale}; leaving Discord state on #{issue['number']}")
        return
    discord_i18n.delete_old(webhook_url, state.get("messages", []))
    body = discord_i18n.strip_marker(
        new_body if new_body is not None else issue.get("body")
    )
    update_issue(repo_owner, repo_name, issue["number"], body)
    print(f"Removed Discord messages for {locale} (#{issue['number']})")


def cleanup_stale_discord(
    repo_owner, repo_name, issues_dict, closed_issues, reported_locales, webhooks
):
    """
    Remove Discord messages that no longer apply:
      - any closed i18n issue (e.g. closed by a PR) still holding a marker
      - open issues whose locale no longer has missing keys
    """
    for locale, issue in closed_issues:
        release_discord_messages(repo_owner, repo_name, locale, issue, webhooks)
    for locale, issue in issues_dict.items():
        if locale not in reported_locales:
            release_discord_messages(repo_owner, repo_name, locale, issue, webhooks)


def process_markdown_files(output_directory, repo_owner, repo_name):
    """Process each markdown report and create or update the corresponding GitHub issue."""
    issues_dict, closed_issues = get_all_translation_issues(repo_owner, repo_name)
    webhooks = discord_i18n.load_webhooks()

    reported_locales = {
        f.split(".")[0]
        for f in os.listdir(output_directory)
        if f.endswith("_missing_keys.md")
    }
    cleanup_stale_discord(
        repo_owner, repo_name, issues_dict, closed_issues, reported_locales, webhooks
    )

    for filename in os.listdir(output_directory):
        if filename.endswith("_missing_keys.md"):
            locale = filename.split(".")[0]
            with open(os.path.join(output_directory, filename), "r") as file:
                markdown_content = file.read()

            existing_issue = issues_dict.get(locale)
            webhook_url = discord_i18n.webhook_for(webhooks, locale)
            meta, stub_text = read_discord_inputs(output_directory, locale)

            if not (webhook_url and meta):
                if existing_issue:
                    update_issue(
                        repo_owner,
                        repo_name,
                        existing_issue["number"],
                        markdown_content,
                    )
                else:
                    create_issue(repo_owner, repo_name, locale, markdown_content)
                continue

            # Discord flow: need the issue URL and prior marker state.
            if existing_issue:
                old_state = discord_i18n.parse_marker(existing_issue.get("body"))
                issue_url = existing_issue["html_url"]
            else:
                old_state, issue_url = {}, None
                existing_issue = create_issue(
                    repo_owner, repo_name, locale, markdown_content
                )
                issue_url = existing_issue["html_url"]

            new_state, to_delete = discord_i18n.sync_locale(
                webhook_url, locale, meta, stub_text, issue_url, old_state
            )
            update_issue(
                repo_owner,
                repo_name,
                existing_issue["number"],
                discord_i18n.with_marker(markdown_content, new_state),
            )
            discord_i18n.delete_old(webhook_url, to_delete)


if __name__ == "__main__":
    args = parse_args()
    repo_owner, repo_name = get_repo()

    print("=" * 60)
    print("create_or_update_i18n_issues.py")
    print("=" * 60)
    print(f"  CWD:        {os.path.abspath(os.curdir)}")
    print(f"  output-dir: {os.path.abspath(args.output_dir)}")
    print(f"  repo:       {repo_owner}/{repo_name}")
    print()

    process_markdown_files(args.output_dir, repo_owner, repo_name)
