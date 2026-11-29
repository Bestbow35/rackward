# 0011 — M5: discovering services on guests, check timing, uptime
Status: accepted
Date: 2026-11-21

## Context
M5 asks for "services from Proxmox guests", a TCP/HTTP/ICMP check runner, hourly rollups with
retention, and a services page with 24 h / 7 d / 30 d uptime (plan §8, §12). The plan doesn't say
how services are found. Proxmox has no list of what a guest listens on. Checked against the lab
(PVE 9.2, PVEAuditor token):
- Container IPs: `/nodes/<n>/lxc/<id>/interfaces` answers for every running LXC (15/15).
- VM IPs: `/qemu/<id>/agent/network-get-interfaces` needs the QEMU guest agent running inside the
  VM. No lab VM runs it (HTTP 500 for all 9). VM IPs still arrive through UniFi's client list
  (same MAC → the guest).
- Guest notes (`description`) sometimes contain a URL (`http://<ip>:3000`). Several are stale: the
  notes name an old IP.

## Decision

### Discovery = probing the guests' own IPs (owner's choice, 2026-11-21)
- **On by default** (`services.discover: true`). Only **running, present guests** with an IPv4
  address are probed. Physical devices and IPv6 are left for later.
- A built-in list of ~80 common homelab ports (`checks.DefaultPorts`), plus `services.extra_ports`,
  minus `services.skip_ports`. Each port gets a TCP connect (1.5 s, 64 in flight). Each open port
  gets one `GET /`, first over HTTPS, then over HTTP. HTTPS goes first because a TLS port answers a
  plain request with an HTTP 400, which would look like HTTP. Known non-HTTP ports (SSH, DNS, SMB,
  databases…) skip the GET.
- Nothing is guessed from a port number: a service is named `HTTP :3000`, `HTTPS :5006`, `SSH`,
  `TCP :1234`. The guest's own name is shown next to it.
- **Notes are hints, not services.** The Proxmox collector reports `scheme:port` pairs from URLs in
  a guest's notes that name a port or an IP host (website links name neither and are ignored). The
  pairs go through correlate → diff → the new `service_hint` table, like addresses. Discovery adds
  those ports to the probe and tries the hinted scheme first. A hint never becomes a service unless
  the port answers on the guest's current IP. So a stale IP in the notes is harmless. Only the
  pairs are read and kept, never the free text (so fixtures can't leak names from it).
- A guest is probed when it's first seen, when its IPs or hints change, and every
  `services.rescan` (24 h). Marks are in memory, so a restart probes everything once (~30 s for the
  lab, in the background).
- **Discovery only adds.** A port that stops answering is what the check is for. A service row is
  removed only with its device. A known service gets `last_seen` and, unless the user edited its
  check, its current target, so a DHCP address change follows the guest.
- **Self-signed HTTPS:** if the certificate doesn't verify (a self-signed lab cert, or a cert for
  a name rather than the IP), the service still gets an HTTPS check with `insecure` set, shown
  as **"cert not verified"** in the UI. The rule "TLS verify on by default" protects data we read
  from a source. A reachability check reads nothing, and refusing would leave most lab HTTPS
  services unchecked. A user can turn verification on per check.

### Checks
- Kinds `tcp` (connect), `http` (GET, **redirects not followed**, expect default **200-499**: the
  service answered, while a 5xx means it's broken behind the listener), `icmp` (pro-bing:
  unprivileged "UDP ping" first, raw socket if that is refused). Keep-alives are off, so every check
  opens a fresh connection. Never through a proxy.
- ICMP is used only for `services.manual` entries and user edits. It isn't used for discovered
  services, because a guest's own status already says whether it's running.
- `services.manual` in the config lists extra services (other hosts, ICMP, a health URL),
  optionally tied to a device by name or ID. The config is their truth: synced on every discovery
  pass, edits refused by the API (409).
- `PUT /api/services/{id}`: enable/disable, or edit kind/target/expect/interval/timeout/insecure.
  An edit marks the check **manual**, and discovery then leaves it alone. `reset` hands it back.

### Timing: "down within 3 minutes"
- Interval `schedule.checks` (60 s). 3 failures in a row → `service_down` (plan §8). One success →
  `service_up` ("up again after 4m10s").
- **Retry:** a failing check that isn't down yet runs again after `services.retry` (20 s), not after
  the full interval. Worst case from a stop to `service_down` is interval + 2 × retry + one loop tick
  (5 s) ≈ **105 s**. Without the retry it would be 3 × 60 s = 180 s plus timeouts, which is too
  close to the Done-when. Once down, a check goes back to the normal interval.
- Checks of a disabled service, or of a device that is gone, are **paused** (not run, not counted).
  A stopped guest's services keep being checked and go down. Telling "VM stopped" from "service
  died" is M6's dependency suppression.
- Every check has its own timeout (`services.timeout`, 5 s). Validation keeps it under the interval.

### Results, rollups, uptime
- New migration `00005`: `service_hint`; on `service`: `first_seen`/`last_seen` and unique
  `(device_id, port)` for discovered rows, `name` for manual rows; on `check`: running state
  (`status`, `fails`, `since`, `last_*`), `insecure`, `manual`.
- One transaction per round: `check_result` rows, the checks' new state, the hourly `check_rollup`
  rows those results fall in (**recomputed** from the raw results, so they are exact and idempotent;
  p95 of successful latencies), and the round's events (`service_id` set).
- Retention runs hourly: raw results older than `retention.check_results` (7 d), rollups older than
  `retention.check_rollups` (1 y).
- **Uptime % = ok / (ok + fail)** over the window's hourly rollups. Windows end at the end of the
  current hour, so the current hour counts at once. That's how the Done-when's "drops accordingly"
  shows up right away. Bars: 24 hourly bars (24 h), 7 or 30 daily bars (7 d / 30 d). A window
  without results is `null` ("—"), never 0 % or 100 %.
- Known bias: the percentage counts samples, not time. Retries while a service is failing add
  1–2 extra failure samples per outage, so a short outage weighs a little more than its duration.
  Accepted: "light history" (plan §1.6). Revisit with time-weighted rollups if anyone needs
  SLA-grade numbers.

### Not done in M5
- The optional Docker-host collector: skipped (owner's choice). The lab has no Docker hosts to
  verify against. The checklist item stays open as optional.
- No `service_new` event: discovery logs what it adds. The first pass on a lab would otherwise be
  dozens of events. Revisit with M6 rules if wanted.

### Live updates
`/api/stream` gets a `checks` message after every round that ran a check. The services page (and a
device page that has services) refetches on it. `service_down`/`service_up` arrive as ordinary
`events` messages.

## Consequences
- Rackward now opens TCP connections to guests on ~80 ports once a day per guest. That's a light,
  local scan of machines the user's own hypervisor reports. Users who don't want it set
  `services.discover: false` (documented in the setup guide).
- Services behind NAT show up where they're reachable. In the lab, some guests sit on a LAN
  behind a router VM, so their forwarded ports show up as services of the router VM.
- VM services need the VM's IP. That comes from the guest agent (if running) or from a controller's
  client list. A VM with neither has no services until one appears.
- New dependency: `github.com/prometheus-community/pro-bing` v0.9.1 (planned in `dependencies.md`).
  It pulls in `golang.org/x/net` v0.62.0.

## Amendment (2026-11-21, M6b): removing a discovered service
Found live: after a route into a router VM's LAN was added, the router's port forwards (which matched on
port only) answered for **every** address on that LAN, so discovery created checks for ports that only
reached another guest through the forward. The fix is in the router (forwards limited to its own WAN
address, `src_dip`), but the phantom services would have stayed forever, failing ("discovery only adds").
So a discovered service can now be **removed** (`DELETE /api/services/{id}`, Services page → *Remove*):
the service, its check, results and rollups go. Discovery adds it back only if the port answers on that
device's next probe. Services from `services.manual` can't be removed this way (409: edit the config).

