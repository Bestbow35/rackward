# internal/widgets

Home's widgets (M32–M35, decisions 0065–0069): a few live numbers from an app on its Home card. Ported from
[Homepage](https://github.com/gethomepage/homepage) `v2.9.1` (`HomepageRef`, GPL-3.0, see `THIRD_PARTY.md`): each
`w_<slug>.go` starts with a header naming the Homepage files it comes from.

## Contract

- **Only reads.** Every client is an `httpx` client with the read-only guard: anything but GET/HEAD must be in
  the Def's `AllowWrite` ("METHOD /path": a login, or a read whose path names it; a `*` matches within one path
  segment, for JDownloader's `/t_<session>_<device>/…`), `AllowRPC` ("POST /path name": a named JSON-RPC, ubus or
  `{"cmd": …}` read, or `query` for a GraphQL request without a mutation) or `AllowBody` ("POST /path body": one
  fixed read request on a path that also writes, like ruTorrent's `mode=list`, Tdarr's statistics, Komodo's `/read`
  or a FRITZ!Box TR-064 SOAP action) or `AllowForm` ("METHOD /path?query field…": a form POST whose query names a
  read and whose body has only the listed fields, for UrBackup's `?a=status`). OpenMediavault's RPC is named
  `service.method`.
  `TestWidgetsNeverWrite` runs every Def against a recording server; `TestAllowListsAreReads` checks each entry by
  name; `TestGuardRefusesOtherCalls` shows the guard stops a write before it leaves. TrueNAS uses `truenas.ReadRPC`,
  which has its own read allow-list. Buttons that write (Emby's and Jellyfin's pause) aren't ported. This package
  never imports `internal/actions` (`TestNoActionsImport`).
- **Timeouts.** Each read has `ReadTimeout` (10 s); the loop reads `InFlight` (8) at once.
- **Def** (`def.go`): auth kind (none / query / header / bearer / basic / session), inputs, endpoints, fields
  (number, percent, bytes, bitrate, byterate, temperature, duration, date, text, list) with Homepage's defaults,
  `Internet` + `Calls`, `Borrow`, `Guide`. `Scheme` lets a Def take a non-HTTP address (`tcp://` for apcupsd's NIS,
  read with a deadline by `apcStatus`). One declarative engine (`engine.go`) reads endpoints and evaluates fields; a Def with its own sign-in or
  protocol has an `Adapter`. `TestCatalogIsSound` checks each Def, `TestEveryWidgetHasAGuide` its guide.
- **Borrowing** (`Borrow`, `Manager.Lender`): a widget can use a source's or media app's address and credentials.
  They are lent for one read and never copied into the widget. With a source, fields Rackward already holds
  (`StoreFrom`: Proxmox guests, Docker/Portainer containers, TrueNAS/Unraid/Synology pools) come from the store
  with no call (`TestStoreFieldsMakeNoCall`); CPU and memory still take one call.
- **Secrets.** A widget's own keys are sealed with `internal/secret` (context `widget:<id>:<input>`). `Config`
  only says which are set; nothing in this package returns a secret's value.
- **Custom fields** (`path.go`): a JSON path into an answer the Def already reads, giving a number or text up to
  120 characters. Objects and lists are refused, and so are paths naming a key, password, token, secret, apikey,
  auth, cookie, session or credential (`TestCustomFieldsRefuseSecrets` plants each). There is no raw data browser.
- **Highlight** (`highlight.go`): Homepage's `highlight` shape (numeric and string rules, good / warn / danger,
  `valueOnly`).
- **Manager** (`manager.go`): add / update / remove / move, `Test` (one read of every field, with Homepage's
  defaults). Clients are kept per widget, so a session (Pi-hole's seat, NPM's token, a cookie) is reused, and
  rebuilt when the settings change. `Reset` forgets them all, after Home is restored from a version (decision 0105).
- **Loop** (`loop.go`): reads due widgets at their interval (60 s default, 10 s minimum), every 5 minutes while no
  browser has Home open (`Watching`). Values are held in memory only. A failed read keeps the last values, marked
  stale with the error. Changed widgets are published (SSE `widgets`) as `Rendered` blocks: values only.
- **Lists** (`FList`): now playing (Plex, Jellyfin, Emby, Tautulli, Tracearr, Navidrome) and queues with progress
  (Sonarr / Radarr, the torrent and Usenet clients). Each is capped at the widget's `list_len` (set in the editor,
  up to `MaxListLen`; the Def's `DefaultListLen` otherwise). The torrent clients share `torrentFields` (`media.go`).
- **Sessions** (`session.go`): `bearerSession` keeps a login's token in the client and logs in again once when the
  app refuses it. A secret that has to go in a path (Medusa's key, JDownloader's session) is `redact`ed from errors.
- **Rows inputs** (M34): an input of type `rows` is a small table set in the UI (`Columns`, `MaxRows`), stored as a
  JSON string and checked by `checkRows`. Prometheus-metric queries and Home Assistant states/templates use it; one
  field per row (`rowFields`). A row that isn't set is `Absent` (never shown); a row's own label and format come
  through `Labeled` (`Value.Dynamic`).
- **Internet switch** (M34, `SettingInternet`, `Manager.Internet`): widgets that call internet services (`Def.Internet`;
  `InternetServices()` lists them and their hosts) can't be added, tested or read while it's off, unless they borrow
  a source that already calls the service. The API hides them; `check-config` reports the switch.
- **M35** (decision 0069, `m35.go`, `manager_m35.go`):
  - *Calendar* (`w_calendar.go`, `ical.go`): the *arr apps Rackward reads (`Conf.Arrs`: media apps through
    `Manager.arrs`, and the *arr Home widgets), each with its own key, plus up to three sealed iCal addresses.
    Fields `month` and `agenda` (formats of `[]Item` with `Date`). The iCal reader repeats the common RRULE forms
    and shows a rule it can't read at its first date only.
  - *Embedded page* (`iframe`, `Def.Local`): no request. `Manager.FrameOrigins` gives the page's CSP its `frame-src`,
    and `FrameOrigin` is the only way an origin gets there.
  - *Camera* (`mjpeg`): `Manager.Stream` opens the stream for `GET /api/home/widgets/{id}/stream` (GET only, the
    type checked; `MaxStreams`, `StreamFor`, `MaxStreamSize`). The widget's own read looks at the stream's headers.
  - *Game servers* (`gameproto.go`): Valve's A2S_INFO over UDP and Minecraft's ping over TCP, one status query each
    with a deadline (`gameQuery`, a var the tests answer). `Def.Scheme` may list two schemes (`udp|tcp`).
  - *Feed*: RSS and Atom with `encoding/xml`; links checked by `safeLink`; `Def.MinInterval` keeps it to every 10
    minutes (the calendar 5).
  - List items carry `Date`, `Link` (http(s) only), `Tone` and `Done`.
- **Info strip** (M36, decision 0072): `Def.Info` marks a kind that can sit in Home's info strip, as well as on a card. Their widgets are stored on the card key `info`. *resources* (`w_resources.go`,
  `sysstats.go`) reads the Rackward host's `/proc` and `statfs` (CPU over two samples, load, memory, up to four disks,
  uptime, temperature, network rx/tx); it is local and makes no request (`sysStats`, a var the tests answer).
  *openmeteo*, *openweathermap* and *weatherapi* (`w_weather.go`) are internet widgets read at most every 5 minutes.
- **Apps Homepage has none for** (decision 0155): `Def.Own` with `Upstream: "Rackward"`, helpers in `own_apps.go` (`listOrNone`: some apps send an empty list as null). An answer that isn't
  the app's own must give an error, never a made-up 0.
- **Render** (`render.go`): the chosen fields in order, renamed, coloured by their rules, hidden at zero if asked.
- **Fixtures.** `testdata/widgets/<slug>/answers.json` (synthetic: invented names, `10.0.0.0/8`) and `want.json`
  (`go test ./internal/widgets -run TestWidgetFields -update`). `upstream.txt` lists all 165 Homepage widgets
  and their milestones (`TestUpstreamIsPorted`). `docs/widgets.md` is generated (`make widgets-doc`;
  `TestWidgetsDocIsCurrent`).

## Limits

- Allow-lists match absolute paths: an app behind a path prefix (`https://host/sonarr`) reads, but a login POST
  under that prefix is refused by the guard. Give such apps their own address.
- `customapi` only GETs, with an optional header key or basic auth.
- Internet widgets need *Settings → Home → Widgets that call internet services*; only `cloudflared` can also borrow
  its source with the switch off.
- Omada v3 controllers aren't read (their site switch changes the session's state); v4 and later are.
- Glances is one widget with every metric as a field, without Homepage's charts.
- Transmission is read at `/transmission/rpc` only (the allow-list is per path); a changed `rpc-url` isn't read.
- Game servers: only A2S (Source and most dedicated game servers) and Minecraft Java; answers split across UDP packets aren't read.
- Cameras: basic authentication only.
- Feeds show no images (they would widen the page's `img-src`).
- **Rackward's own** (decision 0101, `w_own.go`, `Def.Own`): clock, note, needs attention (Home's answer carries the list;
  the value is `Attention`: rows, and whether stalled requests and app messages are listed, decision 0114) and network
  overview (`Conf.Store`). They send no request and aren't in Homepage's list. `Manager.Places` finds a place by name for the weather
  (Open-Meteo, only while internet widgets are on).
