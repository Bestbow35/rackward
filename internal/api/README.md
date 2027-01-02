# internal/api — M0 (/healthz), M3 (REST + SSE + login), M4 (ports), M5 (services), M6 (alerts), M6b (media), M7 (health), M8 (manual), racks, M10 (start page)
Stdlib `net/http` with Go 1.22+ patterns. JSON errors: `{"error": "..."}`. Serves the embedded
`web/dist` for every non-API path (SPA fallback to index.html). Decision 0009 has the reasoning.

- **Reads only**, through `Data` (the store). The writes are the map layout (`PUT /api/layout` → `store.EditLayout`,
  including `cards`, answered as a node's `card`, decision 0123),
  access points' Wi-Fi groups on the map (`PUT | DELETE /api/wifi-groups/{id}`, `PUT /api/wifi-groups/{id}/out`
  → `store.SaveWiFiGroup` / `DeleteWiFiGroup` / `SetWiFiGroupOut`, decision 0059; saving one unpins, in the same
  write, the access point's Wi-Fi-only devices not taken out of it (`wifiMembers`, the map's own rule via
  `index.mapDevices`); `GET /api/topology` answers them as `wifi_groups`),
  faceplate overrides (`PUT /api/devices/{id}` → `store.SaveFaceplateOverride`) and check edits
  (`PUT /api/services/{id}` → `store.EditCheck`). Discovery data is written only by the scheduler.
- Endpoints: `GET /api/topology | /api/devices | /api/devices/{id} | /api/events | /api/collectors |
  /api/stream`, `PUT /api/layout`, `POST /api/scan`; `GET /api/session`, `POST /api/login | /api/logout`.
  M4 (`ports.go`, decision 0010): `GET /api/devices/{id}/ports` (faceplate + every interface with its links;
  bond members also list the bond's links), `GET /api/devices/{id}/faceplate.yaml` (export),
  `PUT /api/devices/{id}` (`{"faceplate": {model, layout} | null}` only), `GET /api/faceplates`,
  `GET /api/faceplates/layouts` (layouts to start a panel from: built-in hints and devices' saved layouts,
  decision 0083), `GET /api/catalog/search?q=&vendor=`. Saved layouts name their ports' positions: `namePorts`
  sets those names as port labels in every request's index (decision 0083). Only the ports page and PUT may trigger the online catalog fetch.
  Response shapes are the DTOs in `inventory.go`. Change them together with `web/src/api.ts`.
  A link end's `label` is the port as people know it, and empty exactly when the port isn't known (a client
  seen in a MAC table, a cable added by hand without a port); it is never a placeholder like "?".
  For a paired host, `GET /api/devices/{id}/ports` can return a dedicated `management_port` with
  its `controller_id` alongside `ports`. A single unambiguous controller cable can use the socket's
  name as its missing label. The endpoint stays on the controller and the host's interfaces are unchanged.
  A member port's `bond` names its parent. When the end names the aggregate itself, `is_bond: true`
  lets the map show the bond without suggesting a particular member port (decision 0185).
  Lists are sent as `[]`, never `null` (e.g. `GET /api/alerts` `targets` with no target set up).
- Where a request comes from (`origin.go`, decision 0131): `clientAddr` (X-Forwarded-For only from a trusted proxy, read from
  the right) is what the log and the limits use; `hostGuard` refuses names a website could point here, where no login stands in
  between; the account is created only from nearby. A guess is counted before it is checked (`attempt`, `passed`).
- First run (decision 0027): in `password` mode without a config hash, `GET /api/session` says `"setup": true`
  until `POST /api/setup {username, password, confirm}` (open, works once; logs that browser in) creates the
  account (`AccountStore`: `admin_account`). `POST /api/login {username, password}` accepts an empty username for
  older clients when the password comes from the config. The username defaults to `admin`.
  `POST /api/account/password {current, password?, confirm?, username?}` ends every other session on a password
  change. `/api/session` adds `account: app|config` to indicate the password source.
- Password reset and settings (decision 0044, `account.go`, `settings.go`): setup also answers `recovery_code`.
  `POST /api/account/recovery {current}` → a new code. `POST /api/account/reset {username, code, password, confirm?}`
  (open, rate limited; the code works once) → signed in, with the next code. `/api/session` adds `recovery: true`
  when a code exists. A different config hash takes over the password and disables the old recovery code.
  It keeps the name chosen for that config login unless another user already has it. Rackward logs the
  password source once when it loads the override (`config_password_active`). `reset-login` removes the saved name too.
  `GET /api/settings` → `{default_page, nav}` (`nav` null = the UI's default sidebar); `PUT /api/settings`
  takes either or both (`"nav": null` = default).
- A UniFi–Synology forwarding-table link between the two aggregates sets `aggregate_only: true`
  on `/api/topology`. The two `is_bond` ends name the groups. Each `bond_members` list names
  all ports at that end. Its order implies no pairing. Draw the total capacity on the
  map and leave physical jacks available to confirmed cables.
- A cable LLDP heard on a bond (decision 0185): that end of the `/api/topology` link has `ports`, the bond's ports it can be in.
- Wi-Fi (decision 0045, `wireless.go`): `/api/topology` adds `wireless` (`{ap_id, ap_name, device_id, device_name,
  band, channel, signal_dbm, quality, tx_mbps, rx_mbps, source, read_at}`, both ends on the map);
  `/api/devices/{id}` adds `wireless` (the device's access point, or every device on an access point). Not links.
  `/api/topology` also has `wifi_more` (devices on those access points not shown by default); `?wifi=1` adds them as
  nodes with `wifi_only: true`.
- Port map (decision 0044, `portmap.go`): `GET /api/portmap?format=pdf|csv|cables[&device=]` (attachment;
  `internal/portmap` documents the counting).
- Device inventory (M30, `inventory_export.go`): `GET /api/devices.csv | /api/devices.md` (attachment), one row per
  device with `GET /api/devices`' filters (`filterDevices`): addresses, MACs, rack + U, floor (placed, or its rack is),
  "connected to" (far ends of its links; network devices list only links to other network devices; Wi-Fi = its access
  point), host for guests. CSV has a BOM and formula-looking cells start with `'`. Both readable with a `read` token.
- Auth (`auth.go`): `password` (bcrypt + session cookie, kept in memory and in the store by the token's hash so a restart keeps it,
  decision 0061; login rate limit) | `proxy`
  (trusted header from trusted addresses only) | `none`. An unknown mode locks `/api`. Everything under
  `/api/` except session/login/logout needs a user. Cross-origin writes are refused
  (`http.CrossOriginProtection`), and the UI gets a strict CSP. `AuthConfig.Demo` (M9, `serve --demo`) adds
  `"demo": true` to `/api/session` (the map shows a badge) and makes `/api/sources` say the sources are built in.
- Map zones. `GET /api/topology` adds `zones` when the map has any. Each has
  `{id, name, parent?, color, x, y, w, h, locked, follow?, members}`. A parent is another zone ID.
  Members are direct device IDs, including those hidden by a filter. `zone_positions` maps absent members
  with a saved position to `{x, y}` so they can move with the zone. Wi-Fi-only clients stay out of this
  field even when hidden. Their pins follow their access point. Devices and links follow the usual map rules.
  With `follow` the clients plugged into the zone's switches belong to it too (decision 0205). The map works out who
  from the links, so they aren't in `members`. `no_zone` lists the devices that don't follow because someone set them to
  no zone. A following client's `anchor`, on its node or in `zone_positions`, is the zone its place is in.
  Viewers can read zones. The showcase omits these fields.
  `PUT /api/layout` accepts the whole tree in `zones` alongside `positions`, `clear` and `cards` in one
  transaction. Omitting `zones` keeps the tree, `[]` removes it, and `no_zone` works the same way. When a zone edit moves a pinned access
  point, the server moves its pinned Wi-Fi clients by the same amount.
- Map rules (`onMap`): non-guest devices except clients, plus clients with a cable. Guests are counted on
  their host. Link speed = the slower end (a bond = the sum of its up members).
- SSE (`stream.go`): `hello`, `events` (id = last event ID; `Last-Event-ID` replays missed ones),
  `cycle` after every cycle. Slow clients are dropped (they reconnect). Every DB call has a 10 s deadline.
- Services (M5, `services.go`, decision 0011): `GET /api/services?window=24h|7d|30d&device=&status=` (status,
  last result, uptime % for all three windows, bars for the chosen one; a window without results is `null`),
  `GET /api/services/{id}` (+ the newest 60 raw results), `DELETE /api/services/{id}` (discovered only, its Home card too, decision 0129; 409 for config
  services; decision 0011 amendment), `PUT /api/services/{id}` (`enabled`, or check edits
  → the check becomes manual; `reset` hands it back; manual-config services: only `enabled`, else 409).
  Ports by hand (`serviceports.go`, decision 0125): `POST /api/services` `{device_id, port}` (201; 409 with the reason it's refused) and
  `DELETE /api/services/ports/{device}/{port}`; discovery makes the service. `unchecked` in the list and on a container's page: running
  containers without a service, and why (`unchecked.go`); `added_ports`: ports added by hand where nothing was found.
  `GET /api/devices/{id}` lists the services of the device and of its guests. SSE adds a `checks` message
  after every check round. `Deps.ChecksOff` (`services.checks: false`, M30) adds `checks_off: true` to both.
- Alerts (M6, `alerts.go`, decision 0013): `GET /api/alerts?limit=&before=&open=1` (incidents with their alerts
  and messages, the rules, targets as name + service only, recent test sends), `GET /api/alerts/{id}`,
  `POST /api/alerts/test {"target"}` (one at a time; 502 with the redacted error if the send fails). SSE adds
  an `alerts` message whenever alert state changes.
- Media (M6b, `media.go`): `GET /api/media` (stages with role, health, issues, stats, device/service, requests
  waiting there, `takes_requests`; edges; requests with stage, stuck/blocked, `waits`, progress, stage history). SSE `media` after every round.
- Media libraries (decision 0046, `media_library.go`): `GET /api/media/library` (each app's totals, Plex
  libraries, torrents by state, comparisons capped at 300 per list, NAS areas, each category's storage: found
  automatically or chosen, with totals, doubts and misses, settings), `PUT /api/media/library/settings` (the whole `store.MediaSettings`; a new interval or
  switching reading on reads at once), `POST /api/media/library/read` (202). `GET /api/media` adds each app's
  library figures to its stats, and `nas` (the chosen downloads storage) to a download client.
- Media setup (decision 0014, `media.go`): `GET /api/media/apps` (config + UI apps, `key_set`, never a key),
  `POST /api/media/apps`, `PUT|DELETE /api/media/apps/{name}` (config apps: 409), `POST /api/media/test` (one
  read, version or error; one at a time), `GET /api/media/suggestions` (each `{kind, url, device, version,
  name, also_at?}`; `also_at`: the same app through another host's port forward, decision 0020). Keys are
  accepted in request bodies only.
- Health (M7, `health.go`): `GET /api/health?status=&kind=&device=` (items worst first, then pools, disks,
  storage, backups; `counts` over the device/kind filter). `GET /api/devices/{id}` adds `health` +
  `health_badge`; `/api/topology` nodes carry `health` (worst status + counts). Live: the `cycle` message.
- No data (decision 0115, `index.noData`): devices, guests, `/api/topology` nodes and links carry `no_data: {since, source}` when a
  source that reports them failed its last two runs and nothing has seen them since. `status` is then what that source said last.
  A cable added by hand answers `down` when a port it is plugged into has no link; it is stored as up.
- Sources (decision 0015, `sources.go`): `GET /api/sources` (every source + last run + addable kinds with their
  fields; secrets only as "set"), `POST /api/sources`, `PUT|DELETE /api/sources/{name}` (config sources: 409),
  `POST /api/sources/test` (one collection; one at a time), `POST /api/sources/certificate {kind, url}` (a TLS handshake:
  the certificate's fingerprint and whether to remember it, decisions 0049, 0204). `/api/collectors` lists the live catalog.
  Targets: `PUT|DELETE /api/alerts/targets/{name}` (`{"url"}`, sealed, never returned; DELETE 409 while an app
  rule sends there); `POST /api/alerts/test` also takes `{"url"}` to test before saving. `GET /api/sources` adds
  `categories`, and each kind its `category`, `adds` and step-by-step `guide` (decision 0027).
  Rules (0027): `PUT|DELETE /api/alerts/rules/{name}` (`{kinds, notify, device?, service?, cooldown_s, immediate}`;
  config rules 409); `GET /api/alerts` lists config + app rules with `from` and `rules_editable`.
  Choices (0122, `alertchoices.go`): `GET /api/alerts/choices` (every topic by category: on, targets, how often in 30 days, the source
  it still needs, rules that send it too), `PUT` `{"set": {id: {on, notify}}}` changes only the topics named; answers with the new list.
- Fine as it is (decision 0141): `PUT /api/exposure/accepted` `{key, accepted, note}` (`exposure.go`; an accepted item that leads elsewhere or is graded worse
  counts again), `PUT /api/guests/fine-off` `{devices, fine}` (`fineoff.go`; guests, and machines other than network gear; devices then have
  `fine_off`). `PUT /api/health/accepted` `{device_id, kind, name, accepted, note}` (`health_accept.go`, decision 0190): items then have `accepted`, and `was` while it counts.
- A device added by hand that is one a source found (decision 0217): `same_as` (that device's ID) in `POST /api/devices`, or
  `PUT /api/devices/{id}` `{"same_as": "…"}`, `""` to part them. The found one's entry goes. A device with `source: "manual"` and `macs` is joined.
- Synology NAS cards: `PUT /api/devices/{id}/nas-ports` (`{serial, ports: [{mac, port}]}`) replaces the confirmed
  assignments and requests a scan. Port 1 means LAN 1 on the NAS, 0 confirms just the MAC. An empty list clears
  the assignments. A changed serial or a conflicting assignment returns 409. `GET /api/devices/{id}` includes
  `nas_ports` when set. The switch port still comes from discovery.
- Manual (M8, `manual.go`, decision 0017): `POST /api/devices` (`{name, kind, vendor, model, mgmt_ip, ports}`),
  `PUT /api/devices/{id}` `{"manual": {…}}` (devices added by hand only; `name`, `faceplate` and `manual` are sent
  separately) or `{"name": "…"}` (any device; `""` takes the source's name back; devices then have `reported_name`, decision 0142) or
  `{"kind": "router"}` (discovered devices that aren't guests; `""` takes the source's back; `reported_kind`, decision 0209), `DELETE /api/devices/{id}`, `POST /api/links` (`{a: {device_id, interface}, b: …}`, interface
  optional), `DELETE /api/links/{id}`. Discovered things answer 409. `GET /api/suggestions[?all=1]`,
  `POST /api/suggestions/{id}/accept` (`{name}` optional) | `/dismiss` | `/restore`. Each manual write queues a cycle.
- Racks (`racks.go`, decision 0019): `GET /api/racks` (`{racks: [{id, name, units, width, items}], kinds, widths,
  max_units}`), `POST /api/racks` / `PUT /api/racks/{id}` (`{name, units, width}`, width 19 or 10, default 19),
  `DELETE /api/racks/{id}`, `POST /api/rack-items` and `PUT /api/rack-items/{id}` (`{rack_id, kind, device_id?, label,
  model, preset, ports, position, height}`; PUT replaces every field), `DELETE /api/rack-items/{id}`. Overlaps, a device
  linked twice and shrinking below what is mounted answer 409, out-of-range 400. No cycle is queued.
  Decision 0154: `POST /api/racks` takes `form: "box"` (a media box of `units` holes; fixed afterwards), and its items
  take `mount` (`""` flat | `upright`), `across` (`left` | `""` middle |
  `right`), `cols` (1–3 thirds of the width; 0 = two flat, one upright) and `edge`. A box item's `position` is its lowest hole, `height` the holes it covers.
  Decision 0195: `form: "din"` is `units` DIN rails (1–12). The rails come as its items; clip something on one with `shelf_id`.
  Decision 0111: items also take `shelf_id`, `slot`, `side`, `depth`; `POST /api/rack-items/{id}/swap` (`{with}`);
  `GET /api/racks` adds `undo` (`{id, what, at}` or null) and `POST /api/racks/undo` (`{id}`, 409 when the racks changed since).
  Patch panels accept an optional `panel_id` of one or two ASCII letters. It is returned in uppercase,
  unique within the rack (409 if taken) and omitted when blank. Port labels include the ID, e.g. A7.
  Cable endpoints and wall jack connections still use `7` for the front and `r7` for the back.
  Shelf items in 10- and 19-inch racks also take `orientation` (`horizontal`, `vertical`, or empty for the model default).
  The default is omitted from responses. Moving an item off the shelf or into a box or DIN panel clears the override.
  Cables: `GET /api/racks` adds `cables`, `colors`, `media`; `POST /api/rack-cables` (`{a_item, a_port, b_item?, b_port?,
  exit?, color, label, media, speed_mbps, link_id}`; no b_item = leaves the rack, exit required; a port takes one cable
  → else 409), `PUT /api/rack-cables/{id}` (`{color, label, media, speed_mbps, exit, a_port?, b_port?, b_item? |
  leaves?}`: replug an end, move the far end to any item's port, or make it leave the rack), `DELETE`.
  Rooms (decision 0215): `GET /api/racks` adds `rooms` (`[{id, name, group?, items}]`); `POST /api/rooms`, `PUT` and `DELETE /api/rooms/{id}` (`{name, group}`; a name taken in
  its group → 409). Items take `room_id` + `spot` instead of a rack, racks take `room_id` (left out = as it was), cables `b_room` (ends at the room alone).
  Management controllers (`bmc.go`): `GET /api/bmcs`, `PUT /api/bmcs/{device}` (`{host_device_id}` or
  `{host_item_id}`), `DELETE /api/bmcs/{device}`. `/api/topology` nodes and `/api/devices/{id}` carry `bmc` (on a
  host: its controller's id, name, IP, status) and `bmc_of` (on a controller: its host, a device or a rack item). Routes: `POST /api/rack-routes` (`{cables: [...]}`, all or none), `DELETE /api/rack-routes/{link}`.
  `GET /api/faceplates` rows carry `height_u` so the UI can suggest a device's height.
- Logs (`logs.go`, `audit.go`, decision 0021): `GET /api/logs?range=|from=&to=&category=&severity=&device=&origin=&source=
  &actor=&remote=&host=&outcome=&q=&before=&after_id=&limit=` (entries with `device_name`, `next` cursor `<unix ms>.<id>`),
  `GET /api/logs/summary` (same filters; `bucket_s` picked for ≤ 120 bars), `GET /api/logs/export?format=csv|json`
  (≤ 50,000, attachment, formula cells prefixed with `'`), `GET /api/logs/setup` (`Deps.LogSetup` + syslog senders),
  `GET /api/logs/{id}`. SSE `logs` (`{entries, more}`, no SSE id). `Deps.Audit` receives the audit trail: password
  sign-ins / failures / rate limits and sign-outs (`auth.signIn`), a proxy user's first request per address per 12 h,
  and every API write after it's answered (`auth.auditWrites`, between auth and the mux so `r.Pattern` and path values
  are known), named by `auditActions`. Bodies are never recorded; writes that make an event are skipped.
- Start page (M10, `home.go`, decision 0024): `GET /api/home` (`{tiles, categories, default_page, identify, summary}`;
  tiles from `home.Build` over HTTP services, `Deps.Home.Sources` and the stored reads and choices; sources' status
  from their last run), `GET /api/home/icon/{key}` (an app's own icon; re-checked with `home.ImageType`, served with
  `Content-Security-Policy: default-src 'none'; sandbox` so an SVG can't run scripts), `PUT /api/home/tiles/{key}`
  (`{name, category, hidden: bool|null, pinned, url, description, icon, span}`; `url` only for `link:` keys; other keys
  must be `service:` or `source:`; `description`, `icon` and `span` omitted = kept; `span` 0–4 columns, decision 0073; `color` `#rrggbb` or `""` and `color_style` `""`/`gradient`/`solid`, decision 0074), `DELETE /api/home/tiles/{key}` (removes a link, resets any other tile), `POST /api/home/links`,
  `PUT /api/home/order` (`{keys}`: every tile in its new order), `POST /api/home/refresh` (503 when
  `services.identify` is off). SSE `home` after every edit and whenever the home loop's reads change a tile.
- Shared layouts (`homeshare.go`, decision 0110): `GET /api/home/share` (`{yaml}`: the layout being viewed, from
  `internal/homeshare`'s allow-list; the page shows it and downloads that text), `POST /api/home/share/check`
  (`{yaml}` → `{matched, missing, staying, changes, problems}`; a file that doesn't read is a problem, nothing else
  happens), `POST /api/home/share` (`{yaml, changes}`: applied only when the changes are the ones shown, else 409;
  saves a version first, cause `share`).
- Home's layouts (`homelayouts.go`, decision 0109): every `/api/home` route takes `?layout=<slug>` (default `main`),
  put in the request's context for the store; an unknown one reads as the main layout and refuses a change (404).
  Homepage's import and export always use the main layout. `GET /api/home` adds `layouts` (`{slug, name, new_cards}`,
  the main one first) and `layout` (the one shown). `POST /api/home/layouts` (`{name, from}`: a copy of `from`, with a
  row for every card it shows), `PUT /api/home/layouts/{slug}` (`{name, new_cards}`; `main`: its name only),
  `DELETE /api/home/layouts/{slug}` (saves a version first; not `main`), `PUT /api/home/layouts-order` (`{slugs}`).
- Home's layout (M36, `homelayout.go`, decision 0072): `GET /api/home` adds `look`, `background` (its address or none),
  `info` (each item's settings, or its widget's values) and `bookmarks` (with bundled icon addresses); a card adds
  `suggest`, what its container's `homepage.*` labels say minus what it already has. `PUT /api/home/look`;
  `GET|PUT|DELETE /api/home/background` (raster only, served with the icon CSP); `GET /api/home/backdrop` (the image's
  address and the look only, for the app frame that draws it behind every page, decision 0074); `POST /api/home/info`,
  `PUT|DELETE /api/home/info/{id}`, `PUT /api/home/info-order` (an info widget is added through
  `POST /api/home/widgets` with tile `info`, and removing either removes both); `POST /api/home/bookmarks`,
  `PUT|DELETE /api/home/bookmarks/{id}`, `PUT /api/home/bookmarks-order`; `POST /api/home/import/preview` and
  `POST /api/home/import` (`{files, vars, overwrite, hide_others}`, 5 MiB; `internal/homeimport`);
  `GET /api/home/export` (a zip of Homepage's four files, no secrets). `PUT /api/home/groups/{name}` also takes
  `style`, `icon`, `tab`, `hide_header` (absent = kept). Sessions only: no token reaches these routes.
- Domains (M11, `routes.go`, decision 0025): `GET /api/routes` (`{routes}`: each name with its proxy, backend, the
  `cert` its proxy serves (status, issuer, expiry, days left, trusted) and `chain`: domain → proxy | tunnel → service |
  backend → guest → host → port steps with device / service IDs and statuses). `/api/home` tiles open on a service's
  proxied name (enabled, HTTPS first, no path). `GET /api/health` items carry `not_after` for certificates.
- Updates (M19, `updates.go`, decision 0034): `GET /api/updates` (items from `updates.Assess` with device and host
  names, summary, the switches, online lookups' last time and errors, the latest `version_changed` events),
  `PUT /api/updates/settings` (`{online?, rackward_releases?, release_alerts?}`; stored in `setting`, triggers a lookup round),
  `POST /api/updates/check` (503 without a lookup loop: demo), `GET /api/devices/{id}/versions` (its items + its
  `version_changed` history). Live: the `updates` stream message after a lookup round.
- Configs (M20, `configs.go`): `GET /api/configs[?device=]` (each config with its device's name, sorted by it; the
  latest `config_changed` events), `GET /api/configs/versions?key=`, `GET /api/configs/diff?key=&to=[&from=]
  [&context=N|all]` (from omitted = the version before to; `from=` empty = the whole of to; rows side by side,
  unchanged runs collapsed to `skip`), `GET /api/configs/text?key=&hash=[&download=1]` (text/plain or XML;
  `download` names the file after the device, config and time). A hash must belong to the key.
- About (M19): `GET /api/about` (version, commit, date, schema, release build?, the changelog's sections, the last
  upgrade's copy record without its path, Rackward's newest release when its check is on, What's new between the
  version seen last and this one — the first sight of a release only records it), `POST /api/about/seen`. Update
  notices (decision 0047): `ask_releases` (a release build that can look, and no answer yet), `release_alerts`,
  `alert_targets`, `latest.dismissed`; `POST /api/about/dismiss {version}` closes the banner for that release.
  `one_click` (decision 0164): whether Rackward can be updated from the app (`off`, `ready`) and how that is doing
  (`running`, `failed`); the update itself is `POST /api/actions` with subject `rackward`.
- Power (M21, `power.go`, decision 0036): `GET /api/power` (`internal/power.Assess` over the state, feeds, racks,
  rollups and settings, plus what can be put on a feed), `PUT /api/power/settings` (price, currency, rated watts per
  UPS), `PUT /api/power/feeds` (what one UPS / PDU / plug powers). Both writes are audited.
- Notes, blast radius, DR doc (M22, `notes.go`, decision 0037): `GET /api/notes?q=&subject=&lab=1&kind=&device=`
  (`device=` = the device's notes and its services'; adds `credentials` and `max_attachment`; each note its subject's
  name, `subject_gone`, a search `snippet`, `secret_warning`), `POST /api/notes`, `GET|PUT|DELETE /api/notes/{id}` (PUT
  with `version` → 409 if someone saved since), `GET /api/notes/{id}/versions[/{v}]`, `POST /api/notes/{id}/attachments`
  (multipart `file`, ≤ 25 MB), `GET /api/attachments/{id}[?inline=1]` (always `Content-Disposition`, sandbox CSP,
  `nosniff`; only PDFs and raster images whose bytes agree may be inline, else `application/octet-stream`),
  `DELETE /api/attachments/{id}`, `PUT /api/credentials/{subject} {location}` (400 if it looks like a secret; empty
  clears), `GET /api/impact?subject=device:<id>|service:<id>` (`alert.Impact` + the domains that go dark),
  `GET /api/dr` (Markdown + gaps + counts), `GET /api/dr.md`, `GET /api/dr.pdf`. Writes are in the audit log.
  Linked notes (M29, `notes_links.go`, decision 0057): `GET /api/notes/targets` (every note by title, device and service
  a `[[link]]` can point at: the picker's list and how the page tells a link from a missing one), `GET /api/notes/{id}`
  adds `linked_from` (notes that link here, no text), `GET /api/notes?device=` adds `mentioned` (notes about something
  else that link to the device or its services), `due=1` lists notes whose review date passed, every list adds `due_count`
  and every note `review_every`, `reviewed_at`, `due_at`, `due`; `PUT|POST` take `review_every` (0, 3, 6, 12; absent keeps
  it), `POST /api/notes/{id}/reviewed`, `GET /api/notes/{id}/changes` (changes on the note's device since it was last
  edited or reviewed: config, updates, cables, addresses, guests added or removed; 400 for a lab-wide note),
  `GET /api/notes/export.zip` (every note as Markdown files with attachments, `internal/noteexport`). **None of these is
  readable with a token** (notes aren't in any scope, 0055). The DR document writes `[[links]]` as plain names.
- Floor plans (M23, `floors.go`, decision 0038): `GET /api/floors` (floors with their drawing and items, every wall
  jack port's `floorplan.Trace`, every floor's `floorplan.Coverage`, plus kinds, icons, materials, wall losses, levels),
  `POST /api/floors`, `PUT /api/floors/{id}` (name, size, optional drawing; body up to 2 MB), `DELETE /api/floors/{id}`,
  `POST /api/floors/{id}/scale {factor}`, `GET|PUT|DELETE /api/floors/{id}/image` (PUT: the raw bytes, PNG / JPEG /
  GIF / WebP by content, ≤ 10 MB; GET checks the bytes again, sandbox CSP, ETag), `POST /api/floor-items`,
  `PUT|DELETE /api/floor-items/{id}`, `PUT /api/floor-items/{id}/ports/{port}` (`store.JackWire` → the port's trace).
  `GET /api/devices/{id}/ports` adds each port's `jacks` (`floorplan.JacksAt`). Writes are in the audit log.
- Address records (`ipam.go`, decision 0199): `GET /api/ipam` has each address' `record`; a request by a token or MCP (`byProgram`, marked in `tokens.go` and `mcp.go`)
  gets `Report.Trim`'s: name and status, not where it and the network disagree (`record.check`, decision 0206). `GET /api/ipam.csv` is the page's list for a spreadsheet, for signed-in people only (view-only users too, not tokens), with formulas neutralised.
  `POST /api/ip-records` (→ `{id}`), `PUT|DELETE /api/ip-records/{id}`; a second record for an address is 409. Writes are in the audit log, without the texts.
- Subnet names (`ipam.go`, decision 0200): `PUT /api/ip-subnets` `{cidr, name}` (admin; an empty name goes back to the reported one). `GET /api/ipam` then has `named` and `reported` with the subnet, for programs too.
- Assets and labels (M24, `assets.go`, `labels.go`, decision 0039): `GET /api/assets` (`assets.View` + currency + today:
  items with warranty / end-of-life states, totals, warranties soonest first, locations, bins, untracked devices),
  `POST /api/assets`, `PUT|DELETE /api/assets/{id}`, `PUT /api/assets/settings {currency, warranty_window_days}` (the
  currency is the Power page's `power.currency`). Each write calls `AssetsSetup.Changed` (the warranty watch looks again).
  `GET /api/labels/options` (sizes, sheets, `server.base_url`, devices, cables = links except bond-level ones (a bond at one end and no
  physical port at either; an end known only as a bond names the device alone) + rack
  cables that carry no link, physical ports per device with what's plugged in), `POST /api/labels` (the layout, for the
  preview) and `POST /api/labels.pdf` (`LabelRequest`: size or custom w × h, sheet, qr mode, base, devices, cables,
  `<device>|<iface>` ports; not in the audit log: nothing changes). The QR base is `server.base_url`, else the browser's
  http(s) origin. `GET /d/{id}[?p=<iface>]` (no login: it reveals nothing) redirects to `/#/device/<id>[/<iface>]`: the
  short link a label's QR code holds; IDs with `/`, `\`, spaces or over 128 bytes are a 404, so it never leaves the app.
- Showcase (M25, `showcase.go`, `showcase_data.go`, decisions 0041, 0132): the page shows Rackward itself in a frame, `/showcase-view` (the same
  UI; the only page that may be framed, and only by this origin). The frame reads `GET /api/showcase/data/{path…}`: the answer of a
  listed route (`showRoutes`; anything else is a 404), read in-process and rewritten by `showcase.Names.Clean`. The header
  `Rackward-Showcase: names=kinds&models=0&addresses=1&titles=1` says how; device IDs are made up too. **A new route or field a page reads
  needs an entry there or a rule in `internal/showcase/rules.go`**, else it stays blank in the showcase. `GET /api/showcase` (sharing on?, racks, a
  summary, links with `path`, `show`, views, expiry), `GET /api/showcase/card?theme=dark&title=[&download=1]` (the stats card as SVG),
  `POST /api/showcase/check` (a picture's visible text → 204, or 422 with `leaks`), `PUT /api/showcase/settings {sharing}`
  (setting `showcase.sharing`, off by default), `POST /api/shares` and `POST /api/shares/{id}/refresh` (multipart: `share` = `ShowSpec` +
  `pictures: [{item, text, width}]`, then `png0`, `png1`…; 409 while sharing is off, 422 when a text or the title names the lab),
  `DELETE /api/shares/{id}` (revoke: the row is gone). Public, no login: `GET /share/{token}` (the stored page, CSP `default-src 'none'` +
  the style's hash, `noindex`, `no-store`, no cookie; counts a view) and `GET /share/{token}/{n}.png` (`.svg` for the card and older links).
  Off, unknown, revoked or expired: the same plain 404. Writes are in the audit log.
- API tokens (M27, `tokens.go`, `summary.go`, decision 0055): a person's login makes and revokes them: `GET /api/tokens`
  (`{enabled, mode, max, scopes: [{name, label, about, reads}], tokens: [...]}`: never a secret or hash; `enabled` is
  false with `auth: none`), `POST /api/tokens {name, scopes, expires_days: 0|30|90|365}` → 201 `{token, item}` (the only
  time the secret is shown; `no-store`), `DELETE /api/tokens/{id}` → 204 (revoked at once). A token is sent as
  `Authorization: Bearer rwt_…` only (a `rwt_` value in a query string is a 400), in `password` and `proxy` modes. A token
  request is `GET` on a route in `tokenRoutes` whose scope it holds, else 403 (never a write, never actions, accounts,
  sources, notes, configs, logs, settings). A bad token is 401 and counts towards a limiter of its own. Adding a route a
  token may read means adding it to `tokenRoutes`; `TestTokensNeverWrite` and `TestNoSecretsThroughTokens` walk them.
  `GET /api/summary` (`"v": 1`, `Summary`): devices / guests / services / alerts / updates / exposures / backups /
  certificates / power (`ups`, `on_battery`, M28) / scan counts and `missing` (what couldn't be counted); see
  `docs/integrations.md`.
- View-only users (`viewer.go`, `users.go`, decision 0145): `auth.middleware` puts an `identity` (name, user ID, role) into the request. A viewer gets
  403 on every route that is neither in `tokenRoutes` nor in `viewerPageReads` / `viewerWrites`. **A new route is closed to them until it is added there**;
  `TestViewersNeverWrite`, `TestNewRoutesAreClosedToViewers` and `TestNoSecretsForViewers` walk them all. Admin only: `GET /api/users`, `POST /api/users
  {name, password, enabled, stay, comment}` → 201, `PUT` / `DELETE /api/users/{id}` → 204; no answer holds a hash. `GET /api/session` has `role`
  (`admin` | `viewer`). `POST /api/tokens` takes `user_id` (0 = the admin); a viewer's token can't have the `mcp` scope, and one whose user is off is a 401.
  The stream leaves out `logs` for viewers. Behind a proxy the role comes from `proxyRole` (groups header).
- Signing in with another app (`oidc.go`, decision 0146): `GET /api/oidc/start` and `/api/oidc/callback` are open and only ever redirect, to the app or to `/`
  (`?signin=refused|expired|failed|waiting`). `internal/oidc` does the talking; here a person (issuer + subject) becomes a user and a session whose `cred` is `appCred`.
  `GET`/`PUT`/`DELETE /api/sign-in-app` and `POST /api/sign-in-app/check` are the admin's; the secret is in no answer. An admin with a user ID isn't the admin account:
  check `identityOf(r).UserID` before touching that one.
- Metrics (M28, `metrics.go`, decision 0056): `GET /metrics`, the Prometheus text format from `internal/metrics`, built per
  scrape from the same functions as the pages (nothing cached). Outside `/api`, but guarded the same way by `auth.middleware`:
  a `metrics`-scope token (`tokenRoutes`), a signed-in person, or anyone with `AuthConfig.MetricsPublic`
  (`metrics.public`, not under an unknown auth mode). A state that isn't known has no sample. `Deps.Loops` (`*LoopStats`,
  fed by the scheduler's `Done` hooks) gives the last cycle's and check round's duration since start; nil = those series
  are left out. Adding a series means documenting it in `docs/integrations.md` (`TestDocsNameTheSeriesThatExist`).
- MCP (M31, `mcp.go`, decision 0071): `/mcp` is `internal/mcp`'s server. `auth.mcpRequest` guards it: a token with the
  `mcp` scope (the one route a token may POST to; a session isn't enough), open with `auth: none`. Its tools read only
  through `mcpReader`, which serves a GET from this mux in-process when its pattern is in `mcpRoutes`, else refuses.
  `GET /api/devices/{id}` gained `place` (rack + floor, `exportPlaces`) for it.
- Actions (M26, `actions.go`, decisions 0023, 0042): `GET /api/actions?subject=device:<id>|app:<name>|rackward`
  (`{actions: [{kind, verb, arg, label, target, via, detail, dangerous, affects}]}`; empty unless `Deps.Actions` is
  enabled **and** `server.auth` is password or proxy), `POST /api/actions {subject, kind, verb, arg, confirm}`. The
  offer is decided again; a dangerous one needs `confirm` = `target` (400); one at a time per subject (409); not
  offered (409); off (403); the system's failure (502). Runs on a context the browser can't cancel; a success
  triggers a scan. Each attempt writes exactly one log entry (`action_<kind>`, category config, actor, address,
  device, outcome; empty outcome = accepted, end not seen); the generic audit entry is skipped.
- Check-ins and restore tests (`checkins.go`, decision 0157): `GET /api/backups` has `check_ins`, `restores` and `restore_days`; `POST /api/backups/checkins`, `PUT` / `DELETE …/{id}` and
  `POST …/{id}/link` (a new link) answer the link's path once; `PUT /api/backups/restores` and `…/restores/reminder`. `GET` or `POST /checkin/{secret}[/{exit code}]` is open to
  anyone who has the link, answers one line of text, ignores `HEAD`, and is written to the log without the secret.
