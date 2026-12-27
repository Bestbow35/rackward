# Rackward — Build Plan

> Keeps watch over your rack, and charts every port in it.

One self-hosted app that discovers a homelab, draws the physical topology down to
the switch port, tracks what changed, checks every service, and alerts when
something breaks.

**About this file:** the design the first version was built from, one milestone at a time, each with its
"Done when" checks. Where the build went a different way, [docs/decisions/](docs/decisions/) says how and why.

---

## 1. Principles (these settle most design arguments)

1. **One binary, one instance.** No per-VLAN agents. Data comes from device APIs
   and SNMP over routed management IPs. Active scanning is an optional add-on.
2. **Read-only by default.** Every integration works with a read-only token.
   No start/stop/config-write features in v1.
3. **One data model.** Network, hosts, guests, services and checks live in the
   same graph, so alerts can know that "Plex down" is caused by "switch down".
4. **Discovered never overwrites manual.** Every link and every field records
   where it came from.
5. **History matters.** Each collection run is diffed against the last and the
   differences are stored as events.
6. **Not a metrics database.** Keep current state plus light history. Deep
   graphs stay in Grafana/Prometheus.

### Non-goals for v1
- VM/container control (start, stop, migrate)
- Config push to switches
- Long-term time-series storage and graph building
- Multi-user roles (single admin login is enough)
- Windows as a host platform for the server
- A container image (not part of v1; added later, decision 0149)

---

## 2. Tech stack

| Layer | Choice | Why |
|---|---|---|
| Language | Go (current stable) | Single static binary |
| HTTP | stdlib `net/http` (Go 1.22+ routing) | No framework needed |
| Database | SQLite via `modernc.org/sqlite` | Pure Go, no CGO, one file |
| Migrations | `pressly/goose`, SQL files embedded | Simple, versioned |
| Frontend | React + TypeScript + Vite | Built once, embedded with `go:embed` |
| Topology | React Flow (`@xyflow/react`) | Node-link map with custom nodes |
| Live updates | Server-Sent Events | Simpler than WebSockets, one direction |
| SNMP | `gosnmp/gosnmp` | Standard Go SNMP library |
| Notifications | `nicholas-fedor/shoutrrr` | Maintained fork; Telegram, Slack, Discord, ntfy, email… |
| Config | YAML file + env vars for secrets | Easy to template in an install script |
| Logging | stdlib `log/slog` | Structured, no dependency |

**Verify before pinning versions** (these change; check each repo's current state):
- shoutrrr: the original `containrrr/shoutrrr` is stale; use the `nicholas-fedor` fork.
- Proxmox: `luthermonson/go-proxmox` is an option, but the REST API is simple
  enough to call directly. Start direct; adopt the library only if it saves work.
- UniFi: `unpoller/unifi` is an option; same advice.
- TrueNAS: newer releases are moving from REST v2.0 to a JSON-RPC WebSocket API.
  Check which your version supports before writing the collector.
- MikroTik SwitchOS has no API, no HTTPS and no LLDP; its web UI data files are
  unofficial and may change between versions (decision 0004).

---

## 3. Repo layout

```
rackward/
├── cmd/rackward/            # main.go: serve, probe, links, version
├── internal/
│   ├── config/              # YAML + env loading, validation
│   ├── store/               # SQLite access, migrations/
│   ├── model/               # Device, Interface, Link, Guest, Service…
│   ├── collector/           # Collector interface + registry
│   │   ├── unifi/
│   │   ├── mikrotik/        # RouterOS v7 REST
│   │   ├── swos/            # MikroTik SwitchOS web UI (no API, no LLDP)
│   │   ├── proxmox/
│   │   ├── truenas/
│   │   ├── snmp/            # generic IF-MIB / LLDP-MIB / Q-BRIDGE-MIB
│   │   └── docker/          # OPTIONAL: reads containers on other hosts (see §5)
│   ├── correlate/           # identity merge + link building
│   ├── diff/                # snapshot diff -> events
│   ├── checks/              # TCP/HTTP/ICMP service checks
│   ├── faceplate/           # model matching + faceplate resolution; catalog/ = embedded device-type library
│   ├── alert/               # rules, dependency suppression, shoutrrr
│   ├── scheduler/           # run loops for collectors and checks
│   └── api/                 # REST + SSE handlers
├── web/                     # React app (built into web/dist, embedded)
├── faceplates/              # port-layout hints (YAML), see §9
├── deploy/                  # systemd unit, install.sh, LXC script
├── testdata/                # recorded API responses with FAKE addresses
├── RACKWARD_BUILD_PLAN.md
└── Makefile
```

---

## 4. Data model

All tables have `id`, `created_at`, `updated_at`. Sketch, not final DDL.

```sql
-- A physical or virtual thing with an identity.
device(
  kind,            -- switch | router | ap | server | nas | unmanaged | client | other
  name, vendor, model, serial,
  mgmt_ip,
  parent_device_id,     -- guest -> host
  guest_kind, guest_id, -- vm | lxc | container ; e.g. 111
  status,               -- up | down | unknown
  source,               -- unifi | mikrotik | proxmox | snmp | manual …
  manual_fields         -- JSON list of fields the user locked
)

interface(
  device_id, name, mac,
  kind,            -- rj45 | sfp | sfp+ | qsfp | bond | bridge | virtual
  port_index,      -- position on the faceplate
  speed_mbps, oper_up, poe_watts,
  native_vlan, tagged_vlans,   -- JSON
  bond_parent_id,
  dom                          -- JSON: tx/rx dBm, temp (optional)
)

link(
  a_interface_id, b_interface_id,
  source,          -- lldp | lacp | fdb | manual
  confidence,      -- 100 lldp both sides, 80 lldp one side, 60 lacp (bond-level),
                   -- 50 fdb, 100 manual
  first_seen, last_seen
)

address(device_id, interface_id, ip, vlan, source)

service(
  device_id, name, port, protocol,
  url, source,     -- docker | proxmox | scan | manual
  check_id
)

check(
  kind,            -- tcp | http | icmp
  target, interval_s, timeout_s, expect,  -- e.g. status 200
  enabled
)
check_result(check_id, ts, ok, latency_ms, detail)   -- raw, kept 7 days
check_rollup(check_id, hour, ok_count, fail_count, p95_ms)  -- kept 1 year

health(
  device_id, kind,     -- disk | pool | storage | backup | sensor
  name, status, detail -- JSON: smart attrs, wearout, usage
)

event(
  ts, kind,        -- device_new | device_gone | link_up | link_down | link_moved
                   -- guest_started | guest_stopped | service_down | service_up
                   -- health_degraded | ip_changed …
  device_id, interface_id, service_id,
  summary, before, after   -- JSON
)

alert_rule(match, notify_urls, cooldown_s, enabled)
alert(rule_id, event_id, state, suppressed_by_device_id, sent_at)

collector_run(collector, started, finished, ok, error, counts)
```

---

## 5. Collector interface

```go
type Collector interface {
    Name() string
    // Collect returns everything this source currently sees.
    // It must not write to the store.
    Collect(ctx context.Context) (*Snapshot, error)
}

type Snapshot struct {
    Devices    []model.Device
    Interfaces []model.Interface
    Neighbors  []model.Neighbor  // "my port X sees chassis/port Y" (LLDP)
    FDB        []model.FDBEntry  // "MAC m is behind my port X"
    Addresses  []model.Address
    Guests     []model.Device
    Services   []model.Service
    Health     []model.Health
}
```

Rules:
- Collectors only report what they see. They never merge or guess.
- Merging happens in `correlate`. Storing happens in `store`. Diffing in `diff`.
- Every collector gets recorded fixtures in `testdata/` and a test that parses them.
- Adding a vendor = one new folder implementing this interface. This is the
  contribution path for the community.

### What each source provides

| Source | How | Gives |
|---|---|---|
| UniFi | Controller API (local account or API key) | Device list, port tables, LLDP table, clients with switch MAC + port, VLANs, PoE |
| MikroTik RouterOS | RouterOS v7 REST (`/rest/...`) | `interface`, `interface/ethernet`, `interface/bridge/host` (FDB), `ip/neighbor` (LLDP), SFP DOM via `ethernet/monitor` |
| MikroTik SwitchOS | Web UI data files over HTTP, digest auth (unofficial, GET only) | Identity/model/serial, ports + link/speed, hosts (FDB), VLANs, LAG + LACP partner, SFP diagnostics. **No LLDP**, no HTTPS, no read-only user |
| Proxmox | REST API with token | Nodes, VMs, LXCs, bridges/bonds, guest NIC MACs, disks + SMART, storage, backup jobs |
| TrueNAS | API key | Pools, disks, NICs, apps |
| Generic SNMP | v1/v2c/v3 | IF-MIB (ports), LLDP-MIB (neighbors), Q-BRIDGE-MIB (FDB + VLANs), ENTITY-MIB (model) |
| Docker (optional) | Remote API on hosts that run Docker (read-only) | Containers, published ports, networks |

The Docker row is a **data source only**: it lets Rackward list containers on
other people's Docker hosts. Skip
this collector entirely if the lab has no Docker hosts.

Hosts do **not** need an agent or SSH. Install `lldpd` on each server and the
switch side reports the neighbor.

---

## 6. Correlation (the hard part)

Goal: one `device` row per real thing, no matter how many sources see it.

Match order, strongest first:
1. Serial number
2. LLDP chassis ID
3. Any interface MAC in common
4. Management IP
5. Name (weakest; only as a tie-breaker)

Guest handling:
- A Proxmox guest's NIC MAC appearing in a switch FDB attaches the guest to its
  host's uplink. It does **not** create a new physical device.
- A UniFi "client" whose MAC matches a known device or guest merges into it.

Link building:
1. LLDP reported by both ends -> `source=lldp, confidence=100`
2. LLDP reported by one end -> `lldp, 80`
3. A LAG port's LACP partner system ID matches a known device's bond -> `lacp, 60`
   (bond-level; member-to-NIC mapping needs LLDP from one end)
4. A port's FDB holds exactly one MAC that belongs to a known device -> `fdb, 50`
5. A port's FDB holds several unknown MACs and has no LLDP neighbor ->
   propose an **unmanaged switch** (user confirms or dismisses)
6. Manual links always win and are never deleted by discovery.

Field precedence: manual > vendor API > SNMP > scan.

---

## 7. Change tracking

Each scheduler cycle:
1. Run collectors (in parallel, each with a timeout).
2. Correlate into a full desired state.
3. Diff against the stored state.
4. Write changes and one `event` per difference in a single transaction.
5. Push the events over SSE so the map updates live.

Debounce: a device or link must be missing for 2 consecutive cycles before a
`*_gone` / `link_down` event fires. Prevents flapping from one failed poll.

Default intervals: collectors 5 min, service checks 60 s, health 15 min.

---

## 8. Service checks, uptime, alerts

- Every discovered service gets a default check: HTTP(S) GET if it answers HTTP,
  otherwise TCP connect. Users can edit or disable.
- Uptime % = from `check_rollup`; show 24 h / 7 d / 30 d.
- A check must fail 3 times in a row before `service_down`.

Alerting:
- Rules match on event kind + optional device/service filter.
- Notification targets are shoutrrr URLs (Telegram, Slack, Discord, ntfy, email).
- **Dependency suppression:** before sending, walk up the graph
  (service -> guest -> host -> uplink port -> switch). If an ancestor is already
  down, mark the alert `suppressed_by` and send nothing. One alert per root cause.
- Send a recovery message when the root cause clears.
- Cooldown per rule to stop repeats.

---

## 9. Faceplates

- Port **counts and types** come from the device itself (collector data), with
  the NetBox `devicetype-library` as a fallback by model name.
- That library does not describe physical port **positions**. Positions come from
  small hint files in `faceplates/<vendor>/<model>.yaml`:

```yaml
model: "USW-24-PoE"
height_u: 1
groups:
  - type: rj45
    count: 24
    rows: 2
    order: odd-top        # 1,3,5… on top; 2,4,6… below
  - type: sfp
    count: 2
    rows: 2
```

- No hint file -> generic layout from port counts (2 rows if more than 12).
- Users can edit a device's faceplate in the UI; that saves as an override.
- Servers: chassis height + drive bay count, NICs listed beside it.

**Catalog** (details: `docs/decisions/0003-faceplate-catalog.md`):
- The whole NetBox device-type library (CC0, ~15.6k models) is trimmed to the
  fields we use and **embedded** at a pinned commit (`make catalog`), so every
  model's ports are known offline. Photos are never shipped.
- Layouts come from hint files, then per-vendor layout rules (`faceplates/_rules.yaml`,
  shown as *approximate*), then the generic fallback.
- Optional, off by default: `faceplates.online: true` fetches a model missing from
  the embedded catalog on demand and caches it; `rackward catalog update` refreshes all.
- Model strings from collectors are normalized and mapped via `faceplates/aliases.yaml`.
- Resolution: user override > local hint (data dir) > embedded hint > catalog + rule > generic.
  The collector stays the truth for which ports exist; extra live ports are never hidden.

---

## 10. API (v1)

```
GET  /api/topology            nodes + links for the map
GET  /api/devices             list, filterable
GET  /api/devices/{id}        detail incl. interfaces, guests, services, health
GET  /api/devices/{id}/ports  faceplate data
GET  /api/services            with current status + uptime
GET  /api/events              paged, filterable
GET  /api/alerts
GET  /api/collectors          status of each source, last run, errors
POST /api/scan                trigger a collection now
POST /api/devices             add manual device
POST /api/links               add manual link
PUT  /api/devices/{id}        edit / lock fields / faceplate override
GET  /api/stream              SSE: events, status changes
```

---

## 11. UI screens

1. **Topology** — faceplate nodes, link style by source (solid LLDP, dashed
   inferred, dotted manual), thicker for 10G+, side panel for the selected device.
2. **Device page** — cabling per NIC, dependencies, guests and services grid.
3. **Switch page** — full faceplate, port table, VLANs, DOM.
4. **Services** — every service, status, uptime bars, port.
5. **Events** — timeline of changes.
6. **Alerts** — rules, notification targets, history.
7. **Collectors** — connection status and setup for each source.

---

## 12. Milestones

### M0 — Scaffold
- `go mod init`, `cmd/rackward` with `serve` and `version`
- Config loading (YAML + env), validation with clear errors
- SQLite open + embedded migrations
- HTTP server, `/healthz`, embedded placeholder web page
- Makefile: `build`, `test`, `dev`; CI running tests and lint

**Done when:** `make build` produces one binary; `./rackward serve` starts with a
sample config and serves the placeholder page.

### M1 — Data spike (THE GATE)
- `unifi`, `mikrotik` (RouterOS), `swos` (SwitchOS), `proxmox` collectors returning Snapshots
  (record MikroTik fixtures in both OSes by dual-booting the lab switch)
- CLI: `rackward probe <collector>` prints the normalized snapshot as JSON
- CLI: `rackward links` runs correlation and prints a port-to-device table
- Fixtures recorded to `testdata/` with addresses replaced by fake ones

**Done when:** `rackward links` shows every cabled link in the test lab correctly
on both ends, including the bonded 10G pair, with zero duplicate devices — with the
MikroTik switch on **RouterOS**. With it on **SwitchOS**: the same lab shows every link
on that switch (as `fdb`/`lacp`), the bond resolved at bond level, still zero duplicates.
**If this cannot be made reliable, stop and rethink before building any UI.**

### M2 — Inventory, snapshots, events
- Store upsert for the full model
- Scheduler with per-collector timeout
- Diff engine + debounce + `event` rows
- `collector_run` bookkeeping

**Done when:** stopping a VM produces a `guest_stopped` event within one cycle;
unplugging a cable produces `link_down` after two cycles; re-running with no
changes produces zero events.

### M3 — API + topology map
- `/api/topology`, `/api/devices`, `/api/events`, `/api/stream`
- React app scaffold, embedded build
- Topology view with React Flow, link styles by source, stable positions
  (saved per device so the layout does not jump on refresh)

**Done when:** the map matches the real lab, and an event from M2 updates it
without a page reload.

### M4 — Faceplates and device pages
- Faceplate component driven by `/api/devices/{id}/ports`
- Hint files for the test lab's switch models + generic fallback
- Embedded device-type catalog (`make catalog`), model matching + aliases, resolution order (§9)
- Optional on-demand fetch (`faceplates.online`) and `rackward catalog update`
- Device page and switch page

**Done when:** every switch in the lab renders with the right port count and
order, and clicking a port shows what is connected to it.

### M5 — Service checks and uptime
- Services from Proxmox guests (Docker-host collector optional, can wait)
- Check runner (TCP, HTTP, ICMP), results, hourly rollups, retention job
- Services page with uptime bars

**Done when:** stopping a service shows it down within 3 minutes and its uptime
percentage drops accordingly.

### M6 — Alerts
- Rules, shoutrrr targets, test-send button
- Dependency suppression and recovery messages
- Cooldowns

**Done when:** stopping one service sends one message; powering off a host with
ten services sends one message, not eleven; recovery sends one message.

### M6b — Media stack (arr pipeline) — added 2026-11-21, decision 0012
- A separate section for the media stack: Overseerr/Jellyseerr → Sonarr/Radarr → indexers
  (Prowlarr/Jackett, FlareSolverr) → download client → FileFlows → Plex (+ related apps)
- Pipeline view with each stage's health; recent requests tracked through every stage, stuck ones flagged
- One config entry per app (URL + API key; keys are admin keys — GET only, enforced)
- Alerts for stuck requests / unhealthy stages via M6 rules and dependency suppression

**Done when:** every stage of the lab's stack shows live health; a new request can be followed
until it's playable in Plex; stopping one stage shows the pipeline blocked there and raises one
alert, not one per stuck request.

### M7 — Health
- Proxmox: disks, SMART, wearout, storage usage, backup job results
- TrueNAS: pools, disks, scrub/resilver state
- Health badges on device nodes and pages; `health_degraded` events

**Done when:** health for every disk and pool in the lab is visible, and a
simulated degraded state raises an event and an alert.

### M8 — Generic SNMP, manual and unmanaged devices
- SNMP collector (IF-MIB, LLDP-MIB, Q-BRIDGE-MIB/BRIDGE-MIB, ENTITY-MIB), v1, v2c and v3
- UI to add manual devices and links
- Unmanaged-switch inference with confirm/dismiss

**Done when:** the MikroTik switch works through SNMP alone (REST disabled), and
a dumb switch can be added by hand or accepted from a suggestion.

### M9 — Packaging and release
- systemd unit + `install.sh`
- Proxmox LXC helper script
- Demo mode with built-in fake lab (`--demo`)
- README with screenshots, contribution guide for new collectors
- Pick a license (AGPL-3.0 to keep forks open, MIT for widest adoption)

**Done when:** a fresh LXC goes from one command to a working map in under five
minutes, and `--demo` runs with no configuration at all.

---

## 13. Lab prerequisites (do these before M1)

Step-by-step: `docs/setup-guide.md` (per source) and `docs/lab-prerequisites.md` (dev lab + answer key).

- **UniFi:** local read-only admin account or API key; SNMP on (for M8).
- **MikroTik:** RouterOS v7 (preferred — most data); `www-ssl` service enabled for REST;
  user in a read-only group; LLDP enabled in neighbor discovery settings.
  Or SwitchOS: admin password, management on a trusted VLAN (HTTP only).
- **Proxmox:** API token with the `PVEAuditor` role (read-only). Confirm it can
  read the disk/SMART endpoints; some need extra audit privileges.
- **Servers:** `lldpd` installed and running on every host.
- **TrueNAS:** API key for a read-only user.
- **Network:** the Rackward host can reach every management IP.

---

## 14. Rules for the repo

- `make build` uses the local Go toolchain; the frontend builds with local Node.
- No secrets in git. Tokens come from env vars or a config file listed in
  `.gitignore`. Commit `config.example.yaml` only.
- No real addresses, hostnames, MACs or domains in fixtures, screenshots or the
  demo lab. Use `10.0.0.0/8` examples and made-up names.
- Every collector ships with fixtures and a parser test, and with its in-app setup: the Sources form and a
  step-by-step guide (`internal/sources/guides.go`, enforced by a test; decision 0027).
- Timeouts on every network call. One slow device must not stall a cycle.
- TLS verification on by default; a per-collector `insecure: true` for
  self-signed lab certificates, logged as a warning.

---

## 15. Open decisions

- [ ] Confirm the name is free: domain and trademarks.
- [x] License: AGPL-3.0 ([LICENSE](LICENSE)).
- [ ] Auth for v1: single password, or rely on a reverse proxy.
- [ ] Whether to read existing Prometheus data as an optional source later.
