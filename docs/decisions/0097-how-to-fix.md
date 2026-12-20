# 0097 — "How to fix" on every alert, and disk space at a glance

Status: accepted
Date: 2026-12-20
Amends: 0091 (the steps for full disks were only on the Health page)

## Context
An alert about a full container said what was wrong but not what to do; the steps existed, on another page. The owner
asked for a button that works out the commands, for everything Rackward alerts about, and for a place to see disk space
early.

## Decision
- **One pure function per thing, in `web/src/fix.ts`:** `healthFix` (any health item) and `alertFix` (any alert, by its
  subject and kind). They use what the API already gives (health, devices, services, media); there is no new endpoint.
  `diskFix.ts` stays the part for full disks.
- **From the latest reading, not from the message.** An alert about something that is fine again says so and offers
  nothing to do.
- **Exact where it is known, honest where it isn't.** A Proxmox guest gets commands with its number. Where the cause can't
  be known, the steps say how to find it. What Radarr and Sonarr say about a stuck import is matched to its usual remedy.
- **Commands are shown, never run** (as in 0091). Names from outside are quoted for the shell.
- **Every alert kind has steps or is listed in `NOTHING_TO_FIX`;** a test goes through all of them. A new kind needs one.
- An incident shows its causes, not what they took down, and the same advice only once.
- **Disk space is a view of Health** (`#/health/space`): every guest disk, pool and storage, fullest first. It isn't a new
  page, because Health already has the data, the limits and the steps. From 70% on it says how to make room, before the
  warning at 85%.
- **Services has a Disk column:** the fullest disk inside the guest a service runs on, else the fullest pool or storage of
  its host. It links to the view above.

## Consequences
- The Alerts page reads health, devices and services (and media when an alert is about it) as well.
- An alert about a device that was removed on purpose still stays open; the steps say so.
