# 0127 — Requests made in the media server itself

Date: 2026-12-23
Status: accepted
Amends: 0012 (requests come from Seerr), 0094 (which cards the diagram has), 0126 (Tofa)

## Context

Tofa has what Overseerr does built in: people ask for a title in it, an admin approves, and it passes the request to a Radarr or Sonarr, or keeps it in a
list for someone to add by hand. Someone with only Tofa has no Seerr, so the Media page had no requests to follow. A read-only API key gets the list of
requests, but not which Radarr and Sonarr Tofa uses.

## Decision

- **An app says whether it takes requests** (`AppState.TakesRequests`, `media_app.takes_requests`): Seerr always, Tofa when `requests_available` is true. While it is
  down, what it last said counts.
- **One app on two cards.** The first card of the diagram stands for every app that takes requests, the last for every media server, so Tofa is at both ends
  of the route. With a Seerr beside it the first card is called *Requests*.
- **Tofa without Radarr and Sonarr is one card.** A second one would be joined to nothing. Its requests are held at that card, which says what waits for approval.
- **The newest requests are followed** (`media.requests`, 50), as with Seerr. Tofa gives the whole list at once; the rest is dropped before it is kept.
- **The Radarr and Sonarr on the page are asked who has the title** (`/api/v3/movie?tmdbId=`, `/api/v3/series?tvdbId=`), only for requests that are approved and not
  there yet. The address Tofa gives with a request narrows it to one app when it matches. In several: the one downloading it, else the first. From there on a
  request goes through the stages a Seerr request does, and its download isn't listed again as found by Radarr.
- **An app that doesn't answer is not a no.** Then the request stays where it was; a Radarr that is down holds it up, as for a Seerr request.
- **Someone has to add it: never stuck.** Approved, in no Radarr or Sonarr on the page, and Tofa doesn't say it passed it on: that is how Tofa works without
  them, for as long as it takes. Such a request is marked `waits`, has its own group with the reason, and no dot runs on the diagram. If Tofa says it passed it on
  and it isn't there, the usual limit applies.
- **Tofa's own words** for one it couldn't pass on: `failed` is stuck at once, with its message; `retrying` says when it tries again.
- **Tofa's "available" is enough**: it is the server that plays it.
- **IDs:** Tofa's are UUIDs, a request's is a number here and in the page's addresses. The first 52 bits of the UUID's SHA-256 are used: always the same, and
  exact in a browser.
- **Privacy:** who asked, for whom it was filed and why it was declined are dropped before anything is kept. Of the Radarr's address only host and port stay: the
  rest names the title.
- **A key that may not see the requests** gets a note on the app, and no Requests card: an empty one would say that nobody asked.

## Not done, and why

- **Approving or declining from Rackward:** it only reads (decision 0023 has the rules for actions).
- **A line from Tofa to Radarr is drawn when both are there**, though Tofa doesn't say that it uses that one. With a Tofa that takes requests, no line from the
  first card is left out for being "not connected" either.
- **Seasons:** Tofa's requests are by season. A show is followed as a whole, as with Seerr.
- **4K:** Tofa says whether a request is for 4K, not which Radarr takes those. With two that have the title, the one downloading it is shown.

## Consequences

- Written from the published API description (0.14.0) and checked against a stand-in. Requests need Tofa's Supporter plan, so only a user can try the real thing
  (`lab/pending-live-checks.md`).
- One request more per round for each title that is on its way, to each Radarr or Sonarr that may have it.
- Another media server that takes requests itself needs its own reader, and nothing on the page.
