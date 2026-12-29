# 0177 — A new release shows by itself, and several behind says so
Status: accepted (owner, 2026-12-29)
Date: 2026-12-29
Amends: 0047 (once a day), 0164 (what the Update button asks)

## Context
Releases come often for now, sometimes two in a day. The check ran once a day, and an open page only asked its own
server again every 10 minutes: *Check now* found a release and sent the message, while no page showed the button.
Someone a few releases behind wasn't told that there were several, or which one an update installs.

## Decision
- **Hourly.** Rackward's own release check runs every hour, a failed one too. `updates.interval` stays for the other
  lookups. It runs first in a round, is saved and announced at once: the rest of a round can take minutes.
- **Pages hear of it.** The live stream's `updates` message makes every page read `/api/about` again; pages without
  the stream ask every 2 minutes while visible, and About when it opens. When another version answers, the page
  loads its build, stream or not.
- **What is newest is looked up when *Update* is pressed** (`POST /api/about/check`, not twice in a minute). If GitHub
  doesn't answer, the known release is offered.
- **Several behind:** when the newest release is newer than what runs, the list of releases is read too, and the ones
  between are kept with it. The question before the update lists them and says it goes straight to the newest; the
  banner and the message to the alert targets give the number. The newest stays GitHub's *latest*, so a release can
  still be held back there. What runs is compared here and never sent.
- *Hide until the next release* still hides the banner for that release.

## Consequences
- Up to 24 requests a day instead of one, twice as many while an update waits. GitHub allows 60 an hour per address.
- People who hear of every release get more messages: one per release, no longer at most one a day.
- Of more than 50 releases, only the newest 50 are counted.
