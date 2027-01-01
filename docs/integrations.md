# Integrations — reading Rackward from other tools

Rackward can be read by a dashboard, a monitoring system or an automation without a browser session. It does this with
**API tokens**: read-only keys you make on the **Users and access** page (under Settings).

The shortest way is **Connect a program** at the top of that page: pick Homepage, Prometheus, Home Assistant, Uptime Kuma,
Telegraf, Zabbix or another program. It makes a token that only opens what that program needs, for a view-only user called
`monitoring`, and shows the finished configuration to copy. The rest of this page is the same by hand.

## What a token is

- It starts with `rwt_`. It is shown **once**, when you make it; Rackward keeps only a fingerprint (a SHA-256), so a lost
  token can't be looked up, only replaced.
- It **only reads**. A request made with a token is refused (403) if it isn't a `GET`, and for every page that isn't on the
  token's list. Nothing a token can read holds a stored secret: not source credentials, alert target URLs or password
  hashes, and not notes, config backups, logs or accounts. Of an IP address you wrote down it gets the name and whether
  it's planned, not the description or who to ask.
- It is sent as a header, never in the address: `Authorization: Bearer rwt_…`. An address with a token in it is refused.
- It belongs to a **user**: a view-only user, or the admin (so do all tokens from before there were users). Switch the user off, or delete
  them, and their tokens stop working at once; switch them on again and the tokens work as before.
- You can revoke it at any time (it stops on its next request), give it an expiry, and see when and from where it was last
  used. Making and revoking tokens is in the Logs under *Changes*.
- Nothing exists until you make it. With `server.auth: none` nothing is asked for, so tokens aren't needed (and can't be
  made); use a login if the lab isn't only yours.
- Behind a reverse proxy (`server.auth: proxy`) the dashboard has to reach Rackward without going through the proxy's login,
  or the proxy has to let `Authorization: Bearer` requests through. Rackward checks the token itself.

## The summary

`GET /api/summary` is the lab in a dozen numbers, made for widgets:

```json
{
  "v": 1,
  "generated_at": "2026-12-04T12:00:00Z",
  "devices":      { "total": 14, "up": 13, "down": 1, "unknown": 0 },
  "guests":       { "total": 22, "running": 20 },
  "services":     { "total": 41, "up": 40, "down": 1, "unknown": 0, "paused": 2 },
  "alerts":       { "open": 1, "recovering": 0 },
  "updates":      { "available": 3, "vulnerable": 0 },
  "exposures":    { "fix": 0, "check": 1 },
  "backups":      { "failing": 0, "missing": 2 },
  "certificates": { "expiring": 0, "expired": 0 },
  "power":        { "ups": 1, "on_battery": 0 },
  "scan":         { "last": "2026-12-04T11:59:40Z", "sources": 5, "failed": 0, "failed_names": [] },
  "missing":      []
}
```

- **devices** are the lab's hardware: not VMs or containers (`guests`, counted apart: a stopped VM is often on purpose) and
  not clients like phones. `up + down + unknown = total`.
- **services** are the checks that are switched on. **alerts.open** is every incident not resolved yet (the Alerts page's
  count); **recovering** is the part whose cause has cleared.
- **exposures.fix** is what the Exposure page marks red. **backups.failing** is a failed or too-old copy, or a script that failed or didn't check in; **missing** is
  guests and datasets in no job.
- **power.on_battery** is how many of the UPSes Rackward reads are running on their battery now.
- **missing** names anything that couldn't be counted, so a `0` is never mistaken for "all good".
- `v` stays `1` until a field is removed or renamed. New fields can appear at any time: ignore ones you don't know.

## The device inventory

`GET /api/devices.csv` and `GET /api/devices.md` (M30) are every device as a file, one row each: name, kind, vendor and
model, serial, addresses, MACs, rack and units, floor, what it's plugged into (switch and port, or its access point for
Wi-Fi, or its host for a VM or container), sources, status, last seen and its ID. They take the same filters as
`GET /api/devices`: `?guests=false` leaves VMs and containers out, `?kind=switch,router`, `?present=true`, `?q=` text.
A `read` token reads them:

```sh
curl -H "Authorization: Bearer $RACKWARD_TOKEN" -o devices.csv http://rackward:8080/api/devices.csv
```

The CSV starts with a UTF-8 byte order mark, so Excel reads accented names right. A cell a spreadsheet would read as a
formula (starting with `=`, `+`, `-` or `@`) starts with an apostrophe. In the app: the map's download button, or
**Settings → Export the device inventory**.

## gethomepage

In Homepage's `services.yaml`, with a token made for it:

```yaml
- Rackward:
    icon: mdi-server-network
    href: http://rackward:8080
    widget:
      type: customapi
      url: http://rackward:8080/api/summary
      refreshInterval: 30000
      headers:
        Authorization: Bearer rwt_…
      mappings:
        - field:
            devices: up
          label: Devices up
          format: number
        - field:
            devices: down
          label: Devices down
          format: number
        - field:
            services: down
          label: Services down
          format: number
        - field:
            alerts: open
          label: Alerts open
          format: number
```

Connect a program shows this snippet with your address and the new token filled in. Any
number in the summary can be mapped the same way (`field:` takes the path: `certificates` then `expiring`, and so on).
Revoke the token and the widget stops on its next refresh.

## Prometheus

`GET /metrics` is the lab as Prometheus gauges, in the text format (0.0.4), written by Rackward itself: no library, nothing
to install. It needs a token that can read **Metrics** (Users and access), sent as `Authorization: Bearer`. A token
that can only read **Read** gets 403 here, and a **Metrics** token can't read anything else.

```yaml
scrape_configs:
  - job_name: rackward
    metrics_path: /metrics
    scrape_interval: 30s
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/rackward.token   # holds only the token: rwt_…
    static_configs:
      - targets: ["rackward:8080"]
```

Put only the token in `rackward.token` (no newline needed, no `Bearer`). Connect a program shows this job with your address.

**Open scrape, for a LAN only.** If your Prometheus can't send a header, `metrics: { public: true }` in `config.yaml` (or
`RACKWARD_METRICS_PUBLIC=true`) lets any client that can reach Rackward read `/metrics` with no token. It is off by default,
`rackward check-config` warns when it is on, and it opens `/metrics` only: the rest of the API still needs a login or a token.
What it shows is the names of your devices, services and links, never a stored secret.

### What it exposes

Current state only, as Rackward knows it right now; history is Prometheus's job. One series per thing, so the count stays
small (the built-in demo lab is about 180 series). Where a state isn't known there is **no sample**, never a made-up 0.

| Series | Labels | Value |
|---|---|---|
| `rackward_device_up` | `device`, `id`, `kind`, `guest` | 1 up, 0 down. VMs and containers included; clients (phones, laptops) are not |
| `rackward_device_cpu_ratio` | `device`, `id`, `kind`, `guest` | how busy the processor is, 0 to 1 of all its cores |
| `rackward_device_memory_used_bytes`, `rackward_device_memory_bytes` | same | memory in use, and how much it has |
| `rackward_device_start_time_seconds` | same | when it last started (Unix time) |
| `rackward_service_up` | `service`, `device`, `id`, `check` | 1 up, 0 down; paused, switched-off and not-yet-checked have none |
| `rackward_service_check_latency_seconds` | same | the last passing check's time |
| `rackward_link_up` | `id`, `a`, `a_port`, `b`, `b_port` | 1 up, 0 down |
| `rackward_link_speed_bits_per_second` | same | the slower end's speed; none when unknown |
| `rackward_alerts_open` | `state` = `open` \| `recovering` | incidents not resolved yet (they have no severity) |
| `rackward_ups_on_battery` | `device`, `id`, `ups` | 1 on battery, 0 on mains |
| `rackward_ups_battery_charge_ratio`, `rackward_ups_load_ratio` | same | 0 to 1 |
| `rackward_ups_runtime_seconds` | same | runtime left at the current load |
| `rackward_device_power_watts` | `device`, `id`, `kind` | measured draw (a meter, plug, PDU outlet or controller); estimates are left out |
| `rackward_lab_power_watts` | | the whole lab, every watt once |
| `rackward_health_status` | `device`, `id`, `kind`, `name` | disks, pools, storage: 0 ok, 1 warning, 2 degraded |
| `rackward_storage_used_ratio` | same | pools and storage, 0 to 1 |
| `rackward_storage_full_timestamp_seconds` | same | when it will be full at the rate it has been growing (Unix time); only for what is growing |
| `rackward_backup_ok` | `key`, `target`, `system` | 1 a good copy within `health.backup_max_age`, 0 otherwise |
| `rackward_backup_age_seconds` | same | age of the newest good copy |
| `rackward_certificate_expiry_timestamp_seconds` | `device`, `id`, `name` | when it expires (Unix time) |
| `rackward_updates_available`, `rackward_updates_vulnerable` | | totals, when update tracking is on |
| `rackward_build_info` | `version`, `commit`, `date` | always 1 |
| `rackward_collector_up` | `collector`, `kind` | 1 the source's last read worked, 0 it failed |
| `rackward_collector_duration_seconds`, `rackward_collector_last_run_timestamp_seconds` | same | its last read |
| `rackward_cycle_last_timestamp_seconds` | | the newest source read finished |
| `rackward_cycle_duration_seconds` | | the last collection cycle, since Rackward started |
| `rackward_check_loop_duration_seconds`, `rackward_check_loop_last_round_timestamp_seconds` | | the last service check round, since Rackward started |

A stopped service reads `rackward_service_up 0` once its check has failed three times in a row (up to the interval plus two
retries after it stops: under two minutes with the defaults), the same moment the Services page shows it down and Rackward
raises `service_down`. Until then it still reads 1, so a blip never flaps.

Some alerts to start from:

```yaml
groups:
  - name: rackward
    rules:
      - alert: RackwardServiceDown
        expr: rackward_service_up == 0
        for: 2m
      - alert: RackwardDeviceDown
        expr: rackward_device_up{guest=""} == 0
        for: 5m
      - alert: RackwardUPSOnBattery
        expr: rackward_ups_on_battery == 1
      - alert: RackwardHealthDegraded
        expr: rackward_health_status == 2
        for: 5m
      - alert: RackwardCertificateExpiring
        expr: rackward_certificate_expiry_timestamp_seconds - time() < 14 * 86400
      - alert: RackwardSourceDown
        expr: rackward_collector_up == 0
        for: 15m
      - alert: RackwardStopped
        expr: time() - rackward_cycle_last_timestamp_seconds > 1800
```

`docs/grafana-rackward.json` is a dashboard for these series: import it in Grafana and pick your Prometheus.

## Home Assistant

Home Assistant reads the summary with its `rest:` integration: one call a minute, a few sensors and two binary sensors. Make a
token that can read **Read**, put `rackward_bearer: "Bearer rwt_…"` in `secrets.yaml`, and add this to `configuration.yaml`:

```yaml
# configuration.yaml
rest:
  - resource: http://rackward:8080/api/summary
    scan_interval: 60
    headers:
      Authorization: !secret rackward_bearer   # secrets.yaml: rackward_bearer: "Bearer rwt_…"
    sensor:
      - name: Rackward devices down
        unique_id: rackward_devices_down
        value_template: "{{ value_json.devices.down }}"
        state_class: measurement
      - name: Rackward services down
        unique_id: rackward_services_down
        value_template: "{{ value_json.services.down }}"
        state_class: measurement
      - name: Rackward alerts open
        unique_id: rackward_alerts_open
        value_template: "{{ value_json.alerts.open }}"
        state_class: measurement
    binary_sensor:
      - name: Rackward lab healthy
        unique_id: rackward_lab_healthy
        value_template: >-
          {{ value_json.devices.down == 0 and value_json.services.down == 0
             and value_json.alerts.open == 0 and value_json.scan.failed == 0 }}
      - name: Rackward UPS on battery
        unique_id: rackward_ups_on_battery
        device_class: problem
        value_template: "{{ value_json.power.on_battery > 0 }}"
```

Connect a program shows it with your address. *Lab healthy* is on when nothing is down, no incident is open and every
source answered; *UPS on battery* turns on during a power cut, so an automation can send a message or turn lights on. Any other
number in the summary works the same way (`value_json.certificates.expiring`, and so on). Restart Home Assistant (or reload
*REST*) after adding it. A native integration (HACS) is not planned; this needs nothing to install.

## Uptime Kuma

A monitor that goes down when a number in the summary isn't 0. Make a token that can read **Read**, then *Add New Monitor*:

| Field | Value |
|---|---|
| Monitor Type | HTTP(s) - Json Query |
| URL | `http://rackward:8080/api/summary` |
| Json Query Expression | `devices.down` |
| Expected Value | `0` |
| Headers | `{"Authorization":"Bearer rwt_…"}` |

A second one with `alerts.open` goes down while an alert is open. Any other number in the summary works the same way.

## Telegraf and InfluxDB

Telegraf reads `/metrics` with its `prometheus` input and passes the series on to whatever output you have. Make a token that
can read **Metrics**:

```toml
[[inputs.prometheus]]
  urls = ["http://rackward:8080/metrics"]
  bearer_token_string = "rwt_…"
  interval = "60s"
```

## Zabbix

One item fetches `/metrics`, the others take their value from it. Make a token that can read **Metrics**, then on a host add an
item: type *HTTP agent*, key `rackward.metrics`, type of information *Text*, URL `http://rackward:8080/metrics`, a header
`Authorization` with the value `Bearer rwt_…`, update interval `1m`.

For each value you want, add a *Dependent item* with that one as its master item and the preprocessing step *Prometheus
pattern*, for example:

- is a device up (1) or down (0): `rackward_device_up{device="nas-01"}`
- open alerts: `rackward_alerts_open{state="open"}`
- how full a storage is, 0 to 1: `rackward_storage_used_ratio{name="tank"}`

## AI assistants (MCP)

Rackward has a read-only [MCP](https://modelcontextprotocol.io) server at `/mcp` (M31). An AI assistant connected to it
can answer "what changed on the core switch this week", "what goes down if pve-01 dies" or "where is 10.0.1.23 plugged
in" from the lab as Rackward sees it.

**What the assistant reads goes to its AI provider:** device names, addresses, MACs, cabling, alerts, notes and the
recovery plan. Make an MCP token only if you're fine with that, and revoke it when you stop using it. Notes that Rackward
flags as possibly holding a password or key are withheld everywhere, in searches and the recovery plan too (the assistant is
told to read them in Rackward). They are flagged by pattern, like `password: …`: one written in an ordinary sentence isn't
recognised, so keep passwords in a password manager.

- Make a token with the **MCP (AI assistants)** scope on **Users and access**, belonging to the admin. It opens `/mcp` and nothing else; a
  `read` or `metrics` token doesn't open `/mcp`. A view-only user's token can't have it: assistants also read notes and
  the recovery plan.
- Transport: Streamable HTTP, JSON answers, protocol revision 2026-07-28 (stateless, `server/discover`), with clients on
  2025-11-25 and earlier (`initialize`) answered too. `GET` and `DELETE` answer 405: there is no stream and no session.
- With `server.auth: none`, `/mcp` is open like the rest of the API.

**Claude Code** (talks HTTP itself):

```sh
claude mcp add --transport http rackward http://rackward:8080/mcp --header "Authorization: Bearer rwt_…"
```

**Claude Desktop, or any client that only starts a local command**: the `rackward` binary is the bridge. Copy it to that
computer, put only the token in a file there (`chmod 600`), and add:

```json
{
  "mcpServers": {
    "rackward": {
      "command": "/usr/local/bin/rackward",
      "args": [
        "mcp",
        "-url",
        "http://rackward:8080",
        "-token-file",
        "/path/to/rackward-mcp.token"
      ]
    }
  }
}
```

`rackward mcp` reads one JSON-RPC message per line on stdin, posts it to `/mcp` with the token and writes the answer on
stdout. It logs only to stderr and keeps nothing between messages but the version an `initialize` agreed on.

### The tools

All 14 are marked `readOnlyHint` and answer from the same data the pages show. Lists are paged (`limit`, at most 100;
`next_cursor`), and names come before IDs. A device can be named by its name, an address, a MAC or its ID.

| Tool | What it answers |
|---|---|
| `search` | Devices, services and notes matching a text |
| `device` | One device: identity, addresses, cables and ports, Wi-Fi, rack / floor / host, guests, services, health, versions, notes |
| `what_changed` | Recorded changes since a time (`24h`, `7d`, a date), for the lab or one device |
| `impact` | The blast radius of a device or service: devices, services, media apps and domains that go with it |
| `why_down` | Why a device or service is down (status, open incidents with root cause, what it hangs off, latest events); without arguments, everything down |
| `alerts` | Incidents, open or all |
| `find` | An IP or MAC → the device, subnet, DHCP lease, switch port and wall jack, or access point |
| `exposure` | What the internet can reach, graded fix / check / ok |
| `backups` | What has no recent backup, and why; scripts that didn't check in, and when a restore was last tried |
| `updates` | Outdated versions and known CVEs |
| `certificates` | Proxy certificates by days left |
| `ipam` | Subnets, free addresses and conflicts; one subnet's addresses, with the name written down for each |
| `notes` | Notes and runbooks; one note's text |
| `dr_document` | The disaster recovery document as Markdown, part by part |

Read-only by construction: `internal/mcp` imports no other Rackward package, and its tools reach the lab only through a
reader that GETs an allow-list of API routes in-process. A test scans every tool's answer for planted secrets, as for
tokens.
