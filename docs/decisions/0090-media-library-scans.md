# 0090 — Library scans on the Media page

Date: 2026-12-19
Status: accepted
Amends: 0046 (the comparison), 0089

## Context

While a media server scans a large library for the first time, hundreds of titles look missing. Nothing on the page said
a scan was running: they were just listed as "Downloaded, but not in Jellyfin".

## Decision

- Each round reads whether the server is scanning, how far it is, and when and how the last scan ended.
- **Emby, Jellyfin:** `/ScheduledTasks`, the task with the key `RefreshLibrary`; the other tasks are dropped at fetch time.
  A library scanned on its own shows in the list of libraries (`RefreshStatus`, `RefreshProgress`). No such page (404): no
  scan status, no warning.
- **Plex:** `refreshing` and `scannedAt` of each library, in a list that was already read. It doesn't say how far.
- **Shown** on the server's card while nothing plays, in its details, and above the comparison, which says that titles
  the scan hasn't reached are listed as missing.
- A failed scan is said in the details only. It is no problem of the app's and raises no event.

## Not done, and why

- **A history of what was added and removed,** and an alert when many titles vanish at once: its own feature. It needs a
  table and rules for rescans and renamed titles.
- **Starting a scan:** the Media page only reads.
