# 0005 — TrueNAS collector uses the JSON-RPC WebSocket API
Status: accepted (client library and connection handling amended by 0016)
Date: 2026-11-21

## Context
Plan §2: "TrueNAS: newer releases are moving from REST v2.0 to a JSON-RPC WebSocket API.
Check which your version supports." Checked against TrueNAS **25.10.3**:
- `GET /api/versions` (anonymous) lists the JSON-RPC API versions served (v25.04.0 … v25.10.2).
- REST `/api/v2.0/core/ping` answers anonymously, but **every authenticated REST call with an
  API key returned 403** (empty body) — even for a user with the Read-only Administrator role.
- JSON-RPC 2.0 over `wss://<host>/api/current`: `auth.login_with_api_key` → true; then
  `auth.me` (shows roles), `system.info`, `interface.query`, `pool.query`, `disk.query` all work.

## Decision
- The `truenas` collector speaks **JSON-RPC over WebSocket** by default (`api: jsonrpc`;
  `auto` = JSON-RPC, falling back to REST only for releases that predate it).
- Pin the endpoint version where possible (`/api/v25.10.2` style) rather than `/api/current`,
  so a TrueNAS upgrade can't silently change response shapes; log a warning when the
  pinned version is no longer listed by `/api/versions`.
- Go has no stdlib WebSocket client: add one small, maintained library at M7
  (candidate `github.com/coder/websocket`; verify current state then, per plan §2).
- Read-only check at startup: call `auth.me`; warn if the key's roles include anything
  beyond `*_READ` / `READONLY_ADMIN`.

## Consequences
- One persistent connection per TrueNAS host, re-authenticated on reconnect; every call
  carries a context deadline (plan §14).
- Fixtures record JSON-RPC result payloads per method, tagged with the API version.

## Amendment (2026-11-27)
TrueNAS 25.10.8 still lists v25.10.0–.3 but answers `interface.query` on them with "Failed to JSON serialize server
message"; v25.10.5 (its newest) and `current` work. `v25.10.5` is now the newest known version, and when the server
refuses a required read on the pinned version, the collector retries on the newest served one and logs a warning:
a pinned version can break too.
