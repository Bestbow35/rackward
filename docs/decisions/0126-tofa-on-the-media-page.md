# 0126 — Tofa on the Media page

Date: 2026-12-23
Status: accepted
Amends: 0012 (the app kinds), 0046 (sizes in the comparison), 0089 (the media servers)

## Context

A user asked for Tofa, a media server. It is closed source and in beta; its API is published as an OpenAPI description (read at version 0.14.0).
Its API keys can be read-only, and for each admin read the description says whether such a key may call it.

## Decision

- **A new kind, `tofa`,** in the place Plex, Emby and Jellyfin have: state and version, libraries, how many are playing, the last scan, the whole
  library for *Library & storage* and the comparison with Radarr and Sonarr, detection, and a Home widget of Rackward's own.
- **A read-only key is what the setup asks for.** `tofaReads` lets nothing but the seven reads used here leave, as `absReads` does for Audiobookshelf.
- **What a read-only key isn't promised is optional.** Now playing, the update notice and a running scan are done without when Tofa answers 403 or 404, with no
  warning. A refused running scan isn't asked for again for 30 minutes; the list of finished scans stands in for it.
- **Detection** by `/api/v1/auth/status`, which answers without a key with three fields nothing else has. The version comes from `/api/v1/health`.
- **The library is its list of files**, grouped by title. Files Tofa marks unavailable don't count; an episode in two versions counts once.
- **IDs.** The description doesn't say whether the TVDB and IMDb IDs beside an episode are the episode's or the show's. They are taken for the show's only when at
  least two different episodes carry the same one; the TMDB ID is the show's (the episode's has a field of its own).
- **Sizes are per library.** Tofa gives none per title, so the libraries' own sizes are used. A mixed library doesn't say how much of it is movies: then no
  size is shown, instead of one that is too small.
- **Updates:** Tofa publishes no list of releases that can be looked up, so its own word is shown as a note on the app.
- **Privacy:** who watches what, on which device and from where is dropped before anything is kept. Only the number of sessions stays.
- **A Seerr never means Tofa:** it can't check one, so a request isn't held back waiting for a Tofa to show it.

## Not done, and why

- **Requests made in Tofa itself:** the next step, on its own.
- **An icon:** the icon set has none. The card shows *Tf*.
- **Live TV viewers** aren't counted as playing: the description lists them apart and doesn't say whether they are in both lists.
- **The demo** keeps Plex.

## Consequences

- Written from the published description and checked against a stand-in that answers as it says. No real Tofa has been read yet (`lab/pending-live-checks.md`).
- With a read-only key a running scan may not be seen, so titles Tofa hasn't reached yet can look missing without the page saying why.
- Tofa is in beta: fields can be added at any time, which changes nothing here.
