# 0067 — Media, books and download widgets as built (M33)
Status: accepted
Date: 2026-12-08
Amends: 0066 (Unraid's GraphQL read moves to the stricter check below)

## Context
M33 ports 46 more Homepage widgets (decision 0065): media servers, reading apps, torrent and Usenet clients. Several
of them read through requests a path-only allow-list can't tell from a write:

- GraphQL (Stash, Suwayomi; Unraid from M32) uses one path for queries and mutations.
- ruTorrent (`action.php`), Tdarr (`/api/v2/cruddb`), Unmanic (`pending/tasks`) and Komga 1.20+ (`series/list`)
  read with a POST to a path that also writes.
- xTeVe names its command in a `{"cmd": …}` body.
- JDownloader talks to my.jdownloader.org: a session ID is part of the path, and the body is encrypted.

## Decision
- **The guard checks bodies, not just paths.** `httpx` gains:
  - `AllowBody`: "METHOD /path body", the request passes only with exactly that body (ruTorrent `mode=list`, Tdarr's
    statistics read, Unmanic and Komga's empty search `{}`).
  - `RPCNames` names a GraphQL request `query` when it holds no mutation or subscription (outside strings and
    comments; block strings are refused), else `mutation`; and a `{"cmd": "x"}` body `cmd x`. Stash, Suwayomi and
    Unraid allow `query` only, so a mutation is refused before it leaves.
  - A `*` in an `AllowWrite` entry matches within one path segment (`path.Match`), for JDownloader's
    `POST /t_*/downloadsV2/queryPackages`: the call is named by the path, the body is encrypted.
  - `TestAllowListsAreReads` lists every new entry by name.
- **JDownloader is an internet widget.** It reads through my.jdownloader.org as Homepage does (the local API is off
  by default and undocumented). Sign-in and the device list are GETs (MyJDownloader takes both); the package list is
  the one POST. It's marked `Internet`, and with no source to borrow it can't be added until M34's switch. The session
  is kept between reads and hidden from errors.
- **Writes Homepage does are left out**: Emby's and Jellyfin's pause / unpause buttons.
- **Same answers, safer transport**, where the app allows it:
  - Keys as headers instead of in the URL: Bazarr, Lidarr, Readarr, Emby, Stash.
  - Jellyfin always reads the current paths (`/Sessions`, `/Items/Counts`) with the `MediaBrowser` header, so
    Homepage's version setting isn't needed.
  - Navidrome takes the password and makes a fresh salted Subsonic token for each read (Homepage asks for a token
    and salt). The password isn't sent.
  - Medusa's v1 API takes the key in the path; errors shown on the card hide it.
  - Transmission is read at `/transmission/rpc` only, so the guard can check it; a changed `rpc-url` isn't read.
  - BookOrbit logs in again rather than use its refresh call; pyLoad 0.4's `statusServer` read is allowed by path
    (its old API names each call in the path).
- **Lists.** Now playing (Jellyfin, Emby, Tautulli, Tracearr, Navidrome), and queues with progress (Deluge,
  Transmission, Flood, ruTorrent, Download Station, SABnzbd, NZBGet, JDownloader, Dispatcharr's active streams).
  Homepage shows these only when switched on; here they're fields like any other. Each list's length is set in the
  editor (*Rows in lists*, 3–50); an empty list shows "none".
- **Homepage's defaults** are kept: the media servers show now playing (and the playing count) by default, their
  count blocks are optional.
- **Download Station can borrow the Synology source**, like DiskStation.
- **Demo**: Tautulli runs beside Plex on the demo's media guest, so now playing shows in `--demo`.

## Consequences
- The guard can now tell a read from a write on GraphQL and fixed-body APIs, which it couldn't in M32 (Unraid's
  `POST /graphql` passed any body).
- The live checks wait for the final test pass (`lab/pending-live-checks.md`).
