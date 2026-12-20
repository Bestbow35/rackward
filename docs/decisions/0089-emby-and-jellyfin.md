# 0089 — Emby and Jellyfin on the Media page

Date: 2026-12-19
Status: accepted
Amends: 0012 (the app kinds), 0046 (the comparison), 0087 (the wording)

## Context

A user asked for Emby. The Media page only knew Plex as the place where things are watched; Emby and Jellyfin were
Home widgets. In selfh.st's 2026 survey (6,221 answers) 64% stream with Jellyfin, 25% with Plex and 3% with Emby.

It was also wrong without Plex: a request became *available* only when Plex confirmed it, so on any other stack every
finished request stayed at "Being added to Plex" and counted as stuck after an hour.

## Decision

- **Two new kinds, `emby` and `jellyfin`,** in the place Plex has: state and version, libraries, how many are playing, the
  item behind each request, whole libraries for *Library & storage*, the comparison with Radarr and Sonarr, detection
  (`/System/Info/Public`, no key sent), update lookups, and lending their key to the Home widgets. One implementation
  (`internal/media/mediabrowser.go`): both answer the same API.
- **What differs:** Emby's paths are under `/emby` (added whether or not the address has it), its key goes in
  `X-Emby-Token`, and its libraries are at `/Library/VirtualFolders/Query`. Jellyfin reads the key from
  `Authorization: MediaBrowser … Token="…"`; the older headers are a legacy option there.
  Emby also leaves a title's year out unless asked (`Fields=ProductionYear`), which its API reference doesn't say.
- **Matching:** Seerr says which server it uses (`/api/v1/settings/jellyfin`, for both; its copy of the key is dropped at
  fetch time) and the item behind each request (`jellyfinMediaId`). Overseerr has no such page: a 404 is expected.
- **Episodes without a file** (`LocationType: Virtual`) are left out by Rackward: Emby's current API has no filter for it.
- **No media server to ask** (none set up, or not the one Seerr uses): Seerr's own *available* is taken. A request parked
  by the old behaviour becomes available without an event, so an upgrade doesn't announce dozens of old titles.
- **The page names the server there is.** With more than one kind the last card lists them and the tile says
  *Streaming*. Folder cards show the fullest server's count, since two servers usually share the same folders.
- **Privacy:** `/Sessions` also says who watches what. Only whether something plays is kept.
- A library without a type ("mixed") counts as one of movies and one of shows.

## Not done, and why

- **The names `plex`, `missing_in_plex`… in the API** stand for any media server: renaming them changes nothing a user sees.
- **The demo** keeps Plex.
- **Other media apps** (SABnzbd, Bazarr, Lidarr and Navidrome, Tdarr…): later, each on its own.

## Consequences

- The keys are admin keys, as for every app here: GET only.
- Detection, keys, libraries, the comparison, scans and the streaming count were checked on a real Emby 4.10 and Jellyfin 12.4; following a
  request needs a Seerr that uses one of them and was only checked against stand-ins (`lab/pending-live-checks.md`). Emby versions before `/Library/VirtualFolders/Query` show no libraries.
