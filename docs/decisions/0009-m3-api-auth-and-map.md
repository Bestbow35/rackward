# 0009 — M3: login, API shape, live updates and the map
Status: accepted
Date: 2026-11-21
Settles: 0001 D3 (auth), D6 (npm), D7 (layout storage)
Amended by: 0112 (the map's look, cables and layout)

## Context
M3 adds the first real UI: a REST API, a live stream and a topology map (plan §10–§12). Three
open decisions were due (0001 D3, D6, D7). The plan also doesn't say which devices belong on
the map, how bonds are drawn, or how "the map matches the lab" is checked.

## Decision

### Login (D3)
- `server.auth`: **`password`** (default) | `proxy` | `none`. These are flat keys in `server`, so
  `RACKWARD_SERVER_*` env vars work for all of them.
- `password`: one admin password, stored only as a **bcrypt** hash (`server.admin_password_hash`,
  made with `rackward hash-password`). `serve` refuses to start without one. *(Amended by 0027: without
  one, the first visitor creates the account in the UI.)* Other commands
  (`probe`, `links`, `cycle`) don't serve the UI and don't need it.
  - Sessions are random 256-bit tokens, kept **in memory** (TTL `server.session_ttl`, 7 d).
    A restart logs everyone out. That's acceptable for one admin, and it avoids storing a
    signing key. Capped at 256 sessions. *(Amended by 0061: sessions are also kept in the database,
    by the token's hash, so a restart no longer logs anyone out.)*
  - Cookie: `HttpOnly`, `SameSite=Strict`, `Secure` when `base_url` is https or the request came
    over TLS. Plain-HTTP LAN installs can't use `Secure`.
  - 5 failed logins per client address in a minute → 429 for the rest of that minute.
- `proxy`: the user name comes from `server.proxy_header` (default `Remote-User`), and only on
  requests from `server.trusted_proxies` (default loopback).
- `none`: logged as a warning. The committed sample config uses it on 127.0.0.1 only.
- An unknown or empty mode locks `/api` (secure default for code that builds `api.Deps` by hand).
- Open without login: `/healthz`, the static UI, `GET /api/session`, `POST /api/login|logout`.
- CSRF: Go's `http.CrossOriginProtection` refuses cross-origin non-GET requests, on top of
  `SameSite=Strict`. A strict CSP (`script-src 'self'`; inline *styles* only, needed by React Flow).
- New dependencies: `golang.org/x/crypto` (bcrypt) and `golang.org/x/term` (no-echo prompt).

### API (M3 part of plan §10)
`GET /api/topology`, `/api/devices` (`?kind=&q=&present=&guests=`), `/api/devices/{id}`,
`/api/events` (`?limit=&before=&after=&device=&kind=`), `/api/collectors`, `/api/stream`;
`PUT /api/layout`; `POST /api/scan`. Responses are explicit DTOs (`internal/api/inventory.go`),
not the internal structs. `/api/collectors` and `/api/scan` were pulled forward from the plan's
list: the scheduler already had `Trigger()`, and the map check needs collector kinds.

### Live updates
- `/api/stream` is Server-Sent Events: `hello` on connect, `events` (a batch of saved events,
  SSE `id` = last event ID) and `cycle` (after **every** cycle, events or not, so the map
  refreshes speeds and last-seen too). A new scheduler hook `Done(*Cycle)` feeds `cycle`.
- On reconnect the browser sends `Last-Event-ID`, and the server replays events it missed.
- A client that falls 32 messages behind is dropped. It reconnects and catches up the same way.
  At most 64 streams. A stream closes when its session ends (checked every 25 s ping).
- The UI refetches `/api/topology` on each message, rather than patching state from events.
  At homelab scale the payload is small, and the map always shows exactly what's stored.
- Changed nodes flash for 20 s. A node "changed" when its status, presence or guest counts differ
  between two fetches, or one of its links appeared, vanished or changed state. Events about things
  that aren't nodes (a VM) still highlight the right node (its host).

### What the map shows
- Every non-guest device **except clients**, plus clients that have a cable (an FDB/LACP link).
  Wi-Fi phones and laptops would otherwise bury the infrastructure. Gone infrastructure stays,
  greyed out. **Guests are not nodes**: their host shows "running/total guests", and the side
  panel lists them.
- Links: every stored link between shown devices, up or down. Members of one bond/LAG are drawn
  as **one edge** (`×2 · 20G`). The side panel lists each member cable. Line style by evidence:
  solid LLDP, dashed inferred (LACP, MAC table), dotted manual. Thick at ≥ 10 G. Red when down.
- A link's speed is the slower end's port speed. A bond end counts the sum of its up members.

### Node positions (D7)
- Server-side `layout(device_id, x, y)` (migration `00003`), written only through
  `PUT /api/layout`, never by discovery. Deleting a device cascades.
- A device with no saved position is placed automatically, **and that position is saved at once**,
  so a refresh never moves anything. With nothing placed yet: a tree from the router, one tier per
  hop. A device's end hosts go in a 4-wide grid under it, and cable-less devices in a small grid
  beside the tree. Later arrivals go in the first free slot under a placed neighbour.
  "Re-arrange" redoes the whole layout on request.

### Frontend (D6)
- `npm` with a committed `package-lock.json`. Exact versions, each ≥ 14 days old
  (`docs/dependencies.md`). So `@xyflow/react` is **12.12.1**, not 13.0.x (4 days old, new major).
- `web/placeholder/` is gone: `make web` always builds the React app (`npm ci && npm run build`).
  CI already installs Node when `web/package-lock.json` exists.
- `make web-dev` runs Vite on :5173 and proxies `/api` to a local `serve`.

### "The map matches the real lab"
The map is graded with the **M1 answer key**. `internal/gate/map_test.go` rebuilds a
`correlate.Result` from what the API serves (`/api/collectors`, `/api/devices`,
`/api/devices/{id}`, and the links in `/api/topology`) and runs `gate.Compare`, plus map-only
checks: one node per device, no guest nodes, every key device has a node.
`TestFixtureMap` does this in CI on a stored cycle of the scrubbed recordings. `TestLabMap` /
`make map-check` grades a running server against the gitignored `lab/expected-topology.yaml`.

## Consequences
- A restart logs the admin out (in-memory sessions). Revisit if it annoys anyone. Persisting
  sessions would need a key or a table.
- Behind a reverse proxy in `password` mode, every client shares the proxy's address for the login
  rate limit. That's acceptable for one admin. Use `proxy` mode there.
- Clients without a cable aren't on the map. They're still in `/api/devices`. A device list or
  search screen can show them later.
- Upgrading to `@xyflow/react` 13 is a separate change that needs its migration notes.
