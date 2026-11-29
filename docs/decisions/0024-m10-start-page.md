# 0024 — M10: the start page, and how apps are recognised
Status: accepted
Date: 2026-11-23
Amends: 0011 ("nothing is guessed from a port"), plan §11 (adds a Home screen)

## Context
M10 (decision 0022) asks for a start page built from discovered services: name, icon, URL, live status,
grouped, with no config written by hand. Discovery (0011) records only ports: a service is `HTTP :8989`.
To show "Sonarr" with Sonarr's icon, Rackward has to recognise the app.

What the lab's 35 web services answer with (2026-11-23):
- Most apps answer `/` with a redirect to `/login` (Radarr, Prowlarr, Grafana, Seerr) or `/web/` (Jellyfin);
  the title is on the page the redirect leads to.
- Some answer only `401`: Sonarr with `WWW-Authenticate: Basic realm="Sonarr"`, Plex with `X-Plex-Protocol`.
- Some send JSON: FlareSolverr `{"msg": "FlareSolverr is ready!"}`.
- Some have no `<title>` at all (Immich's server-rendered shell) but name their icons.
- Every Linux guest with node_exporter shows a `Node Exporter` page: a metrics endpoint, not something to open.
- A router VM forwarding ports shows the same \*arr apps a second time (0020).
- Proxmox guests are usually named after their app (`sonarr`, `grafana`, `immich`).

## Decision
- **Recognised from what the app answers, never from a port alone** (0011 holds). `internal/home` reads
  each web service's page: `GET /`, following up to 3 redirects **on the same host** (any port or scheme).
  It never contacts any other host: an icon or redirect pointing elsewhere is ignored.
- **Fingerprints** (`home.Apps`, ~200 common homelab apps): title, auth realm, headers, body markers and
  redirect paths, matched in that order. Each app has a name, a category and optionally a launch path
  (Plex → `/web`). Unknown apps are named by their page title when it's a real name (stop-list: "Login",
  "Bad Request (400)", "Index of /"…), else `<guest> · HTTP :<port>`.
- **The guest's name is a fallback**: a guest named like a known app (`sonarr`, `sonarr-4k`), with exactly
  one web service the page didn't identify, is that app.
- **Icons are the app's own**: from `<link rel="apple-touch-icon|icon">` (largest first), then `/favicon.ico`,
  on the same host, ≤ 128 KiB, image types only (PNG, SVG, ICO, WebP, GIF, JPEG). No logos are bundled, so
  no trademark or licence questions. Apps whose every path needs a login get a colored letter tile.
  Icons are served from Rackward (`/api/home/icon/{key}`) with `Content-Security-Policy: sandbox` and
  `nosniff`, so an SVG with a script can't run in Rackward's origin.
- **Metrics endpoints are hidden by default** (Node Exporter, cAdvisor, a bare `ok`): listed under
  "Hidden", one click to show.
- **Port forwards fold** with 0020's rule: a device that answers as two or more different known apps, each
  of which answers on exactly one other device on the same port, is a forwarder; its tiles fold into the
  others as "also via <router>".
- **Sources' own web UIs are tiles too** (Proxmox, TrueNAS, UniFi, MikroTik, SwitchOS): their address from
  the source settings, the app from the source kind, status from the source's last run. Physical devices
  aren't probed (0011 unchanged).
- **One tile per app per device**: HTTPS with a verified certificate beats HTTPS, which beats HTTP; then the
  lowest port. The others show as "also on :80".
- **When**: a loop reads services that are new, whose target changed, or were read more than 24 h ago,
  8 at a time, 5 s per request, 10 s per service. `services.identify: false` turns it off (tiles then use
  the service and guest names). TLS follows the service's check (`insecure` as discovery found it) or the
  source's `insecure` setting.
- **Store** (migration `00018`): `web_ident` (one row per service or source: app, title, final URL, icon,
  read time) written only by the home loop; `home_tile` (the user's name, category, hidden, pinned,
  position, and links added by hand) written only by the API; `ui_setting` (the default page). Discovery
  never touches `home_tile`, so a rename or hide is never overwritten.
- **Page** (`#/home`): search, groups by category or by host, live status and 24 h uptime, edit mode
  (rename, hide, pin, move, add a link), and "Make this my start page" (stored on the server, so every
  browser opens on it). The map stays the default until the user picks the start page.

## Consequences
- Rackward sends a few more GETs to each web service once a day (the page, its redirects, one icon).
- A recognised app is only as right as its fingerprint; a wrong guess can be renamed, and the rename sticks.
- Apps behind basic auth (Sonarr, Radarr with basic auth) get the right name but a letter tile.
