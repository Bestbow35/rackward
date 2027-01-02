#!/usr/bin/env python3
"""Post a release to the Rackward Telegram chat (the release workflow, after the release is published).

    telegram-announce.py VERSION NOTES_FILE [--print]

NOTES_FILE is the release's CHANGELOG.md section. It is sent as one short message: the version, the headline (the bold
words) of the first few items, and a link to the full notes, which also say how to update. So the most important items
go first in the section. A security item is always sent, and whole: it can ask the reader to do something. TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID come from the environment (repository secrets);
TELEGRAM_THREAD_ID, if set, posts to that topic of a group with topics. --print shows the message instead of sending.
Standard library only.
"""

import html
import json
import os
import re
import sys
import urllib.error
import urllib.parse
import urllib.request

REPO = "https://github.com/Bestbow35/rackward"
SHOWN = 6  # headlines; the rest are counted


def inline(text: str) -> str:
    """One line of Markdown as Telegram HTML."""
    text = re.sub(r"\\([\\`*_<>\[\]()#|])", r"\1", text)  # Markdown escapes, as in *\<access point\>*
    # Code spans are set aside first (nothing inside them is formatting) and put back last, so **`x` y** works.
    codes: list[str] = []

    def keep(m: re.Match) -> str:
        codes.append("<code>" + html.escape(m[1], quote=False) + "</code>")
        return f"\x00{len(codes) - 1}\x00"

    p = html.escape(re.sub(r"`([^`]+)`", keep, text), quote=False)
    p = re.sub(r"\[([^\]]+)\]\(([^)\s]+)\)", lambda m: f'<a href="{html.escape(m[2])}">{m[1]}</a>', p)
    p = re.sub(r"\*\*(.+?)\*\*", r"<b>\1</b>", p)
    p = re.sub(r"(?<![\w*])\*(?!\s)(.+?)(?<!\s)\*(?![\w*])", r"<i>\1</i>", p)
    return re.sub(r"\x00(\d+)\x00", lambda m: codes[int(m[1])], p)


def items(notes: str) -> list[str]:
    """The section's paragraphs and list items, each joined into one line (the file wraps them at 120)."""
    blocks: list[str] = []
    for line in notes.splitlines():
        s = line.strip()
        if not s:
            blocks.append("")
        elif re.match(r"[-*] ", s) or not blocks or blocks[-1] == "" or s.startswith("#"):
            blocks.append(s)
        else:
            blocks[-1] += " " + s
    out = []
    for b in blocks:
        if not b:
            continue
        if b.startswith("#"):
            out.append("<b>" + inline(b.lstrip("#").strip()) + "</b>")
        elif re.match(r"[-*] ", b):
            out.append("• " + inline(b[2:]))
        else:
            out.append(inline(b))
    return out


def headline(item: str) -> str:
    """An item's bold words, or its first sentence when it has none."""
    m = re.match(r"• <b>(.+?)</b>", item)
    return "• " + re.sub(r"[.,:;]$", "", m[1]) if m else re.split(r"(?<=\.) ", item, maxsplit=1)[0]


def message(version: str, notes: str) -> str:
    page = f"{REPO}/releases/tag/{version}"
    found = items(notes)
    points = [it for it in found if it.startswith("• ")] or found
    security = [it for it in points if it.startswith("• <b>Security")]
    others = [it for it in points if it not in security]
    lines = [headline(it) for it in others[:SHOWN]]
    if len(others) > SHOWN:
        lines.append(f"… and {len(others) - SHOWN} more")
    return "\n\n".join(
        [f"<b>Rackward {html.escape(version)} is out</b>"]
        + security
        + ["\n".join(lines)] * bool(lines)
        + [f'<a href="{page}">Everything that\'s new, and how to update</a>']
    )


def send(text: str) -> None:
    token, chat = os.environ.get("TELEGRAM_BOT_TOKEN", ""), os.environ.get("TELEGRAM_CHAT_ID", "")
    if not token or not chat:
        print("::notice::TELEGRAM_BOT_TOKEN or TELEGRAM_CHAT_ID isn't set: the release isn't announced on Telegram")
        return
    form = {"chat_id": chat, "text": text, "parse_mode": "HTML", "link_preview_options": json.dumps({"is_disabled": True})}
    if os.environ.get("TELEGRAM_THREAD_ID"):
        form["message_thread_id"] = os.environ["TELEGRAM_THREAD_ID"]
    for _ in range(2):
        req = urllib.request.Request(f"https://api.telegram.org/bot{token}/sendMessage", data=urllib.parse.urlencode(form).encode())
        try:
            with urllib.request.urlopen(req, timeout=30) as r:
                if not json.load(r).get("ok"):
                    sys.exit("Telegram didn't accept the message")
            print("announced on Telegram")
            return
        except urllib.error.HTTPError as e:  # Telegram says why in the body; never print the URL, it holds the token
            body = json.load(e)
            moved = (body.get("parameters") or {}).get("migrate_to_chat_id")
            if moved and form["chat_id"] != str(moved):
                # A group that became a supergroup has a new ID: post there, and say to update the secret.
                print(f"::warning::The Telegram group has a new chat ID: set the TELEGRAM_CHAT_ID secret to {moved}")
                form["chat_id"] = str(moved)
                continue
            sys.exit(f"Telegram refused the message: {e.code} {body.get('description', '')}")
        except urllib.error.URLError as e:
            sys.exit(f"Telegram couldn't be reached: {e.reason}")


def main() -> None:
    args = [a for a in sys.argv[1:] if a != "--print"]
    if len(args) != 2:
        sys.exit(__doc__)
    with open(args[1], encoding="utf-8") as f:
        text = message(args[0], f.read())
    print(text) if "--print" in sys.argv else send(text)


if __name__ == "__main__":
    main()
