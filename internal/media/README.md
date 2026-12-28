# internal/media — M6b
The media ("arr") stack as a pipeline (decision 0012). Not a collector: its data (app health, queues,
requests) isn't inventory. **No store writes here**: `Loop` hands each round to `store.SaveMedia`.

- `Fetcher.Fetch` (I/O, **GET only** via `collector/httpx`, empty write allow-list): phase 1 = each app's
  status, health, queue, settings (in parallel); phase 2 = what the tracked requests need (their
  Sonarr/Radarr item, their torrents by hash, their item in the media server). Every response is decoded into its wire
  type (`wire.go`) and re-encoded **before it's kept**: unread fields and secrets are gone, and Seerr's
  copies of the arr API keys become `KeyID`s. An app whose first endpoint fails is recorded as
  `<app>/error.txt`. Recordings: `apps.json` + `<app>/<endpoint>` (`rackward media -record`).
- `Parse(raw)` (pure) → `Snapshot`: per-app `AppState` (up, version, issues, stats, refs to other apps,
  roots), requests, *arr items, queues, torrents, FileFlows files, Plex items.
- `resolve(ref)`: a reference names another app by **API key, the media server's own ID, or host:port**, never by name.
- `Build(snap, prev, inventory, opts)` (pure) → next `store.MediaState` + events: app up/down (down after
  2 failed rounds), edges (settings + shared files, file edges kept 7 days), each request's stage
  (`place`), stuck (thresholds / explicit failures) and blocked (an app it waits on is down: stage held;
  stuck after `Blocked`). Apps are matched to a device by URL IP and to its checked service by port.
  First round = baseline, no events.
- Events: `media_stage_down/up` (`app:<name>`), `media_request_stuck/unstuck/available`
  (`request:<seerr>/<id>`), with `DeviceID` (and `ServiceID`) of the app, so M6 alerts walk the graph.
- `Catalog` (`catalog.go`, decision 0014): the apps to read = `config.yaml` `media.apps` (read-only) + apps
  added in the UI (`store.MediaSource`, key sealed with `internal/secret`). `Sources()` decrypts keys for the
  loop only (clients reused while settings don't change); `List()` never returns a key; `Add/Update/Remove`;
  `Test()` reads an app once with the same GET-only reader; `Suggest()` identifies media apps on discovered
  HTTP services from their public endpoints (no key sent), minus configured apps and their learnt aliases.
  Port forwards are folded in (`mergeForwards`): a host that answers as two or more different apps forwards
  ports, so its answer for an app goes into that app's own suggestion (`also_at`) when exactly one other host
  answers the same way (kind, port, version), or is dropped when exactly one configured app is that app.
  FileFlows: when its API doesn't answer (newer versions keep it behind a subscription), the fetcher reads its version and
  counts from its web page (`web.json`, decision 0121; it also says how the endpoint answered), and from `/webhook/fenrus`
  if a token is set (`fenrus.json`, decision 0088) the space saved, and the counts when the page has none. Without counts the app is up with an issue saying why. A
  refused token isn't sent again for 30 minutes. Detection recognises FileFlows by the same page.
  The `Loop` asks the catalog every round, and `Trigger()`s a round after a change.
- `Loop.Viewed()` (decision 0121): someone looks at the page, so rounds come every `LiveEvery` until it stops being said. Such
  a round is `Options.Quick`: a failure in it doesn't count towards "down".
- Media servers: Plex, and Emby / Jellyfin (decision 0089, `mediabrowser.go`: one API, small differences). `IsPlayer(kind)`
  is all of them, with Tofa; `playersFor(request)` the one(s) that can play it. None: Seerr's own "available" counts. "Plex" in
  `PlexItem`, `Comparison` and the API's JSON names stands for any of them.
- Tofa (decision 0126, `tofa.go`): made for a read-only key. `tofaReads` lets only the known reads leave; what such a key may not see (now playing, updates, a
  running scan) is left out without a warning (`optional`, `Source.noScanUntil`). Its library is a list of files, grouped by title; it has sizes per library
  only (`LibrarySize`). A Seerr can't check it (`seerrPlayerKinds`).
- Requests made in a media server itself (decision 0127, `tofa_requests.go`): `AppState.TakesRequests`, `Request.Own`. Tofa doesn't say which *arr has one, so phase 2 asks
  each candidate (`find-movie/`, `find-series/`) and `linkRequests` sets `Request.Arr`; `Unread` is a candidate that didn't answer, which is never taken for a no. `ownStage`
  places what only Tofa can say; the rest goes through `place` as Seerr's do. `MediaRequest.Waits`: up to someone to add it, never stuck.
- HolyArrs (decision 0153, `holyarrs.go`): Seerr, Radarr, Sonarr, and Lidarr in one, so it isn't one of `IsManager`. It says itself where a request is: `Request.Said`
  holds that, `place` takes it (`said`), and phase 2 asks nothing. `Request.Client` is the download client that has it. A download nobody asked for is a request with its number
  below 0. `holyReads` lets only the known reads leave, and `tidy` drops all of an address but host and port.
- Download clients: qBittorrent, and SABnzbd (decision 0092, `sabnzbd.go`). `IsDownloader(kind)` is both; a SABnzbd job is
  a `Torrent` too, by its `nzo_id`. Its API changes things with GET, so `sabReads` lets only its three reads leave.
- Bazarr (decision 0095, `bazarr.go`): counts, providers and health. Asked for its badges first: its status waits for
  Sonarr and Radarr, so a slow one mustn't make Bazarr look down.
- Music (decision 0098): Lidarr is a manager like Radarr and Sonarr (`IsManager`), its requests have type `music`. Navidrome
  (`navidrome.go`) speaks the Subsonic API, which changes things with GET: `naviReads` lets only its three reads leave. Its
  key field holds `user:password` or an API key (`NavidromeLogin`).
- Books (decision 0100): Chaptarr is a manager like Lidarr, its requests have type `book`. Audiobookshelf (`audiobookshelf.go`) also
  changes things with some GETs: `absReads` lets only the known reads leave. `playing` counts sessions updated in the last 3 minutes.
- Custom apps (decision 0134, `custom.go`): no reader and no key. With an address, `custom` asks whether anything answers (below 500); without one,
  `Build` takes the state of the device it runs on (`Inventory.runsOn`, by ID, or by name from `config.yaml`) or of that device's host. `Unchecked` = nothing
  says it; its status is then "up" and no event is raised. `customEdges` draws its line to `SendsTo`, or to the only app that takes requests. Its icon is its own (decision 0138).
- The folders an app needs (decision 0099): `internal/api/media_folders.go` gives the containers' mounts and the apps' folders,
  `web/src/mediaFolders.ts` compares them and writes the steps.
- `Scan` (decision 0090): a media server's library scan, running or how the last one ended. Display only, no events.
- Version history (M19, decision 0034): an app that reports another version than the round before raises
  `version_changed` (subject `version:media:<name>`).
- Libraries (decision 0046, `library.go`): when `Fetcher.Library` names an app, phase 3 reads all it holds
  (Radarr movies, Sonarr series, Plex libraries paged; a longer-timeout client; 90 s in all), completely or
  not at all (`library/error.txt`). `Parse` → `Snapshot.Libraries` → `store.SaveMedia` (a failed read keeps the
  last good one). The `Loop` decides who is due (`ui` settings interval; `Trigger` = all now; a failure
  retries in 5 min). qBittorrent's whole torrent list is counted by state every round.
- `Compare` (`compare.go`, pure): Plex against Radarr / Sonarr by catalogue ID, else relative path; never title.
- `FindStorage` / `Nested` (`storage.go`, pure): which NAS areas hold movies / series / downloads, from the
  apps' folders (`store.MediaFolders`, kept per app every round): disk size, then folder names, then a
  conventional name. Doubts and misses are reported, never guessed. The user's choice overrides it (API).
- Fixtures: `testdata/media/stack` (recording), `testdata/media/synthetic-library` (hand-written libraries), `synthetic-emby`, `synthetic-jellyfin`, `synthetic-tofa` (its requests are written in the test), `synthetic-holyarrs`, `synthetic-sabnzbd`, `synthetic-bazarr` and `synthetic-music` (whole small stacks).
- Paths (decision 0086, `media_request.path` / `download_path`): where Radarr / Sonarr says the item's file (movie)
  or folder (series) is, and where the download client has the torrent (`content_path`); the Media page's trace
  shows them.
- Why a request waits (decision 0087): the queue's first `statusMessages` text is the `Detail` of a warned import and
  ends its stuck reason; `Held` = the app reports such a problem, or the download is stalled, stuck or not (no event).
  `Manager` / `ManagerPath`: the Sonarr / Radarr app and the title's page in it (`titleSlug`). A request neither has
  yet takes its title from Seerr (phase 2, `movie|tv/<tmdb id>.json`).
- `Catalog.Transport` replaces the network for every read, test and suggestion (the demo's apps, `internal/demo`).
- Downloads no request covers (`builder.monitored`, decision 0086): queue entries whose item no request points at,
  one per download, newest 60, followed from their queue stage; `App` is the arr, `ID` the queue record's.
