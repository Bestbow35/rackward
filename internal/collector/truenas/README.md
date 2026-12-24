# collector/truenas — M7
See ../README.md for the contract, docs/setup-guide.md §6 for access setup and decisions 0005 / 0016.
TrueNAS 25.04+ over JSON-RPC 2.0 on a WebSocket (`wss://host/api/<version>`), API key of a Read-only
Administrator. One connection per collection: dial → `auth.login_with_api_key` → reads → close.
Fixtures: `testdata/truenas/25.10/` (TrueNAS 25.10.3, API v25.10.2).

| Call | Raw file | Gives | When |
|---|---|---|---|
| `GET /api/versions` (HTTP, anonymous) | `api/versions.json` | API versions served → the one pinned (the newest known; if a required read is refused on it, the newest served: 25.10.8 breaks `interface.query` on v25.10.0–.3) | every run |
| `auth.me` | — | warn if the key's user has non-read roles | once per collector |
| `system.info` | `system.info.json` | hostname, vendor, model, serial, version | every run |
| `interface.query` | `interface.query.json` | NICs (permanent MAC), bond members, VLANs, link/speed, addresses | every run |
| `app.query` | `app.query.json` | apps as guests (`app`): state, published TCP ports, crashed containers; version and offered update | every run (updates: health due) |
| `docker.network.query` (names) | `_apps_none.txt` | `GuestsComplete`: the app service runs, so "no apps" is true (decision 0124) | only when `app.query` is empty |
| `pool.query`, `boot.get_state` | `pool.query.json`, `boot.get_state.json` | pool state, usage, scan (scrub/resilver), vdev tree with disk states + error counters | health due |
| `disk.query`, `disk.temperatures` | `disk.query.json`, `disk.temperatures.json` | disks (model, serial, size), °C | health due |
| `pool.dataset.query` | `pool.dataset.query.json` | datasets: names (backups), mount point and used / available / referenced / snapshot bytes (`StorageArea`, decision 0046) | health due |
| `alert.list` | `alert.list.json` | SMART* / DiskTemperature* alerts (others are dropped on decoding) | health due |

## Notes
- `rpc.go` sends only allow-listed read methods; anything else returns `ErrNotRead` before it's sent.
- A bond has no MAC of its own here; its members carry their **permanent** MAC (a member's current
  MAC is the bond's). Correlation reaches the bond through its members, like Proxmox.
- No SMART API in 25.10: a disk's status is its vdev state in its pool, its error counters and alerts.
- Parse is pure; the management IP is the configured URL's host when it's an IP (not in replays).

## Backups (M18, decision 0033)
Read with health, all or nothing (a part missing would show datasets as unprotected that aren't): `replication.query`,
`cloudsync.query`, `rsynctask.query`, `pool.snapshottask.query`, plus the dataset names (`pool.dataset.query`, read
on its own) →
`replication.query.json` … `pool.dataset.query.json`. One `BackupInfo`: every task as a job; protect = each pool's
direct children (the pool itself if it has none; never `.system` / `ix-*` / the boot pool); covered by an enabled push
replication, cloud sync or rsync (pulls copy another system's data here), local only with an enabled snapshot task
(recursive for children); one copy per covered dataset per covering job. Fixtures: `testdata/truenas/25.10` (the
lab: snapshot tasks only), `testdata/truenas/synthetic-backups` (replication, cloud sync, a failure).

## Dataset sizes (decision 0046)
Every filesystem with a `used` property, except the boot pool and TrueNAS's own datasets, is a `StorageArea`.
`Snapshots` adds up the children's (their space is in `used`); `Own` = `referenced`, what a mount of it shows.
Fixture: `testdata/truenas/synthetic-storage` (hand-written; the lab recording has names only).

A pool's `UsedPct` and `usable` / `used` / `available` come from its root dataset (`usablePools`, decision 0123), as on TrueNAS's Storage
page; the raw `size` / `allocated` / `free` of `pool.query` count parity and leave out reservations. The boot pool has only those.

## Apps (plan §3: "pools, disks, NICs, apps")
`app.query` with `retrieve_config: false`: configurations hold passwords and are never asked for; the wire type
decodes no environment, volumes, images or networks, and portal host names are replaced on decoding. A failed or
unreadable answer is a warning, never a failed collection. Guest = app name; `RUNNING` up, `STOPPED` / `CRASHED`
down, `DEPLOYING` / `STOPPING` unknown. Services: published TCP ports that aren't loopback-only, plus portal ports
at the NAS's own (or a wildcard) address, which is all a host-network app has. Health `container` item per running
or crashed app. Version = the catalog version (`version` / `latest_version`), reported only along with a
successful `update.status` (reports are kept per source); `image_updates_available` → "(newer image)". No
`Image` is set: TrueNAS decides what's newer, not a registry lookup. Fixture: `testdata/truenas/synthetic-apps`
(hand-written from the 25.10 API reference; no app read live yet).

## Updates (M19, decision 0034)
`update.status` (with health, on the read allow-list): the NAS's own last update check. `NORMAL` → an `UpdateInfo`
(TrueNAS, the running version, `new_version` and its release notes' first paragraph); any other code → a warning and
no report (the last one stays). Fixture: the lab's answer (25.10.3 → 25.10.8), release notes cut short.
