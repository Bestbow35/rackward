# 0056 — M28: `/metrics` and Home Assistant
Status: accepted
Date: 2026-12-04
Builds on: 0050 (the rules for M27–M31), 0055 (tokens and the summary), 0022 (its *Later* list)
Amends: 0050 / the M28 checklist in two places (below): alerts are by state, not severity; the summary gains `power`

## Context
M27 gave dashboards a way in. M28 adds the two integrations 0050 promised on top of it: Prometheus (`/metrics`) and Home
Assistant. 0050's rules hold: tokens only read, no secret comes through, current state only, bounded series, stdlib first.

## Decision
**`GET /metrics` is the Prometheus text format (0.0.4), written by hand** (`internal/metrics`, about 150 lines): gauges only,
families in name order, `# HELP` and `# TYPE` before the samples, label values escaped, each series once (a repeat is
dropped, counted and logged as a warning, never written twice). `client_golang` would add a dependency tree for something
this small, and its registry model (long-lived collectors) is the opposite of how this works: every scrape is built fresh
from the store, so a deleted device is gone from the next scrape and nothing is cached or left behind. `metrics.Lint` reads
the text the way a scraper would and the tests hold the output to it. No dependency was added (`docs/dependencies.md` is
unchanged).

**Who may read it.** `/metrics` is outside `/api`, so the auth middleware now guards it the same way: a Bearer token whose
scope is `metrics` (`tokenRoutes` has `GET /metrics` → `metrics`), or a person signed in (so the page can be opened in a
browser), or, with `metrics.public: true`, anyone. Everything M27 decided holds: `read` tokens get 403 here and `metrics`
tokens get 403 everywhere else; only GET (HEAD and OPTIONS are 403 for a token); a token in the address is a 400; a bad
token is a 401 and counts towards the token limiter; with `public` a *wrong* token is still a 401 (a Bearer header is only
ever a token request). `metrics.public` opens `/metrics` and nothing else, and not under an unknown `server.auth` (which
locks everything). With `server.auth: none` nothing is asked for, here as everywhere. It is off by default, set in
`config.yaml` or `RACKWARD_METRICS_PUBLIC`, and `check-config` warns when on: for a Prometheus on the LAN that can't send a
header. The 401 for `/metrics` says what to send.

**What it exposes** (full table in `docs/integrations.md`; one series per thing, so about 180 for the demo lab and capped at
250 by a test): `rackward_device_up`, `rackward_service_up` + `_check_latency_seconds`, `rackward_link_up` +
`_speed_bits_per_second`, `rackward_alerts_open{state}`, UPS (`on_battery`, charge, load, runtime), `rackward_device_power_watts`
and `rackward_lab_power_watts`, `rackward_health_status` (disks, pools, storage: 0 ok, 1 warning, 2 degraded) with
`_storage_used_ratio`, `rackward_backup_ok` + `_age_seconds`, `rackward_certificate_expiry_timestamp_seconds`,
`rackward_updates_available` / `_vulnerable`, and Rackward itself: `rackward_build_info`, `rackward_collector_up` +
duration + last run per source, `rackward_cycle_last_timestamp_seconds`, `rackward_cycle_duration_seconds`,
`rackward_check_loop_duration_seconds` + last round time. They are built from the same functions as the pages and the
summary (`buildBackups`, `buildPower`, `buildUpdates`, `ix.link`), so the three agree.

**Where something is not known, there is no sample.** A device or service whose state is unknown, a paused or switched-off
check, a disk with no verdict, a source that hasn't been read yet: no series, so `== 0` never fires for "don't know" and a
missing series is visible (`absent()`). Clients (phones, laptops) are not devices here, as in the summary. Estimated watts
(a UPS's load times its rated power) are left out of `rackward_device_power_watts`; the lab total includes them as the Power page does.

**A stopped service reads 0 when the Services page shows it down**, after three failed checks in a row (the check's interval
plus two retries: under two minutes with the defaults), not on the first miss. Until then it still reads 1. Exposing the
first failure would make `rackward_service_up` disagree with the page, the summary and the alert, and make every blip flap.
This reads M28's *Done when* ("within one check interval") as "within the interval the check loop already uses".

**Loop timings are in memory.** The scheduler's `Cycle` already carried `Took`; `Round` got `Took` (wall clock, real time).
`serve` hands both to an `api.LoopStats` from the loops' `Done` callbacks. They are reported since the process started, so
right after a restart those two series are absent until the first cycle or round rather than 0. The *last cycle time* comes
from the stored runs (it survives a restart) and each source's duration and result from the same.

**Deviation: `rackward_alerts_open` is by `state`, not `severity`.** The checklist said `{severity}`; incidents have no
severity (0055). The series has `state="open"` and `state="recovering"` (both always present when alerts exist); their sum is
the Alerts page's count.

**Home Assistant is a `rest:` configuration on `GET /api/summary`**, no integration to install (the HACS integration stays on
*Later*). Three sensors (devices down, services down, alerts open) and two binary sensors: *lab healthy* (nothing down, no open
incident, every source answered) and *UPS on battery*. The latter needed a number the summary didn't have, so **the summary
gains `power: {ups, on_battery}`** (fields are only ever added: `v` stays 1). The snippet is in the Settings page with the
address filled in and in `docs/integrations.md`; a test parses it, checks every field it reads exists in the summary and that
the page and the document say the same. The Prometheus scrape job, the alert rules and the Grafana dashboard
(`docs/grafana-rackward.json`, importable, one Prometheus input) get the same treatment: they parse, and every series they
name is one `/metrics` writes (and every series it writes is in the docs).

## Consequences
- A leaked `metrics` token shows the lab's device, service, link, collector and certificate names and states, and nothing
  else; no stored secret is on any series (`TestNoSecretsThroughTokens` now reads `/metrics` too, with a token holding every
  scope). Source names appear as `collector` labels, as they already do on the Sources page behind `read`'s `/api/collectors`.
- A scrape costs what the pages cost (a state load and a few reads, no caching). At 30–60 s that is nothing; a scrape under
  a second apart would repeat the work. If it ever matters, a few seconds of caching goes in `metricsPage`.
- Metric names are now public API: renaming one breaks people's dashboards, so a rename is a new name with the old one kept
  for a release. The docs test makes adding one without documenting it fail.
- `internal/metrics` is gauges only: a counter or histogram needs history that Rackward doesn't keep (principle 6).
- Not done: a push gateway or remote-write, per-version series (updates are totals), per-port interface series, and an
  OpenMetrics content type.
