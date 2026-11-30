# 0046 — Media: what the apps hold, torrents by state, and NAS storage
Status: accepted (asked for by the owner)
Date: 2026-11-29
Amends: 0012 (what the media apps are read for), 0033 (the TrueNAS dataset query)

## Context
The Media page showed the stack's health and followed requests, but not what the apps hold. The owner asked
for how many movies and series Sonarr and Radarr have and how much room they take, the same for Plex so the
sides can be compared, the size as the NAS counts it (including the downloads folder), more about
qBittorrent's torrents, all of it set up in the app.

## Decision
- **Whole libraries, on their own schedule.** Radarr `GET /api/v3/movie`, Sonarr `GET /api/v3/series`, Plex
  `GET /library/sections/{key}/all` (movies; shows and episodes), paged by 500. Read every 15 min by default
  (5 min to a day, chosen in the app), after an app or setting changes, and on *Read now*; can be switched
  off. A library is read completely or not at all: a failed read keeps the last good one, says why, and is
  tried again within 5 min.
- **Kept per app** (`media_library`, one JSON document: title, year, catalogue IDs, relative paths, size,
  file counts). Nothing else of the responses is kept.
- **Comparison** (`media.Compare`, pure, computed when asked): each Plex server against all Radarrs, and all
  Sonarrs. Matched by TMDB / TVDB / IMDb ID, else by the same file (movie) or folder (series) under the
  root folders; never by title. Lists: downloaded but not in Plex, different episode counts, in Plex without
  a file in the app, only in Plex, listed twice. Plex libraries can be left out.
- **qBittorrent:** every torrent (`GET /api/v2/torrents/info`, replacing the stalled-only filter), counted by
  state, with sizes and save paths, every round. Names aren't read. Stalled and errored torrents mark the
  stage degraded (as stalled ones did).
- **NAS storage** comes from the sources already set up, not from the apps: `model.StorageArea` read with
  health, carried per source like backups. Only what a NAS really reports is a size (revised 2026-11-29):
  - TrueNAS datasets: `used`, `available`, `referenced` (what a mount shows), `usedbysnapshots` summed over
    the children too. `pool.dataset.query` is read on its own, so a failing backup task no longer hides sizes.
  - Unraid: the array and each cache pool have sizes. **A share's `used` is the usage of the array or pool it
    is on**, not its own, so shares are `Unsized`; the figure only tells which one they're on. (The first
    build reported it as the share's size: wrong.)
  - Synology: volumes, and shared folders from `SYNO.Core.Share list` (`share_quota_used`, MiB; btrfs).
    A shared folder read that fails for now reports no storage, so the last reading stays whole.
- **Which area holds what fills in by itself** (owner, 2026-11-29: add a NAS and the view is populated).
  `media.FindStorage` goes from each folder the apps name (root folders, save paths, else Plex library
  folders): an area with the same own size as the disk the app sees there; else matching folder names; a
  dataset further down the path; a share on a size-matched volume or array. With no folders for a kind, a
  conventionally named area. **Two fits are never guessed between** (the user is asked), a folder under an
  unrelated match is a doubt, and an area that only holds a folder of the kind is shown but not counted.
  Apps' folders are kept per app (`media_app.folders`, every round), so this works with library reading off.
- **The user's choice wins:** a category in the settings is manual (empty = none); left out, it is found.
- **No free-space figures on the stage cards** (owner, 2026-11-29): a disk's free space under Radarr read as the
  library's size. A disk under a root folder with less than 5% free is an issue on the app instead (still
  degraded). The download client's card shows the chosen downloads storage as the NAS counts it, or a link to
  choose it.
- Settings are one UI setting (`media`), not `config.yaml`: they're display choices.

## Consequences
- A folder inside a dataset or share, an Unraid share and a Synology shared folder off btrfs have no size of
  their own: the view says so and shows what holds them. The torrent sizes are shown regardless.
- A title imported since the last library read can show as missing in Plex until the next one, or until Plex
  scans it.
- A very large Plex library is many requests per read; the interval can be raised. One round's libraries are
  bounded to 90 s.
- Plex's per-library numbers count entries, so a title listed twice counts twice (and is listed as such).
- Fixtures are synthetic (`testdata/media/synthetic-library`, `testdata/truenas/synthetic-storage`, the Unraid
  and Synology ones). TrueNAS was read live; Unraid and Synology have never been (`lab/pending-live-checks.md`).
- A new NAS source kind must report areas (`TestEveryNASReportsStorage`).
