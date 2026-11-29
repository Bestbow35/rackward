# 0014 — Media apps set up in the app, keys encrypted in the database
Status: accepted
Date: 2026-11-22
Amends: plan §14 "secrets come from env vars or config.yaml" (one exception, below), 0012 (config shape)

## Context
After M6b the owner wanted the media pipeline set up **in the app**: "anyone can just put in API keys and
have a nice dashboard for their media". Until now every source, media apps included, came from
`config.yaml`, with secrets in env vars. That keeps secrets out of the database, but means editing a file
and restarting for every app. The media keys are admin keys (no *arr app offers a read-only one, 0012).

## Decision (owner's answers, 2026-11-22)
- **Media apps can be added, edited, turned off and removed on the Media page** (Set up apps).
  `config.yaml` `media.apps` keeps working: those apps are listed as "config.yaml" and are read-only in the
  UI. A UI app can't take the name of a config app.
- **Keys typed in the UI are stored encrypted** (`internal/secret`): AES-256-GCM, a random nonce per value,
  the app name bound in as associated data (a ciphertext copied to another row doesn't decrypt). The key is
  `RACKWARD_SECRET_KEY` (base64, 32 bytes) or, by default, `secret.key` next to the database, created with
  mode 0600 on first start. A copy of the database alone doesn't reveal the keys. If the key file is lost or
  replaced, the stored keys can't be read: the app is shown as "enter the key again" and isn't read (never
  read without its key).
- **Keys go in, never out:** no API response, page or log contains a key (the UI shows "set ✓"); editing
  without a new key keeps the stored one.
- **Test before save:** `POST /api/media/test` reads the app once (the same GET-only reader as the media
  loop) and reports its version or the error; for Sonarr/Radarr/Prowlarr it checks the app's own `appName`
  against the chosen kind.
- **Suggestions:** Rackward looks at the HTTP services it discovered (M5) and identifies media apps by their
  **public** endpoints, with no key sent: Seerr `/api/v1/status` (commit tag), Plex `/identity`, FileFlows
  `/api/status`, FlareSolverr `/` (Byparr: redirect to `/docs` + `/health`), qBittorrent's web UI title,
  Sonarr/Radarr/Prowlarr `/ping` + their login page. Addresses that are known aliases of a configured app
  (a port forward, 0012) aren't suggested. Suggestions are only offered: nothing is added without a save.
  Cached 10 minutes, 8 probes at a time, 4 s each (Byparr's health check: 15 s).
- **No restart:** the media loop asks the catalog for its apps every round and runs a round right after a
  change. Clients are reused while an app's settings don't change.
- Stored in `media_source` (migration 00008): name, kind, URL, insecure, enabled, the sealed key.

## Consequences
- The database now holds (encrypted) admin keys. Back up `secret.key` with the database, or set
  `RACKWARD_SECRET_KEY`, or the keys must be re-entered after a restore.
- Anyone logged in to Rackward can point it at an app and make it send that app's key there: it's an
  admin feature behind the existing login (single admin, 0009); cross-origin writes are refused.
- Config-file setup stays for people who manage hosts as code.
