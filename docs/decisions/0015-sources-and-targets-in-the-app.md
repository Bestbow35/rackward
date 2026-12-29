# 0015 — Sources and alert targets set up in the app
Status: accepted
Date: 2026-11-22
Amends: 0014 (extends in-app setup beyond the media stack), 0013 (targets may come from the app), plan §11
screen 7 (built: the Sources page), plan §14 "secrets from env vars or config.yaml" (same exception as 0014)

## Context
After in-app media setup (0014) the owner asked for "the same in-app credential adding for what was already
built". The plan already lists a Collectors screen, "connection status and setup for each source" (§11),
which was never built. Asked about scope, the owner chose **collectors + alert targets**: alert rules stay in
`config.yaml` (0013).

## Decision
- **Sources page** (`#/sources`): every collector with its last run (counts or the error). Add a UniFi,
  Proxmox, MikroTik RouterOS or SwitchOS source from a form built from its kind's spec (fields, help, which
  are secret), **Test** (one real collection: counts, warnings, or the error; nothing saved; since 2026-12-29 it also fills in the device's own name, when the source reads one device and nobody typed a name), Save, Edit, Turn
  off, Remove. Kinds without a collector yet (TrueNAS M7, SNMP M8) are offered once they exist.
  `config.yaml` sources stay supported, listed read-only; an app source can't take a config source's name.
- **Same code path as config:** a source's fields become a config holding that one entry
  (`config.OneCollector`: the config's defaults and validation, field-level problems) and the kind's
  registered factory builds it (`collector.BuildOne`). Collectors need no change.
- **No `${ENV}` expansion for app values.** Values typed in the app are used as typed. Otherwise an admin
  could type `${RACKWARD_…}` into a field and have Rackward send another secret to the address of their
  choice.
- **Secrets** (UniFi password / API key, RouterOS and SwitchOS passwords, Proxmox token secret) are sealed per
  field with `internal/secret` (0014's key; context `source:<name>:<field>`), write-only: the API returns which
  are set, never their values. Editing without a value keeps it; `""` clears it. Stored in `source`
  (migration 00009) with the non-secret fields as JSON.
- **No restart:** the scheduler asks the catalog for its collectors every cycle (`Scheduler.Sources`) and a
  change triggers a cycle. Config collectors are built once; app ones are rebuilt only when their settings
  change. Removing a source: what only it reported is marked gone after the usual two cycles (0008).
- **Alert targets in the app:** Alerts → Targets → Add (name + shoutrrr URL), **Send test** before saving,
  Replace URL, Remove. The URL (it carries the token) is sealed (`alert_target`, context `target:<name>`) and
  never shown again; only its service (ntfy, telegram…) is. Rules in `config.yaml` name targets; a rule
  naming a target not in `alerts.targets` is now a **warning** at startup (it may be added in the app),
  and a send to a target that exists nowhere fails visibly in the alert history.
- `/api/collectors` lists the live catalog (so the map check sees app sources). `rackward cycle` uses the
  catalog too; `probe` and `links` (gate tooling) stay config-only.

## Verified (2026-11-22)
A fresh install, an empty database, a config with no sources and no targets, started **without** the lab's
secrets in its environment: UniFi, Proxmox and SwitchOS added through the API (test → save), each save ran a
cycle at once, and the resulting map passed the M1 gate (`make map-check`: 25 links, 23 guests, 0 duplicates)
and `make ports-check`. A target added in the app received a test message. No password, token or target URL
in clear in the database, its WAL, or the log.

## Consequences
- Back up `secret.key` with the database (0014): without it, app-saved credentials must be entered again.
- Anyone logged in can add a source pointing anywhere and Rackward will send that source's credentials there:
  admin-only by design (one admin login, 0009), cross-origin writes refused.
