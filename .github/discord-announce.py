#!/usr/bin/env python3
"""Post a release to the Rackward Discord server (the release workflow, after the release is published).

    discord-announce.py VERSION NOTES_FILE [--print]

NOTES_FILE is the release's CHANGELOG.md section. It is sent as one message: the version, the notes (a long one is cut at
a whole item and points to the release page) and how to update. DISCORD_WEBHOOK_URL, a webhook of the announcements
channel, comes from the environment (a repository secret); DISCORD_ROLE_ID, if set, is the role that gets a ping.
--print shows the message instead of sending. Standard library only.
"""

import json
import os
import re
import sys
import time
import urllib.error
import urllib.request

REPO = "https://github.com/Bestbow35/rackward"
LIMIT = 3700  # Discord allows 4096 characters in an embed's description; room for the tail


def items(notes: str) -> list[str]:
    """The section's paragraphs and list items, each joined into one line (the file wraps them at 120)."""
    blocks: list[str] = []
    for line in notes.splitlines():
        s = line.strip()
        if not s:
            blocks.append("")
        elif re.match(r"[-*] ", s) or not blocks or blocks[-1] == "" or s.startswith("#") or blocks[-1].startswith("#"):
            blocks.append(s)
        else:
            blocks[-1] += " " + s
    out = []
    for b in filter(None, blocks):
        # Discord reads Markdown itself, but knows no links to files of the repository.
        b = re.sub(r"\]\((?!https?://)([^)\s]+)\)", lambda m: f"]({REPO}/blob/main/{m[1]})", b)
        out.append(f"**{b.lstrip('#').strip()}**" if b.startswith("#") else "- " + b[2:] if re.match(r"[-*] ", b) else b)
    return out


def message(version: str, notes: str, role: str) -> dict:
    page = f"{REPO}/releases/tag/{version}"
    body, size = [], 0
    for it in items(notes):
        if size + len(it) + 1 > LIMIT:
            body.append(f"… and more in the [release notes]({page}).")
            break
        body.append(it)
        size += len(it) + 1
    install = f"curl -fsSL {REPO}/releases/latest/download/install.sh | bash"
    body.append(f"\n**Update:** on the machine it's installed on, as root:\n```sh\n{install}\n```")
    return {
        "content": f"<@&{role}> Rackward {version} is out" if role else f"Rackward {version} is out",
        "embeds": [{"title": f"Rackward {version}", "url": page, "description": "\n".join(body), "color": 0x3B82F6}],
        "allowed_mentions": {"parse": [], "roles": [role] if role else []},
    }


def send(msg: dict) -> None:
    url = os.environ.get("DISCORD_WEBHOOK_URL", "").strip()
    if not url:
        print("::notice::DISCORD_WEBHOOK_URL isn't set: the release isn't announced on Discord")
        return
    if not re.fullmatch(r"https://discord\.com/api/webhooks/\d+/[\w-]+", url):
        sys.exit("DISCORD_WEBHOOK_URL isn't a Discord webhook address")
    headers = {"Content-Type": "application/json", "User-Agent": f"DiscordBot ({REPO}, 1.0)"}
    for _ in range(3):
        try:
            with urllib.request.urlopen(urllib.request.Request(url + "?wait=true", json.dumps(msg).encode(), headers), timeout=30):
                print("announced on Discord")
                return
        except urllib.error.HTTPError as e:  # Discord says why in the body; never print the URL, it holds the token
            try:
                body = json.load(e)
            except ValueError:
                body = {}
            if e.code == 429:  # too fast: it says how long to wait
                time.sleep(min(float(body.get("retry_after") or 5), 60))
                continue
            sys.exit(f"Discord refused the message: {e.code} {body.get('message', '')}")
        except urllib.error.URLError as e:
            sys.exit(f"Discord couldn't be reached: {e.reason}")
    sys.exit("Discord kept asking to wait")


def main() -> None:
    args = [a for a in sys.argv[1:] if a != "--print"]
    if len(args) != 2:
        sys.exit(__doc__)
    role = os.environ.get("DISCORD_ROLE_ID", "").strip()
    if role and not role.isdigit():
        sys.exit("DISCORD_ROLE_ID isn't a role's number")
    with open(args[1], encoding="utf-8") as f:
        msg = message(args[0], f.read(), role)
    print(json.dumps(msg, indent=2, ensure_ascii=False)) if "--print" in sys.argv else send(msg)


if __name__ == "__main__":
    main()
