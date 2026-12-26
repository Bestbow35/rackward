# 0138 — An icon for custom media apps

Status: accepted
Date: 2026-12-26
Amends: 0086 (an app wears its Home card's icon), 0134 (custom apps)

## Context
A media app takes its icon from the Home card at the same address. A bot has no address and no Home card, so it could only show the letters of its name. The first
user of custom apps asked whether the icon goes on the container the bot runs on.

## Decision
- **The app itself has the icon**, chosen in its form: a bundled one, or an uploaded image (the checks and the 512 KiB limit of Home's uploads). In `config.yaml`: `icon: discord`.
- **It comes before a Home card's**, because someone chose it. Other kinds don't have the field: they have a card.
- **Seven icons no recognised app has** are bundled for this (`icons.Extra`): Discord, Matrix, Python, Signal, Slack, Telegram, WhatsApp.
- **The image is in `media_icon`**, not with Home's (`home_icon`): restoring a saved version of Home replaces that table.
- One image serves both themes. An edit that doesn't speak of the icon keeps it; choosing another, or the letters, deletes the image.

## Consequences
- Migration 00069: `media_source.icon`, `media_icon`.
