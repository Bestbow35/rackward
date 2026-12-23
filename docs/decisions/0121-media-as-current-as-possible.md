# 0121 — The Media page is as current as it can be

Date: 2026-12-22
Status: accepted
Amends: 0012 (the media loop), 0088 (FileFlows' counts)

## Context

The Media page said "FileFlows: 1 processing" while FileFlows itself showed 0 runners. The number wasn't old: FileFlows'
Fenrus endpoint kept answering `Processing: 1`, probably for a file whose run never ended properly, and FileFlows' own page
doesn't count it. Also, the apps were read once a minute whether or not anyone was looking, and "read just now" was only
worked out when new data came, so it would have stayed there if reading had stopped.

## Decision

- **FileFlows' own page goes first.** Rackward already fetched it for the version. The four figures above its file list
  (running, upcoming, finished, failed) are found by their icons, so in any language, and used only when all four are
  there. Otherwise the Fenrus endpoint counts, as before. The endpoint still gives the space saved. Without a token the
  counts are now there too. Home's FileFlows card does the same when it reads the endpoint.
- **Someone looking makes it faster.** The page asks with `GET /api/media?watch=1` while its tab is visible, and again after
  every round. While that goes on, rounds come every 15 seconds, or five times as long as a round takes for slow apps, and
  never later than `media.interval`. When nobody has asked for a while, the interval applies again. Opening the page, or
  coming back to its tab, reads at once when the last round is older than that.
- **Early rounds don't count failures.** An app is down after two *regular* rounds without an answer, so looking at the page
  doesn't bring an alert any sooner. An app that answers again is up at once.
- **The age counts on by itself**, and after three missed rounds (at least two minutes) says since when nothing was read.
- Torrents that are still getting their details have a figure of their own; they were in none.

## Consequences

- What the libraries hold is still read every 15 minutes (a setting), and NAS sizes with each scan.
- FileFlows can change its page. Then the endpoint's counts are back, wrong or not, until the reader is updated.
