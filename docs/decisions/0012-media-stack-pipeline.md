# 0012 — Media stack section: the arr pipeline (new milestone M6b)
Status: accepted (scope 2026-11-21; design confirmed at M6b start 2026-11-21, see "As built")
Date: 2026-11-21
Amends: plan §12 (adds milestone M6b after M6), §1.2 (read-only credentials: an exception)

## Context
After M5 the owner asked for a separate section of the app that monitors the whole media
("arr") stack as one flow: a request in Overseerr/Jellyseerr → Sonarr or Radarr → the indexers
(Prowlarr / Jackett, FlareSolverr / Byparr) → the download client (qBittorrent) → FileFlows →
Plex, plus anything else attached (Recyclarr, Tracearr…). No milestone covers app integrations.
M5 only knows these apps as open ports.

Facts from the lab (2026-11-21):
- Every one of these apps has an HTTP API (Sonarr/Radarr/Prowlarr v3/v1 with `X-Api-Key`,
  Overseerr/Jellyseerr `X-Api-Key`, qBittorrent WebUI login, FileFlows REST, Plex `X-Plex-Token`,
  Jackett/FlareSolverr status endpoints).
- **None offers a read-only key.** An arr API key is a full admin key.
- Most of the apps sit on a separate LAN behind an OpenWrt router VM. From the Rackward host only
  OpenWrt's port forwards reach them (Radarr, Sonarr, Prowlarr, qBittorrent). Jackett and
  FlareSolverr can't be reached at all.

## Decision (owner's answers, 2026-11-21)
1. **What it shows: both.**
   - A **pipeline view**: each stage is a node with its health (app answering, its own
     health/warnings API, queue sizes, failing indexers, stalled downloads, disk space). The
     stages link to the guest/service/host they run on, so the existing map and checks connect.
   - **Request tracking**: recent Overseerr requests, each shown at its current stage
     (requested → approved → searching → grabbed → downloading → importing → processing (FileFlows) →
     available in Plex), with the ones stuck at a stage longer than a threshold flagged.
2. **Credentials: full API keys accepted, GET only.** Same pattern as SwitchOS (decision 0004): the
   keys are secrets (`RACKWARD_*` env / gitignored config). The shared HTTP client refuses every
   non-GET request (the existing `httpx` guard, with an empty allow-list for these collectors). The
   setup guide shows how to create the keys and states the exception plainly. qBittorrent needs a
   login POST for its session cookie. That would be the one allow-listed non-GET, as with RouterOS's
   `monitor-slaves` (decision 0006). Check at M6b start whether it can be avoided (e.g. "bypass
   authentication for clients on localhost/whitelisted subnets", read-only via GET).
3. **Timing: a new milestone M6b, right after M6 (Alerts).** It then gets alerts for free ("downloads
   stalled 2 h", "indexer failing", "request stuck"), and dependency suppression knows that
   "Plex down" is caused by its VM or host being down. M6 is built next, as planned.
4. **Reaching the apps: a route, not code.** The owner adds a route to the OpenWrt LAN via the
   OpenWrt VM's WAN address, plus an OpenWrt firewall rule that accepts only the Rackward host.
   Then every app is reachable directly, and M5's discovery checks them as their own guests'
   services. This is a lab network change, not something Rackward special-cases. Users with other
   layouts configure each app's URL. An OpenWrt port-forward collector is **not** planned.

## Shape (to confirm at M6b start)
- **Discovery stays automatic:** the apps are found as services on guests (M5). The only new input
  is one config entry per app: URL + API key, like any other source (`media:` section or one
  collector kind per app; decide then). Nothing about the lab is hard-coded. The pipeline's
  edges come from the apps' own configuration (Sonarr/Radarr → their download clients and indexers
  via their APIs, Overseerr → its Sonarr/Radarr servers, Prowlarr → its apps), not from names.
- Collectors per app under `internal/collector/<app>/`, each with fixtures and a parser test. They
  report app health and queue items. A new correlation step ties request ↔ arr item ↔ download
  hash ↔ file path ↔ Plex item by the IDs the apps share (TMDB/TVDB IDs, download IDs).
- Light history only (plan §1.6): current state + events (`media_request_stuck`,
  `media_stage_unhealthy`…), no time series.

## Done when (proposed)
The media section shows every stage of the lab's stack with live health. A new Overseerr request
can be followed through each stage until it's playable in Plex. Stopping one stage (e.g. the
download client) shows the pipeline blocked at that stage, and raises one alert, not one per
stuck request.

## Consequences
- Rackward will hold admin-capable API keys for these apps. GET-only enforcement in code and
  secrets outside git limit the risk. Users who won't accept it simply don't configure the apps
  (M5's port checks still cover them).
- The route + firewall rule is a manual lab step (below), outside Rackward.

### Lab step: route into the OpenWrt LAN (owner, any time before M6b)
1. On the Rackward host (narrowest; or as a static route on the UDM-SE for the whole network):
   `sudo ip route add <OpenWrt LAN, e.g. 10.0.50.0/24> via <OpenWrt WAN IP>`. Make it persistent with the host's
   network config.
2. On OpenWrt, allow only the Rackward host from WAN into LAN:
   `uci add firewall rule; uci set firewall.@rule[-1].name='rackward-monitor'; uci set firewall.@rule[-1].src='wan'; uci set firewall.@rule[-1].dest='lan'; uci set firewall.@rule[-1].src_ip='<Rackward host IP>'; uci set firewall.@rule[-1].target='ACCEPT'; uci commit firewall; service firewall restart`
3. Check: `nc -zv <a guest's LAN IP> <its port>` from the Rackward host. M5's discovery then finds the
   apps on their own guests within one rescan (or at the next restart).

## As built (M6b, 2026-11-21)
Owner's answers at M6b start: **add the route** (done: an NM-persisted route on the Rackward host +
an OpenWrt rule accepting only that host), **a `media:` section** (not collector kinds), **qBittorrent
read through its whitelist bypass** (GET only, no password; it was already enabled for this host).
Jackett is not used (owner removed it; Prowlarr covers indexers).

- **Config:** `media.apps: [{name, kind, url, api_key, insecure, enabled}]`, kinds `seerr` (Seerr /
  Overseerr / Jellyseerr), `sonarr`, `radarr`, `prowlarr`, `qbittorrent`, `flaresolverr` (FlareSolverr
  or Byparr), `fileflows`, `plex` (token in `api_key`). `media.interval` (60 s), `timeout` (15 s),
  `requests` (50 newest followed), `stuck_after.{sending, searching, downloading, importing, processing,
  adding, blocked}`.
- **`internal/media`** (not a collector: its data isn't inventory). `Fetch` → `Parse` (pure) → `Build`
  (pure: next state + events) → `store.SaveMedia` (one transaction per round). GET only: the shared
  `httpx` client with an empty write allow-list.
- **Secrets never kept:** every response is decoded into its wire type and re-encoded **at fetch time**,
  so unread fields (download-client passwords, indexer keys) are gone before anything is held or
  recorded. Seerr's copies of the arr API keys become `keyid:` hashes (salted SHA-256, 8 bytes).
- **Two phases per round:** each app's own state (status, health, queues, settings; in parallel), then
  only what the tracked requests need (their Sonarr/Radarr item, their torrents by hash, their Plex item).
- **Edges, from the apps' own settings, never names:** Seerr → Sonarr/Radarr **by API key** (Seerr
  reaches them through a port forward, so addresses don't match), Seerr → Plex by machine ID, *arr →
  download client and → indexer source by host:port, Prowlarr → apps and → proxies by host:port.
  Plus **file evidence**: a file Sonarr/Radarr imported that FileFlows lists, or that a Plex item plays,
  matched by its path relative to each app's root folder (kept 7 days after last seen).
- **Request stages:** pending → (declined) → sending → (unreleased) → searching → downloading →
  importing → processing (FileFlows) → adding (file in place, not playable yet) → available (the Plex
  item has a playable file / episodes). Joined by IDs the apps share: Seerr's `externalServiceId` (the
  *arr item), `serviceId` (which *arr), `ratingKey` (Plex item); the queue's download ID = the torrent
  hash; relative file paths for FileFlows. TV is followed at series level (episodes on disk vs aired).
- **Stuck:** at a stage longer than its `stuck_after`, or an explicit problem (FileFlows failed, import
  blocked, torrent error). Waiting for approval or a release is never "stuck".
- **Blocked:** an app a request waits on is down. Its stage is **held** (not re-guessed from a partial
  picture); after `stuck_after.blocked` (15 min) it counts as stuck too. A single failed read is not
  an outage: an app is down after 2 rounds in a row.
- **Apps on the map:** an app's URL IP is matched to a device address (no DNS), and its port to that
  device's checked service.
- **Events** (`event.subject` added: `app:<name>`, `request:<seerr>/<id>`): `media_stage_down`/`_up`,
  `media_request_stuck`/`_unstuck`, `media_request_available` (notice). First round = baseline (none).
- **Alerts (M6):** apps and requests are nodes of the dependency graph: request → the app at its stage
  (or the app blocking it) → that app's checked service → its guest → host → … Stuck requests at one
  stage group under that stage's app. So a stopped stage is one incident: its port check, the stage, and
  every request stuck behind it.
- **UI:** a Media page: stages in flow order (requests → Sonarr/Radarr → indexers → challenge solvers →
  download → processing → library) with health, figures, issues and edges; requests with a stage
  tracker, "blocked"/"stuck" and their stage history. `GET /api/media`, SSE `media`. CLI `rackward media
  [-record dir] [-replay dir] [-pipeline]`.
- **Fixtures:** `testdata/media/stack/` (scrubbed recording of the lab's stack). The scrubber gained
  `scrub:"path"` (each folder/file name → a label, extension kept, consistently across apps, so file
  matching survives) and `scrub:"root"` (mount folders kept).

Not done: per-episode tracking for TV; Recyclarr/Tracearr (no pipeline role; their ports are checked by
M5); an OpenWrt port-forward collector (not needed with the route).
