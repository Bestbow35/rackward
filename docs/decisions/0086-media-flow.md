# 0086 — The Media page is a lane diagram you can trace an item through

Date: 2026-12-19
Status: accepted; layout, trace and tiles amended by 0087

## Context

The Media page's Pipeline view was one card per role in a row, which said how each app was doing but not how a
request travels: where the files go, that FileFlows sits between the folders and Plex, or which of two stuck items
is held up where. The owner's design (`docs/design`, "E · Your real flow") draws the route the way the lab runs it.

## Decision

- **Layout:** four tiles (in flight, stuck with its oldest age, FileFlows, Plex), then a fixed 1560×584 canvas with
  a Movies lane (amber) over a TV lane (blue): Seerr → Radarr / Sonarr → Prowlarr (search, "+ FlareSolverr") and
  qBittorrent (dashed "sends release") → Downloads → Movies / TV folder, FileFlows between the folders (green, "new
  file" in, "replace" back), both folders → Plex ("scans"). The canvas shrinks to fit down to half size, then scrolls.
- **Data and geometry live in `web/src/mediaFlow.ts`** (pure, tested): card positions, one table of lines, the dot
  paths, what each card says, and how one request lights its route. `MediaFlowView.tsx` only draws it.
- **Cards:** one live figure each, red when something is wrong; a red or amber badge for what needs a look
  ("36 stalled", "1 failing", "N waiting" = requests whose download waits to be moved). An app that isn't set up is
  drawn dimmed and dashed so the picture keeps its shape. A click on a card opens that app's details (the old stage
  card: version, issues, device link); the folders open Library & storage.
- **Dots:** one per item on its way in a lane (at most 5), moving along `offset-path`; stuck items don't move, they
  are the red figures. Pause stops them; `prefers-reduced-motion` turns the movement off.
- **Trace:** chips for stuck and in-flight requests; one chosen is in the URL (`#/media/<key>`, as the table's row).
  Its cards are done, now, stuck, to come or off its route, the lines it travelled light up, and a timeline lists
  what happened (the stages Rackward saw, with times), what is happening, what comes next.
- **Two new fields** (`media_request.path` and `download_path`, migration `00049`): the library path Radarr / Sonarr
  names for the item, and where the download client has the files (qBittorrent's `content_path`, which the torrent
  read for the queue already returns). The trace shows both under the timeline.
- **Downloads no request covers (owner, 2026-12-19):** an item in Radarr's or Sonarr's queue that no Seerr request
  points at is followed like a request, from its download stage on (`builder.monitored`): one per download (a season
  pack is one), named from the queue (`includeMovie/includeSeries/includeEpisode` on the queue call, "Series ·
  S02E04" or "· 5 episodes"), newest first, at most 60. Its `App` is the Sonarr / Radarr app and its ID the queue
  record's, so keys never meet a Seerr request's; the API marks it `monitored`, the table badges it, and the trace
  starts at the arr (Seerr is off its route). While its app is down it is left out, since the queue can't be read.
- **Icons from Home (owner, 2026-12-19):** each app wears the icon of its Home card (`mediaIcons.ts`): the card Home
  identified as that app (Seerr also as Overseerr / Jellyseerr), the one at the same address if there are two, else a
  card at the app's address. Both theme variants are used as on Home. No card or no icon: the coloured mark stays.
  The folder cards have no app, so they keep theirs.
- The Library & storage view, the requests table and the setup panel are unchanged.

## Not done, and why

- **FileFlows "done today":** its API is behind a subscription in newer versions, and no count is read now, so the
  tile says how many are processing.
- **Imported files of a download no request covers:** once Radarr / Sonarr has moved it out of the queue, nothing
  follows it (no request, no queue entry), so it leaves the trace at that point.

## Consequences

- Dead CSS of the old column layout (`mp-board`, `mp-kpi`, `mp-node`, `mp-pipe`, …) is gone; the app card
  (`mp-stage`) stays.
- Live check (lab/pending-live-checks.md): the figures and badges against the real stack.
