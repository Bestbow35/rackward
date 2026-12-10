# 0068 — Monitoring and infrastructure widgets as built, and the internet switch (M34)
Status: accepted
Date: 2026-12-09
Amends: 0065 (internet widgets), 0067 (JDownloader now waits on the switch described here)

## Context
M34 ports the last 55 Homepage widgets (decision 0065): monitoring, backups, networking, UPS, 3D printing, energy
and home automation. Three of them (NextDNS, Tailscale, UptimeRobot) only talk to a public service. Several read
through requests a path-only allow-list can't tell from a write, or don't speak HTTP at all.

## Decision
- **Widgets that call internet services is a switch, off by default.** It's a UI setting
  (`home_internet_widgets`) on *Settings → Home*:
  - While it's off, an internet widget (`Def.Internet`) can't be added, tested or read, and `widget-defs` doesn't
    offer it, so no widget request leaves the LAN. The one exception is a widget that borrows a source that already
    calls the service (Cloudflare tunnels).
  - Each internet Def names the hosts it calls (`Def.Calls`, checked by `TestCatalogIsSound`). The setting lists
    them, and so does `check-config` (`internet_widgets on|off`, `internet_widget_calls …`, read from the database
    without changing it).
  - It's a UI setting, not `config.yaml`, because widgets are set up in the UI. Turning it off stops reads at once,
    and widgets already added stay stored, showing the switch's error.
- **Reads the guard can check:**
  - `AllowForm` ("METHOD /path?query field…"): UrBackup names the action in the query, and the body may only carry
    the listed fields (session, login hash).
  - OpenMediavault's RPC body is named `service.method`, and only reads are allowed (services, SMART, the
    download list, and `exec.getOutput` for that list).
  - Fixed bodies (`AllowBody`): Komodo's `POST /read` summaries; FRITZ!Box TR-064 SOAP `Get…` actions on ports
    49000 and 49443 (the SOAP action is in the body, so each body is fixed); Backrest's dashboard; UptimeRobot's
    `getMonitors` (a POST with a fixed body; the key goes in the query and is hidden from errors).
  - Home Assistant templates are rendered with `POST /api/template` (a read). Service calls aren't allowed.
  - Zabbix: `trigger.get` only, with a bearer token.
- **UI-set queries.**
  - Prometheus-metric and Home Assistant take a *rows* input (label, query/entity/template, format, scale) set in the
    editor and checked on save: known columns, text only, up to 8 rows.
  - Each row is a field with its own label and format (`Labeled`, `Value.Dynamic`). A row that isn't set is absent,
    not an empty block.
  - Home Assistant without rows shows three default templates (Homepage's people / lights / switches counts).
- **New formats:** `byterate` (B/s, Glances' network and disk) and `temperature` (°C).
- **Not HTTP:** apcupsd is read over its NIS protocol (`tcp://host:3551`, `Def.Scheme`), one `status` request with a
  deadline.
- **Simplified from Homepage:**
  - Glances is one widget with every metric as a field. Homepage's charts and per-metric widgets aren't ported.
  - Spoolman is a list.
  - Duplicati's *running* counts the active task.
  - Speedtest Tracker and MySpeed read past results only. A test is never started.
  - Omada v3 controllers aren't read: their site switch is a call that changes state. v4–v6 are read.
  - CrowdSec reads with a machine login made for Rackward (`cscli machines add`). A bouncer key can't read alerts.

## Consequences
- With the switch off, Rackward's widgets stay inside the LAN; the owner chooses when a key goes to a public service.
- M32–M34's widgets are all ported (`upstream.txt` lists none of them as pending; `TestUpstreamIsPorted`). M35's remain.
- The live checks wait for the final test pass (`lab/pending-live-checks.md`).
