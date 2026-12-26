# 0133 — When a disk will be full

Status: accepted
Date: 2026-12-26
Amends: 0016 (health), 0091 (guest disk space)

## Context
Rackward warned at 85 % full. A backup storage that grows by 1.5 % a day passes that a week before it is full, and a pool of
100 TB that hardly grows sits above it for years. What people want to know is when, not how much.

## Decision
- **One fill level a day** for every pool, storage and filesystem (`storage_day`, the last reading of the day, UTC), kept as long as
  `retention.check_rollups`.
- **A straight line through the last 30 days** (`internal/forecast`), in bytes where the source gives them, so a disk that was made bigger
  moves the date and doesn't bend the line. It starts again after a clean-up (a drop of more than 10 %). One step that is most of the growth
  is one big copy and is taken out. Fewer than 7 days, hardly any growth, or more than two years away: nothing is said.
- **A warning** when the date is within `health.full_within` (30 days; 0 = never): the item turns to *needs a look* with "full in about 3 weeks",
  like any other health warning, so Home, the Map and alerts (*Also early*) have it without a new event kind. It is judged in `diff`, where the
  stored days are, and goes only when the date is 1.5 times as far away, so it doesn't come and go.
- **A head start from Proxmox**, which keeps a month of every storage itself: `rrddata`, once a day, at most 40 storages. Our own readings win.
  Proxmox Backup Server works out a date itself (`estimated-full-date`), which is shown as it is. Everything else starts counting on the first day.
- **Always "about"**, in days, weeks or months. The hint on the bar says what it rests on.

## Consequences
- It doesn't know plans: a full restore next week, or a retention job that will start deleting. A storage that fills up and is pruned every month
  can warn shortly before the pruning.
- After an update nothing shows for a week, except for Proxmox's storages. No forecast means no text, never "fine".
- Proxmox Backup Server's stores aren't health items, so their date colours the Backups page and sends no alert, as with their fill level.
- A status raised in `diff` was compared with the source's own word for *Since*, so a stalled VPN tunnel's *Since* started again at every read.
  It is now compared with the status that was stored.

## Rejected
- Fitting anything other than a line: with 30 points a curve says more than is known.
- Asking Proxmox for the history of every guest's disk: a call per guest, every day.
