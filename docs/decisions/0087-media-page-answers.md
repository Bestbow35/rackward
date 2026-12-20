# 0087 — The Media page says what needs a hand, why, and where to do it

Date: 2026-12-19
Status: accepted
Amends: 0086 (layout, trace, tiles), 0046 (wording of the library view)

## Context

A review of the whole Media page, on a stack with dozens of requests on their way:

- The same requests were shown three times: chips, a trace panel and a flat table of every request. The page was four
  screens long (eleven on a phone), and nothing said which of them needed a person.
- Figures were wrong or misleading: the folder cards added Plex's titles to Radarr's, so every movie counted twice;
  Radarr's "stuck" counted everything in its lane; FileFlows said "idle" when its queue can't be read; dots ran the
  whole lane for items that sat in a queue.
- A finished download waiting to be imported said only "1 in the queue". Sonarr and Radarr give the reason in the
  queue answer Rackward already fetches, and it was dropped.
- The diagram's text was about 8 px on a laptop, and a phone had to scroll it sideways.
- The demo had no media apps, so the page couldn't be seen without a stack of one's own.

## Decision

- **One list, grouped by what a request waits for** (`mediaList.ts`, pure; `MediaRequests.tsx`): waiting for approval,
  then what is stuck (furthest along first), then what an app says it can't get on with, then what moves, then what is
  done. Each group says in a sentence what to do and links to the page where it's done (Radarr's queue, Sonarr's
  missing list, Seerr's requests). Six rows, then "Show all". Filters (in flight, stuck, ready, all), a title search,
  and "at this card" from the diagram. The chips and the trace panel are gone.
- **A row opens on its own story:** the steps Rackward saw, what is happening, what comes next, its files, and "Open in
  Radarr" on that title's page. The open row is in the URL, and its route is lit on the diagram.
- **Why it waits:** `statusMessages` of the queue is read (first message) and shown. A new flag, `held`, marks a request
  whose app reports such a problem or whose download is stalled, before it has lasted long enough to be *stuck*. It
  raises no event: the thresholds and alerts are unchanged; the stuck reason now ends with the app's words.
- **The diagram** keeps 0086's shape with larger text on a 1396 × 428 canvas that fills the width. Under 0.68 scale it
  becomes a list of steps (Ask, Find, Download, Store, Watch) with the same cards. Each card has one live figure; its
  badge is only what needs a look, counted at that card. A dot runs on the line its item is on now, at most three per
  line; held and stuck items have none. The lane and line colours have a darker set for the light theme.
- **The lines pulse** while both their apps answer, whatever is on its way: with every item stuck or held there are no
  dots, and a still diagram looked broken. A dot is still always a real item. *Pause motion* stops both.
- **Tiles are the filters** (in flight, stuck, ready to watch) or open the app's details (FileFlows, Plex). FileFlows
  has a tile only if its queue can be read.
- **Links to an app** use its Home card's address, since that is the one the person uses (a name behind a proxy), with
  the app's own base path; without a card, the address Rackward reads it at.
- **Three new fields** on `media_request` (migration `00050`): `manager` (the Sonarr / Radarr app), `manager_path` (the
  title's page there, from `titleSlug`) and `held`.
- **Titles from Seerr:** a request neither Sonarr nor Radarr has yet was called "movie request 12". Rackward asks Seerr
  for that title (`/api/v1/movie|tv/<tmdb id>`, GET, only for such requests; title and first date are kept).
- **Names:** an app named as setup proposes ("radarr", "radarr-2") is shown as Radarr writes itself; any other name is
  shown as given. It's TV shows everywhere, not series in one place and shows in another.
- **The demo has a media stack** (`internal/demo/media.go`): eight apps answering in process, with made-up titles at
  every stage. `Catalog.Transport` replaces the network for reads, tests and suggestions. Before, the demo's *Found on
  your network* really asked its invented addresses, against the demo's promise to contact nothing.

## Not done, and why

- **Acting from the page** (search again, remove from the queue): these are writes. They belong in `internal/actions`
  (0023, 0042) if wanted, off by default; the page links to where it's done instead.
- **Treating a warned import as stuck at once:** Sonarr and Radarr retry some of these by themselves, and it would send
  an alert for each. The page shows them in a group of their own right away.

## Consequences

- `web/src/mediaNames.ts` holds the names, colours and size and age words for every part of the page.
- The flow's tests check that each line starts and ends on its cards, so moving a card without its lines fails.
- Live checks: `lab/pending-live-checks.md`.
