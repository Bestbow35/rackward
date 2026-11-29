# 0016 — M7 health: read with the cycle, graded centrally; TrueNAS over JSON-RPC
Status: accepted
Date: 2026-11-22

## Context
Plan §12 M7: Proxmox disks, SMART, wearout, storage usage, backup results; TrueNAS pools, disks,
scrub/resilver; health badges; `health_degraded` events. Plan §7 says "health 15 min" and §5 puts
`Health` in the collector `Snapshot`. Decision 0005 settled JSON-RPC over WebSocket for TrueNAS and
named `github.com/coder/websocket` as a candidate client and "one persistent connection per host".
Found against the lab (PVE 9.2.21, TrueNAS 25.10.3):
- Proxmox `/nodes/<n>/storage` takes up to **19 s** (it asks every storage for its status; an iSCSI
  target here is slow), `/disks/list` ~5 s (it runs smartctl per disk). In series with the inventory
  that breaks the 45 s `collector_timeout`.
- zpool's scan line (`… on Sun Nov  8 00:25:15 2026`) is in the **node's local time**.
- vzdump tasks don't name the backup job that started them (`id` is empty for scheduled runs).
- TrueNAS 25.10 has **no SMART methods** any more (`smart.*` is gone from `core.get_methods`).
- `github.com/gorilla/websocket` v1.5.3 is **already compiled into the binary** (shoutrrr's MQTT service).

## Decision
**Path.** Health travels with the collection cycle, not a separate loop: the scheduler marks a
collector "health due" (`collector.WithHealth`) when its last health read is `schedule.health` old
(30 s slack for start jitter); `rackward cycle` and `probe` always read it. A collector lists the
devices whose health it read (`Snapshot.HealthRead`); correlate carries items to device IDs; diff
replaces a device+source's items only on a fresh read and keeps them otherwise (a failed collector or
a cycle that isn't due changes nothing). Stored in the plan's `health` table (+ `since`, `read_at`,
migration 00010). This reuses identity, storage, events and SSE unchanged.

**Grading.** Statuses `ok | warning | degraded | unknown`. Collectors report the source's verdict
(pool/vdev state, SMART, storage active, last backup run) plus facts (used %, endurance left,
temperature, last scrub, last good backup); `internal/health.Grade` applies the `health:` thresholds
(storage 85/95 %, endurance ≤ 10 %, scrub 35 d, backup 8 d) and only ever raises a status.

**Events.** → degraded: `health_degraded` (alert problem kind; recovery = no longer degraded);
ok/unknown → warning: `health_warning` (notice kind); better again: `health_ok` (recovery kind). A new
item that's already bad raises its event; unknown never does. Subject `health:<device>/<kind>/<name>`;
in the alert graph it depends on its device (suppressed when the device is down) and groups under it
(a pool and its failing disk are one incident).

**Proxmox.** Health calls run **concurrently** with the guest reads, under a deadline 3 s before the
collector's own, with a 40 s per-call limit (inventory calls keep 15 s). If health runs late, only health
is missing that round (a warning), never the inventory. Scrub times are parsed in the node's timezone
(`/nodes/<n>/time`). Backups: **one item per node (`vzdump`)** graded by the newest finished run; the
jobs and the count of guests in no job are detail. Disks are named `sdX` (display-friendly; a reboot
that reorders them drops and adds items, quietly).

**TrueNAS** (amends 0005). `gorilla/websocket` instead of `coder/websocket`: no new module, and it
does what's needed (dial with our TLS config, deadlines). **One connection per collection** (dial,
login, reads, close) instead of a persistent one: a 5-min cycle makes the reconnect cost irrelevant and
there's no state to keep healthy. Only allow-listed read methods are sent (`rpc.go`); `auth.me` is
checked once per collector and warns about non-read roles. The API version is pinned to the newest one
the parser was checked against that the server lists (else the newest listed, with a warning).
`api: rest` is a config error (25.04+ refuses API keys over REST; older releases are out of scope).
Disk health = its vdev state in its pool + error counters + TrueNAS's SMART*/DiskTemperature alerts.
The collector also reports the NAS itself (hostname, model, serial, NICs with permanent MACs, bond,
VLANs, addresses), so it merges with the UniFi/SwitchOS view by MAC; the NAS now shows under its own
hostname. The answer key got that hostname (it lists names "as the sources report them"); the M1 gate
still passes live and in CI with TrueNAS added.

## Consequences
- `schedule.health` is effectively rounded up to a whole number of collector cycles (15 min with 5-min
  cycles = every third cycle). A shorter health interval than the cycle has no effect.
- A health item disappearing from a fresh read (a pulled disk on Proxmox) is dropped without an event;
  the pool it belonged to reports the loss. Revisit if a standalone disk ever needs "gone" alerts.
- Thresholds are global, not per storage. Per-item overrides can come later if someone needs them.
- With several vzdump jobs on one node, their runs are graded together.
