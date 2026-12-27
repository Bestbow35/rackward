# 0050 — Next milestones: API tokens, metrics, Home Assistant, linked notes, MCP (M27–M31)
Status: proposed
Date: 2026-12-02
Amends: 0022 (`/metrics` and Home Assistant leave *Later*; the MCP server it dropped is reopened, read-only)

## Context
On 2026-12-02 the owner asked for a review of a similar open-source homelab tool (a diagram you draw yourself, with a
network scanner, imports, status checks and a documentation space) to find what would really help Rackward. Most
of it Rackward already does automatically: discovery, cabling, racks and patching, floor plans, status checks,
versioned notes, a public read-only view (M25). The ideas that fit are about using Rackward from outside the
browser and about notes. Its bug tracker also gave three fixes, made the same day: a merge by address now needs the
MACs to agree, MACs written without leading zeros are read, and every release's database is upgraded in the tests.

What stands in the way today: `/api` accepts only a browser session, a trusted proxy's header, or nothing (`auth:
none`). A dashboard, Prometheus, Home Assistant or an AI client has no way in short of turning login off.

## Decision
Five milestones, built one at a time in this order. Each one gets its own decision record when it's built, as before.

| # | Milestone | Why here |
|---|---|---|
| M27 | **API tokens + a summary endpoint** (and the gethomepage widget) | Every other integration needs a way in |
| M28 | **`/metrics` (Prometheus) + Home Assistant** | Was on 0022's *Later* list; needs M27's tokens |
| M29 | **Notes: links, backlinks, review dates, export** | Makes M22's notes a documentation space that stays current |
| M30 | **Small wins**: a switch to turn checks off, device inventory export, (optional) mDNS names | Cheap, asked for by people who run other monitoring |
| M31 | **Read-only MCP server** | Reopens 0022's dropped item; last, so it can be dropped alone |

Rules for all five:
- **Tokens read, never write.** A request made with a token is refused on anything but `GET`, on account and
  session routes, and on actions (0023 stays: actions need a login and a confirm dialog). A token's scopes say which
  part it reads: `read` (an allow-list of API routes), `metrics`, `mcp`. Shown once, stored as a SHA-256, revocable,
  last use recorded. Sent only as `Authorization: Bearer`, never in a URL. No token exists until someone makes one.
- **No secrets through any of it.** Nothing a token reads, `/metrics` included, may contain a stored secret: a test
  seeds known secrets (source credentials, alert target URLs) and scans every token-readable response for them.
- **Current state only** (principle 6). `/metrics` exposes what Rackward knows now; history is Prometheus's job.
  Series stay bounded: one per device, service, link, UPS, disk, certificate, collector.
- **Stdlib first.** The Prometheus text format and MCP's JSON-RPC are small enough to write by hand; a library only if
  the milestone's decision record shows it clearly saves work (`docs/dependencies.md`).
- **The MCP server is read-only by construction**: `internal/mcp` may not import `internal/actions` or reach a write
  route (an import test, like the collectors'). It answers from the store with the data the UI shows. Whatever an
  AI client reads goes to that client's provider; the token page says so.

Not taken, and why:
- Zigbee / Z-Wave imports: the owner's call (2026-12-02).
- A network scanner (nmap) with an approval queue: discovery comes from sources (plan §1); scanners need root or raw
  sockets, and theirs filed the same host twice.
- Its own OIDC login: `auth: proxy` already puts Authelia, Authentik or oauth2-proxy in front (decisions 0001, 0009).
  *Changed by decision 0146: people can sign in with such an app directly.*
  Reopen if people ask.
- Hand-drawn canvas features (zones, groups, text boxes, several canvases, themes): the map is discovered, not drawn.
- A public read-only view: M25's share links.
- Several addresses per device: already there (`address` table, the device page lists them all).
- A native Home Assistant integration (a separate Python repository for HACS): stays on *Later*; M28 ships a
  `rest:` configuration instead.

## Consequences
- Tokens are the first way into the API that isn't a person in a browser. Keeping them read-only means a leaked
  token shows the lab but can't change it, and no external client can overwrite what someone edits in the UI.
- 0022's *Later* list becomes: lab score · plugin SDK · native Home Assistant integration · Omada, ESXi, k3s,
  Tailscale/Headscale collectors.
- The build-all-then-test rule holds: each milestone ends at `make lint` and the race tests; its live checks go to
  `lab/pending-live-checks.md`. These milestones don't block the live checks still open for M14–M26.
- The demo grows with each one (a demo summary, linked demo notes, MCP answers from the demo lab).
