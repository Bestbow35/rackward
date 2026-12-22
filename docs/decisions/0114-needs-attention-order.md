# 0114 — Needs attention: the most important first, and what a card may leave out

Status: accepted
Date: 2026-12-21
Amends: 0101 (problems on cards, the "needs attention" widget)

## Context
0101 sorted problems by level only. Media apps and stuck requests can fill the card's five rows, and a disk at 89 % is a warning
like they are, so it could end up under "and 9 more".

## Decision
- **Every problem has a category** (`internal/home/live.go`): `down`, `storage`, `hardware`, `network`, `backup`, `source`, `other`,
  `app_message`, `stalled`. Certificates count as network; a container failing its own health check counts as down.
- **Order:** down, storage and hardware; then network, backups and sources; then other; then app messages; then stalled. Within a step
  a problem comes before a warning, then the order above. An app's error therefore ranks below a disk's warning.
- **An open alert goes by its root causes**, the most important of them: a grouped alert ("nas-01: 10 requests stuck") carries its
  device's key and would otherwise read as a device that is down.
- **Two settings on the card**, *Stalled downloads* (`stalled`) and *App messages* (`app_messages`), both on by default, so cards made
  before list the same problems. They work in Home as YAML like any widget setting. "and N more" counts only what the card shows, and
  a card with nothing left to list says how many it hides.
- **They change that card only.** The list behind "N need attention", the problems on an app's own card, the Media page and alert rules
  stay complete.
- **A problem's text is one line**, the whole of it on hover. On a touch screen its line opens the page that says more.

## Not done, and why
- **Settings for the other categories:** those are what the card is for.
- **A stuck request with an open alert is listed twice**, by Media and by the alert, as before. Both are stalled.
