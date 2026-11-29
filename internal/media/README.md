# internal/media — M6b
The media ("arr") stack as a pipeline (decision 0012). Not a collector: its data (app health, queues,
requests) isn't inventory. **No store writes here**: `Loop` hands each round to `store.SaveMedia`.

- `Fetcher.Fetch` (I/O, **GET only** via `collector/httpx`, empty write allow-list): phase 1 = each app's
  status, health, queue, settings (in parallel); phase 2 = what the tracked requests need (their
  Sonarr/Radarr item, their torrents by hash, their Plex item). Every response is decoded into its wire
  type (`wire.go`) and re-encoded **before it's kept**: unread fields and secrets are gone, and Seerr's
  copies of the arr API keys become `KeyID`s. An app whose first endpoint fails is recorded as
  `<app>/error.txt`. Recordings: `apps.json` + `<app>/<endpoint>` (`rackward media -record`).
- `Parse(raw)` (pure) → `Snapshot`: per-app `AppState` (up, version, issues, stats, refs to other apps,
  roots), requests, *arr items, queues, torrents, FileFlows files, Plex items.
- `resolve(ref)`: a reference names another app by **API key, Plex machine ID, or host:port**, never by name.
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
  FileFlows: when its API doesn't answer (newer versions keep it behind a subscription) but its public web page
  does, the fetcher records `web.json` (its version) and the app is up with an info issue saying only that
  much is known; detection recognises it by the same page.
  The `Loop` asks the catalog every round, and `Trigger()`s a round after a change.
- Version history (M19, decision 0034): an app that reports another version than the round before raises
  `version_changed` (subject `version:media:<name>`).
