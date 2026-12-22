# internal/home — M10 start page
Builds the start page (decision 0024): every web app Rackward found, recognised by what its page answers,
with its own icon and live status. **No store writes except `web_ident`**, through `LoopStore`.

- `Apps` / `Identify(Page)`: fingerprints of ~200 common homelab apps. Titles first (whole words, any
  case) for every app, then the `WWW-Authenticate` realm, headers, body markers. **Never a port alone.**
  `ByGuestName` is the fallback (a guest named `sonarr-4k` with one unrecognised web service).
  `ByLink` recognises a link added by hand from its name (read like a title, or a whole short name such as "HA"), else
  its host name's first label; never an IP alone. `NameFromTitle` names unknown apps by a real page title ("Login", errors and addresses are not names).
- `HTTPReader.Read(ctx, url, insecure)`: GET only, no proxy, no keep-alives; follows up to 3 redirects
  **on the same host**; page ≤ 256 KiB; then the best icon the page names (SVG, apple-touch-icon, larger
  sizes first), else `/favicon.ico`, same host only, ≤ 128 KiB, type taken from the bytes (`ImageType`).
  5 s per request. Nothing off the service's own host is ever contacted.
- `Loop`: every minute (and after each check round, `Trigger`), reads services whose check is HTTP,
  links added by hand (`Links`, with `LinkReader` = `NewLocalReader`: local addresses only, checked on the dialled
  address; decision 0076), and sources whose kind has a web UI (`SourceApps`) when new, when the address changed, after 24 h, or after
  1 h if the last read failed. 8 in flight, 10 s per service. A failed read keeps the last app and icon
  (`KeepIcon`). `Refresh` reads everything. Reads of removed services/sources are pruned.
- `Build(Input) []Tile` (pure): one tile per app per device (verified HTTPS > HTTPS > HTTP, then lowest
  port; the rest in `Also`); port forwards folded into the app they reach (decision 0020's rule); a
  source's UI that is already a service merges into it; the user's `Choice`s applied from any member key;
  links added by hand (the app their read found, else `ByLink`; their read's icon); same names get the
  device appended. Sorted pinned, position, category, name.
- `Candidates` / `GuessAddress` (decision 0077): what a pasted address is for *Add a link*: the addresses to try
  (http then https, https first on 443/8443/9443), the first that answers read with the link reader, then a name, app
  and category (the app, else `NameFromTitle`, else the host name's first label). Tests: `guess_test.go`.
- `DefaultGateway` / `SeeGateway` (decision 0107): *Find my router* on Get started. The default IPv4 route's gateway
  from `/proc/net/route` (lowest metric), then its page over http and https with the link reader (local addresses
  only, `GatewayTimeout` in all). A certificate that can't be checked is read again without checking (a GET, nothing
  sent) and reported as `SelfSigned`. `Sure` only when `Identify` names the app from the page and `AppSources` has a
  source kind for it. Tests: `gateway_test.go`.
- Metrics endpoints (`App.Hidden`: Node Exporter, cAdvisor, any "… Exporter") start hidden.
- Tests: `apps_test.go` (fixtures in `testdata/home/`), `fetch_test.go` (httptest: redirects, off-host,
  icon limits, timeout), `tiles_test.go`, `loop_test.go`.
- `live.go` (decision 0101, pure): `NewLive(tiles, LiveInput)` → `Problems()` (all of them, and by card key) and
  `Facts(key, hasWidget)`, from the stored state, media, backups, updates, failed sources and open incidents. It must work with
  no alert rule at all. A hand-made tile without a URL has kind `card`: it only holds widgets. Tests: `live_test.go`.
  Each `Problem` has a `Category`, and `moreImportant` sorts by it (decision 0114); an incident's comes from its root causes.
- `HTTPReader.Read` also follows a page that only sends the browser on (`metaRefresh`).
- Page settings (M36, `look.go`, decision 0072): `Look` (title, tabs, card target, status style, stats, equal heights,
  full width, most group columns, background filters, card blur, header style, quick launch, and card size `""`/`sm`/`lg`
  from decision 0073; from decision 0074 where the background shows `bg_scope` `""` every page / `home`, the sidebar's
  opacity over it, and the cards' colour `#rrggbb` and opacity; from decision 0104 the lines under a card's name,
  `show_address`, `show_device`, `show_guest` and `show_description`, all on by default so an older page looks the same),
  stored as JSON in the
  UI setting `home_look`. `DefaultLook`, `ParseLook` (unreadable = default), `Clean` (checks and bounds every value).
  `Wallpaper` (decision 0108): one of `Wallpapers` by name, drawn in place of the uploaded image (`""` = the image, if
  any, as before); the browser draws it from `--wp-<name>` in `web/src/styles.css`. YAML calls it `background`.
