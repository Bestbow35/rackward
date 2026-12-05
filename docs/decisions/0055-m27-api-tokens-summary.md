# 0055 — M27: API tokens and the summary endpoint
Status: accepted
Date: 2026-12-04
Builds on: 0050 (the five rules for M27–M31), 0009 (auth), 0023 (actions need a login)

## Context
Until now `/api` accepted a browser session, a trusted proxy's header, or nothing (`auth: none`). A dashboard widget,
Prometheus, Home Assistant or an AI client had no way in short of turning the login off. Decision 0050 set the rules; this
record is how M27 keeps them.

## Decision
**A token is a secret the owner makes once.** `rwt_` + 32 random bytes, base64url, shown once in the response to
`POST /api/tokens` (`Cache-Control: no-store`). `api_token` (migration 00040) holds only its SHA-256, a 4-character hint
(the last characters, to tell tokens apart), the scopes, who made it and when, an optional expiry, the last use (when and
from where, written at most once a minute per token) and when it was revoked. Revoking keeps the row, so the page can show
what was revoked. Up to 50 live tokens; names are unique among live ones.

**Only the `Authorization: Bearer` header.** Any query value that starts with `rwt_` is a 400 before anything else, even
with a good login: an address ends up in proxy logs and browser history. In `password` and `proxy` modes a request with a
Bearer header is *only* a token request: a bad token is a 401 and is never quietly turned into a cookie login. Other
`Authorization` schemes (a proxy's Basic login) are not ours and pass through. In `proxy` mode a token works from any
address (a dashboard doesn't come through the proxy). With `auth: none` a Bearer header is ignored, nothing is asked for,
and tokens can't be made (the page says so).

**Read-only, and default-deny.** A token request is refused with 403 unless it is a `GET` on a route in `tokenRoutes`
(`internal/api/tokens.go`) whose scope the token holds. HEAD, OPTIONS and every write are refused, actions included. The
list is an allow-list: a new route is closed to tokens until someone adds it, and `TestTokensNeverWrite` walks every route
the server registers (the server's `build` returns the list). Left off the list on purpose: sessions, accounts, tokens;
sources, media apps, alert targets and rules (credentials, addresses); notes, attachments, the DR document and config
backups (what people typed, and device configs hold secrets); logs; share links; actions; settings; the live stream; the
catalog and port pages (they may fetch from the internet); the port map, labels and showcase (downloads, not data). A
refused write is logged (`token_refused`, warning) with the token's name; a refused read is not.

**Scopes.** `read`, `metrics` and `mcp` are the names 0050 fixed. Only the ones whose routes exist can be given out
(`tokenScopes`): `read` now; M28 adds `metrics` and M31 `mcp`, each with its own routes in the same table.

**Bad tokens are counted apart from bad passwords.** They go through the same limiter (5 a minute per client address, then
429 for the rest of it) but under their own key, so a dashboard with a stale token can't lock the owner out of the login page
from the same address. Failures and blocks are in the log (`token_failed`, `token_blocked`). Creating and revoking are logged
by name (`token_created`, `token_revoked`, notice, with who and from where); the secret is never in a log entry.

**`GET /api/summary` (`"v": 1`).** Counts only, built from the same functions as the pages (so they agree):
- `devices`: present, not guests, not clients; up / down / unknown add up to total. `guests`: total / running, apart,
  because a stopped VM is on purpose as often as not.
- `services`: switched-on checks, up / down / unknown (total), paused apart.
- `alerts`: `open` = incidents not resolved (the Alerts page's count); `recovering` = those whose root cause has cleared.
  *Incidents have no severity*, so 0050's "open alerts by severity" is by state instead.
- `updates`: available (versions behind) and vulnerable. `exposures`: `fix` (the page's red) and `check`.
  `backups`: `failing` (newest copy failed, or the last good one too old) and `missing` (in no job).
  `certificates`: `expiring` within 14 days, expired ones included, and `expired`.
- `scan`: the newest source read, how many sources, how many failed and their names (not their errors).
- `missing`: the parts that couldn't be counted (no store behind them), so a 0 is never mistaken for "all good".
Fields are only ever added; removing or renaming one makes `v` 2.

## Consequences
- A leaked token shows the counts and the lab's pages, and can't change anything or read what people wrote or what
  holds a credential. `TestNoSecretsThroughTokens` plants source credentials, an alert target URL, the account and config
  password hashes and a recovery hash, and reads every route a token may: none comes back.
- Revoking works on the next request: the token is looked up in the database each time (one indexed read); only the
  last-use write is throttled.
- The allow-list grows with the product: each later milestone (metrics, MCP) adds its routes and a scope, with the same
  walk over every route.
- Not done here: a CLI to make tokens (the Settings page does it), per-token route lists (scopes are coarse on purpose),
  token use in the log (a dashboard polling every 30 seconds would drown it; the last use is on the token's row).
