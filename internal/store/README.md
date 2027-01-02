# internal/store — M0 (open/migrate), M2 (full model), M5 (services), M6 (alerts), M6b (media), M7 (health), M8 (manual), racks, M10 (start page), M16 (IP conflicts), M22 (notes), M29 (note links, review dates), M23 (floor plans), M24 (assets)
SQLite via `modernc.org/sqlite`, pragmas WAL + busy_timeout + foreign_keys.
Migrations: `migrations/*.sql`, embedded, applied by goose on startup
(`00001` collector_run, `00002` the full plan §4 model, `00003` map `layout`, `00004` faceplates,
`00005` services + check state, `00006` alerts, `00007` media + `event.subject`, `00008`/`00009` UI sources, `00010` health tracking).

- Only this package writes the DB. `SaveCycle` writes one cycle in **one transaction**: devices,
  interfaces, addresses, links (upserts; rows no longer in the state are removed), events and collector runs.
  The state keeps gone devices; it drops only deleted Proxmox guests (decision 0048), whose checks and start page
  entries go too (`removed.go`; config services stay, without a device) and whose MACs are kept in `removed_mac`
  (migration `00038`). Check results and finds for a service or device removed meanwhile are ignored. `LoadState` reads it back for the next diff.
- Upserts never overwrite columns listed in a row's `manual_fields`, enforced in SQL. Only
  `SetManualFields`, `RenameDevice` and `SetDeviceKind` change the list. Every row carries `source`.
- `device.reported_name` (migration `00073`, decision 0142; a test build had it as 72, see `adoptRenameBuild`): the source's name, always the latest. `RenameDevice` puts the user's in
  `name` and locks it; a cycle only ever writes the source's name, so one that began before a rename or a reset can't undo it.
- `device.reported_kind` (migration `00097`, decision 0209): the same for its type. `SetDeviceKind` sets and resets it.
- `updated_at` changes only when content changes (not on every cycle's `last_seen`).
- `device.image` / `image_digest` (migration 00022, M14): a container's image and registry digest. Not lockable;
  always the latest discovered value. Kept for the update tracker (M19).
- IDs: devices/links use stable TEXT IDs from `internal/diff`; interface = `<device>/<name>`.
- `layout(device_id, x, y, anchor_id)`: map positions (M3); `anchor_id` (migration `00039`, decision 0054) is the access point a pinned
  Wi-Fi device was on when it was put there, or the zone a client that follows its switch got its place in (decision 0205). `ClearLayout` forgets positions (`PUT /api/layout` `clear`). Written only via `EditLayout` from the API,
  never by discovery. Unknown device IDs are skipped. Rows cascade when a device is deleted.
- Map zones (migration `00089`). `map_zone` holds frames in canvas order with absolute coordinates, dimensions,
  parent, name, color and lock. `map_zone_member` assigns a device directly to one zone per view by ID.
  Both use the `main` view. `MapZones` reads the whole tree. `EditLayout` replaces it only if supplied, in the same
  transaction as the positions and card changes. A device that goes missing or changes ports keeps its position and
  membership. Deleting the device removes both and leaves the zone in place. During a zone edit, moving an access point
  with a saved position moves its pinned Wi-Fi clients by the same amount, even when hidden. The relative Wi-Fi grid
  stays untouched. `follow` (migration `00095`, decision 0205) lets the clients of a zone's switches belong to it without being
  members, and `map_zone_none` has the devices set to no zone by hand, which don't (`NoZone`). Trees are limited to 512 zones and 5,000 members. Duplicate assignments, missing parents and cycles
  are refused.
- `wifi_group(ap_id, by, count, gap_x, gap_y, dx, dy)` and `wifi_group_out(ap_id, device_id)` (migration
  `00042`, decision 0059): an access point's Wi-Fi group on the map, the grid its Wi-Fi devices are set out in and
  where it sits relative to the access point, and the devices taken out of it by hand. Written only from the
  map (`PUT | DELETE /api/wifi-groups/{id}`); the settings are checked like Line up's (rows | columns, 1–99,
  gaps 0–200, a finite offset). `SaveWiFiGroup` forgets the `layout` rows of the devices it's given in the same
  transaction, and adding back a device that was out (`SetWiFiGroupOut`, out false) forgets its row too: the group
  sets them out from then on. Removing a Wi-Fi group forgets who was out; both cascade with their devices.
- `map_card(device_id, w, h, look)` (migration `00059`, decision 0123): how a device's card looks on the map: its size (NULL = as usual) and
  words for what is folded away (`CardWords`). No row = the usual card. Written only via `EditLayout` (from `PUT /api/layout` `cards`).
- `faceplate_override(device_id, model, layout)` (M4): a device's chosen catalog model (slug) and/or
  layout (hint-file JSON). Written only via `SaveFaceplateOverride` (from `PUT /api/devices/{id}`); an empty
  override deletes the row. `devicetype_cache(key, data, fetched_at)`: online-fetch results (`CacheGet/CachePut`).
- Services (M5, `services.go`, decision 0011): `service_hint` (collectors' port hints) is rewritten by
  `SaveCycle` from `State.Services`. `SaveDiscovered` adds services found by the probe (one per device
  port, each with its own `check`). It only adds: a known service gets `last_seen`, and its target unless
  the check is `manual` (user-edited). One exception (M14, decision 0029): a find with `Claim` (a container on
  its host's address) takes over the host's *scanned* service at that port, check and history included. `SyncManualServices` mirrors `services.manual` (keyed by name).
  `service_port(device_id, port, created_at)` (`serviceports.go`, migration `00062`, decision 0125): ports added by hand, written only by the
  API; `WithServicePorts` puts them among a state's hints for `checks.Targets`. `DeleteService` forgets the service's port too.
  `SaveNames` (migration `00074`, decision 0143): the domain names of a cluster's apps and behind a proxy (0169), source `name`, one per device and name; several can share a port, and they never collide with the
  scanned service there. A removed one is remembered in `service_removed.host`. `service_hint.addr`: where a port is asked when it isn't the device's or its host's address.
  `service_hint.inner_port` (migration `00083`, decision 0169): a container's own port when it is published under another number.
  `EditCheck` is the API's edit. `SaveCheckResults` writes a round in **one transaction**: `check_result`,
  check state, the touched hours' `check_rollup` (recomputed from raw results: exact counts + p95), events.
  `PruneChecks` applies retention. Events from cycles and check rounds share `insertEvents` (`service_id` set).
- Alerts (M6, `alerts.go`, decision 0013): `incident` (one root cause: key, title, roots, covers, state
  open | recovering | resolved), `alert` (an event a rule matched: rule name, subject key, pending | root |
  suppressed | dropped, `suppressed_by_device_id`) and `notification` (target **name**, problem | recovery |
  test, queued | sent | failed | cancelled). Written only by the alert loop (and its test send).
  `LiveAlerts` is the loop's working set; `LastProblemSent` drives cooldowns. Target URLs are never stored.
- Media (M6b, `media.go`, decision 0012): `media_app` (`takes_requests`, `unchecked`: decision 0134), `media_edge`, `media_request` (`waits`, decision 0127) hold the pipeline as of the
  last round; `SaveMedia` replaces them and inserts the round's events in **one transaction**; `LoadMedia` reads
  them back. `event.subject` names what isn't a device/link/service (`app:<name>`, `request:<seerr>/<id>`).
- `media_source` (migration `00008`, decision 0014): media apps added in the UI, with the **sealed** API key
  only (`internal/secret`); the store never sees a plain key. `MediaSources`, `AddMediaSource`,
  `UpdateMediaSource` (keep or replace the key), `DeleteMediaSource`.
- Health (M7, `health.go`, migration `00010`, decision 0016): the `health` table holds every device's
  items as of their last read (`since` = status changed, `read_at` = last fresh read; reasons and facts
  in `detail`). Written by `SaveCycle` from `State.Health` (upsert by device+kind+name, rows no longer
  in the state removed); read back by `LoadState`.
- `storage_day` (`storageday.go`, migration `00065`, decision 0133): how full each pool, storage and filesystem was per day. `SaveCycle`
  writes the last reading of the day and fills days a source remembers itself; `StorageDays` reads them back, `PruneChecks` prunes them.
- `source`, `alert_target` (migration `00009`, decision 0015): sources and alert targets added in the UI.
  `source.secrets` maps a field to its **sealed** value; `alert_target.url` is sealed. The store never sees
  a plain secret.
- Manual (M8, `manual.go`, migration `00011`, decision 0017): devices / interfaces / links with `source = manual`,
  written **only** here (`AddManualDevice`, `UpdateManualDevice`, `DeleteManualDevice`, `AddManualLink`,
  `DeleteManualLink`), each with an event (`device_added|device_removed|link_added|link_removed`) in the same
  transaction. `SaveCycle` never upserts or deletes manual rows. Removing a manual cable also removes the `fdb`
  links it put behind a manual unmanaged switch. `suggestion` (one row per switch port): `SaveCycle` upserts the
  cycle's ones, deletes open ones that no longer qualify, keeps dismissed/accepted ones (`present = 0`).
  `AcceptSuggestion` makes the unmanaged switch + its cable in one transaction; `DismissSuggestion` (restore).
- Media boxes (migration `00075`, decision 0154): a `rack` with `form = 'box'`, whose units are the numbered holes of its
  backboard. Its items also have `mount` ('' flat, `upright`), `across` (`left` / '' middle / `right`), `cols` (thirds of the
  width, 1–3) and `edge` (where the ports face). Items share holes when their thirds differ.
- DIN rails (migration `00091`, decision 0195): a `rack` with `form = 'din'`, whose units are the rails (at most `MaxRails`). Each rail is a `rack_item` of the
  kind `shelf` with the preset `din-rail`, made and removed with the rack's size only; what is clipped on it has it as `shelf_id`.
- Rooms (`room.go`, migration `00101`, decision 0215): `room(id, name, grp)`, a name once per group. A `rack_item` is in a rack or in a room (`room_id` + `spot`), exactly
  one of them; a `rack` can stand in one (`rack.room_id`). `Racks` returns only what is in racks, `Rooms` the gear in rooms: a reader that looks gear up needs both. A
  `rack_cable` can end at a room alone (`b_room`), whose name is then also its `exit`; `UpdateRoom` keeps them in step. `DeleteRoom` takes the gear along and lets cables
  from elsewhere leave to the old name. The kinds of gear and of cables are checked in Go, not in the database.
- Racks (`rack.go`, migrations `00012` + `00013`, decision 0019): `rack(id, name, units, width 19|10)` and
  `rack_item(rack_id, kind, device_id NULL, label, model, preset, ports, position, height)`, written **only** by the API
  (`AddRack`, `UpdateRack`, `DeleteRack`, `AddRackItem`, `UpdateRackItem`, `DeleteRackItem`). Discovery never
  touches them, except to unlink the item of a device that leaves (`keepGear`, below).
  `kind` is the hardware type; any item may link one device. U1 is the bottom; `position` is an item's lowest unit.
  Overlaps, items past the top, a device linked twice and shrinking a rack below what is mounted are refused.
  New links to guests or management controllers are refused. A mounted device must be unlinked from its rack
  item before assigning it as a controller. Existing layouts remain editable and undoable, even if a guest or a
  controller was already mounted.
  Items cascade with their rack. When a device leaves the inventory, for any reason, its item stays (`keepGear` in `gear_stays.go`, decision 0207): unlinked,
  with the device's name, model and parts, its power feeds and its controller; its cables stay and lose their `link_id`. Call `keepGear` before deleting a
  `device` row, or the foreign key takes the item. `SetGearIDs` names a device's model as gear. `rack_cable` (migrations `00014` + `00015`): cables from a drawn port to a
  port in any rack, or out of the rack (`exit`), one per port, with media/speed and the discovered `link_id` they
  carry (`AddRackCable`, `AddRackRoute` (one transaction), `UpdateRackCable` (also replugs an end), `DeleteRackCable`,
  `DeleteRackRoute`). They never feed discovery. Migration `00057` (decision 0111): an item may stand on a shelf
  (`shelf_id`, `slot`; it carries the shelf's rack, position, height and side, so skip `ShelfID != 0` when counting
  units), be on the `rear` rails, and be shallow or full `depth` ('' = by kind). Migration `00098` adds an optional `orientation` override
  (horizontal or vertical) for items on shelves in 10- and 19-inch racks. The default uses the model's pose and
  is omitted from snapshots to keep earlier undo steps valid. It has no effect on rack units or media box mounts.
  Migration `00100` adds `panel_id` for patch panels, an optional prefix of one or two letters printed before each
  port number. The store uppercases it and checks uniqueness in the destination rack after each move or swap,
  including items carried on a shelf. Cable ends still use the item ID and the original port keys (`1`, `r1`).
  Every rack write, including `SwapRackItems`, goes
  through `rackChange` (`rack_undo.go`), which keeps the racks as they were (`rack_undo`, last 20) for `UndoRack`. `UpdateRackCable` can also move the far end to another item
  (`BItem` + `BPort`) or make it leave the rack (`Leaves` + `Exit`).
  `device_bmc` (migration `00016`): a device that is another machine's management controller (iLO / iDRAC / IPMI);
  the host is a device, or a rack item not linked to one (a server that is off). One per host, set by the user only
  (`BMCs`, `SetBMC` (a linked item is stored as its device; replaces the controller's or host's old one),
  `DeleteBMC`). Cascades with the controller and the item; a host in a rack that leaves passes it on to its item.
- Logs (`logs.go`, migration `00017`, decision 0021): `log_entry`, written **only** through `SaveLogs` (by
  `internal/logs`), in one transaction. An entry with a key upserts by (origin, source, key) and is returned only
  when its message, outcome or severity changed; an entry with an event ID is stored once. `Logs` (filters,
  newest first by (ts, id), `Before` cursor, `AfterID`), `LogEntry`, `LogSummary` (per category over the other
  filters, per severity, failures, top failed-login addresses, timeline buckets), `LatestLog`, `LastMirroredEvent`
  + `EventsAfter` (the event mirror's cursor), `CountLogs` (flapping), `PruneLogs` (age, then a row cap), `LogSenders`.
  `FailedLogins` (addresses with ≥ N failed logins since a time, by when they happened) and `SaveEventsOnce`
  (skips an event whose kind and subject were stored within a quiet time) raise `login_failures` (decision 0081).
  `device_id` has no FK: an entry outlives a removed device.
- App versions (`appversion.go`, migration `00079`, decision 0147): `app_version`, one row per service that `internal/appver` reads; it goes with its service.
- Start page (`home.go`, migration `00018`, decision 0024): `web_ident` (one row per `service:<id>` / `source:<name>`:
  app slug, title, final URL, icon bytes + type + hash, last error, read time), written **only** by the home loop
  (`SaveWebIdent`; `KeepIcon` leaves the icon of a failed read; `PruneWebIdents`), read by `WebIdents` (no bytes) and
  `WebIcon`. `home_tile` (the user's name, category, hidden NULL|0|1, pinned, position, `span` 0–4 columns from migration `00046`
  and decision 0073; `color` `#rrggbb` and `color_style` tint/`gradient`/`solid` from migration `00047` and decision 0074; `show_address`, `show_device`, `show_guest`,
  `show_description` NULL (the page's) | 0 | 1 from migration `00052` and decision 0104, as `HomeTile.Show`; and links, `manual = 1`,
  `link:<n>`, http(s) URL only) written **only** by the API (`SetHomeTile`, `AddHomeLink`, `SetHomeOrder`,
  `DeleteHomeTile`); discovery never touches it. `ui_setting` (key/value: `default_page`, `nav`).
- Home's layout (M36, `homelayout.go`, migration `00045`, decision 0072): `home_group` gains `style` (`""`/`row`/`column`),
  `icon`, `tab`, `hide_header`. `home_bookmark` (group, name, abbr ≤ 3, bundled icon, http(s) URL, description,
  position; ≤ 500). `home_info` (the info strip: kind greeting/datetime/logo/search/widget, position, settings JSON,
  `widget_id` of a widget on the card key `info`; ≤ `MaxInfoItems`; a widget item keeps only a `label`).
  `home_background` (one raster image, checked by content like a floor plan, ≤ `MaxHomeBgImage`, with its hash).
  `device.home_labels`: a container's `homepage.*` labels (JSON), saved by `SaveCycle`, read back by `LoadState`;
  `device.port_note` (migration `00061`, decision 0125) goes the same way.
  All written by the API only, except those two.
- Home's sections and widths (migration `00048`, decision 0082): `home_group.parent` (the group it sits inside, `""` =
  the page) and `width` (twelfths of its row: 0 automatic, or one of `GroupWidths` 3/4/6/8/9/12). `SetHomeGroup` keeps
  one level (refuses a parent that sits inside another group, or a parent for a group that holds groups) and keeps the
  parent's row (`own`, so a section with no cards stays); `DeleteHomeGroup` puts the groups inside it back on the page.
- Home's versions (`homeversion.go`, migration `00053`, decision 0105): `home_version` (time, cause yaml/import/preset/
  arrange/restore, data: JSON of every row of `home_tile`, `home_widget`, `home_group`, `home_bookmark`, `home_info`,
  `home_icon` and the `home_look` setting) and `home_version_blob` (bytes, an uploaded icon, once by SHA-256).
  `SaveHomeVersion` saves nothing when Home is the same as in the last version and keeps `HomeVersionsKept` (20).
  `RestoreHomeVersion` saves Home as it is first (cause restore), then replaces each table's rows in one transaction,
  IDs included: a widget's key is sealed with its ID, so it opens again. Columns are copied by name: a version from
  before a migration restores, a column it lacks takes its default. The background isn't part of a version.
- Home's layouts (`homelayouts.go`, migration `00055`, decision 0109): the main layout is `home_tile`, `home_group` and
  `home_look`, unchanged; `home_layout` (slug fixed when made, name, position, `new_cards` show/hide, `look` JSON),
  `home_layout_group` and `home_layout_tile` (category, position, span, hidden, pinned) hold the others, and a
  version holds them too (cause `layout`: before one is removed). **The layout rides in the context**
  (`WithHomeLayout`, `HomeLayoutOf`): `HomeTiles` (main rows with the layout's fields laid over them), `SetHomeTile`
  (shared fields to the main row, the rest to the layout's), `AddHomeLink`, `DeleteHomeTile` (a link leaves every
  layout), `SetHomeOrder`, the group functions and the `home_look` UI setting follow it. `HomeNewCardsHidden` tells
  `home.Build` to hide a card the layout has no row for. `AddHomeLayout` copies the layout in the context.
  Migration `00056` adds the version cause `share` (importing a shared layout, decision 0110).
  `CurrentHomeSnapshot` / `HomeVersionSnapshot` are for comparing (`internal/homeversion`), never sent out.
- Routes (M11, migration `00019`, decision 0025): `route` (source, proxy, name, host, path, backend, tls, enabled,
  device_id of the proxy) rewritten whole by `SaveCycle` from `State.Routes`, read back by `LoadState`. Certificates are
  `health` rows of kind `cert` (not_before / not_after in `detail`).
- IPAM (M16, migration `00024`, decision 0031): `interface.vlan_all` (the port passes every VLAN tag); `ip_conflict`
  (ip, sorted device IDs, since, last seen, missing cycles) rewritten whole by `SaveCycle` from `State.Conflicts`, read
  back by `LoadState`. The IP addresses page itself is computed (`internal/ipam`), not stored.
- Subnet VLANs and virtual addresses (`subnet_vlans.go`, migration `00096`, decision 0208): `subnet_vlan` and
  `ip_record.virtual`, written only by the API, read by `LoadState` into `State.SubnetVLANs` / `State.VirtualIPs`.
- Address records (`ip_records.go`, migration `00092`, decision 0199): `ip_record` (one per address: name, description, contact, status `in_use | planned`, and optionally
  a device without a foreign key, its name when saved, its interface, a MAC). Written **only** by the API (`AddIPRecord`, `UpdateIPRecord`, `DeleteIPRecord`), never by a
  cycle and not part of `LoadState`. The status has no `CHECK`, so another one needs no table rebuild. `LeftAt` isn't stored: `IPRecords` reads from the events when the device left the address.
- Subnet names (`ip_subnets.go`, migration `00094`, decision 0200): `ip_subnet` (the network, its name). `SubnetNames`, `NameSubnet` (an empty name removes it); written **only** by the API.
- Exposure (M17, migration `00025`, decision 0032): `router.vpn_servers` (JSON) and `router.upnp` (JSON, NULL = not
  read); `exposure` (key, kind, source, label, since, last seen, missing cycles) and `exposure_source` (the sources
  whose exposures are tracked), both rewritten whole by `SaveCycle` from the diff state.
- Check-ins and restore tests (`checkin.go`, migration `00081`, decision 0157): `backup_checkin` (a link's SHA-256, its schedule, the last call) and `restore_test` (by
  `backup.System` key). `RecordCheckIn` and `SaveBackupMarks` save what is told together with its event. Not written by a cycle.
- Backups (M18, migration `00026`, decision 0033): `backup_info` (one row per source + kind + device, the
  `model.BackupInfo` as JSON) and `backup_state` (key, status, since, first seen), rewritten whole by `SaveCycle`.
- Updates (M19, migration `00027`, decision 0034): `update_info` (`model.UpdateInfo` JSON per source + device +
  product) and `version_state` (key, device, kind, name, version, digest, since), rewritten whole by `SaveCycle`;
  `release_cache` (online lookups' JSON, error, fetched at: `ReleaseCache`, `PutReleaseCache`); `setting` (key →
  value: the app's switches, the version What's new was seen for); index `event_subject` (`EventQuery.Subject`).
- Configs (M20, migration `00028`): `config_blob` (gzip text by SHA-256, once), `config` (each config's latest,
  rewritten by SaveCycle), `config_version` (a row per change; 500 per config kept; unused texts dropped). The state
  loads each latest text (`State.Configs`); `Configs`, `Config`, `ConfigVersions`, `ConfigText` serve the API.
- Upgrades (M19): `Open` copies an existing database (`VACUUM INTO <path>.pre-upgrade`, record
  `<path>.pre-upgrade.json`) before applying pending migrations and puts it back (owner kept) if one fails.
  The record says `unfinished` until the last migration ran: `install.sh` waits for that, and an upgrade that was cut off keeps its first copy (decision 0167).
  A database with a newer schema than the binary's is refused (`ErrNewerSchema`, decision 0131). `Restore` sets the current
  one aside (`AsideFile`), `ReadBackup`, `SchemaOf` (read-only), `LatestSchema` serve `rackward rollback` / `version`. The
  `upgradetest` build tag adds a migration that always fails (live check only).
  `TestUpgradeFromEveryRelease` upgrades each release's demo database (`testdata/store/synthetic-releases/`, one per release
  from `make upgrade-fixture`) and fails if any table loses rows or the store reads back less than was there.
- Media libraries and storage (migration `00036`, decision 0046): `storage_area` (`model.StorageArea` JSON,
  rewritten by `SaveCycle`), `media_library` (per app: `MediaLibrary` JSON, last error, tried at; written by
  `SaveMedia` only for the libraries it is given, dropped with the app), `media_app.torrents`,
  `media_app.folders` (migration `00037`: root folders, disks, save paths, Plex libraries); the Media page's
  settings are the `media` UI setting (`MediaSettings`).
- Usage (`usage.go`, migration `00080`, decision 0156): `usage_info`, each machine's last reading per source, rewritten whole by `SaveCycle`. No history.
- Power (`power.go`, migration `00029`, decision 0036): `power_info` (each reading as of its last read, rewritten whole by
  `SaveCycle`), `power_rollup` (per reading and hour: samples, sum / max watts, sum of load %, added by `SaveCycle` from
  fresh reads only, pruned with check rollups by `PruneChecks`), `power_feed` (a device or an unlinked rack item on a
  UPS / PDU / plug reading, at an outlet; written **only** by `SetPowerFeeds` from the API, one feed's list in one
  transaction; a linked rack item is stored as its device, and moves to the item when the device leaves; cascades with the item, or a device in no rack). Price, currency and rated
  watts per UPS are `setting` rows (`power.*`).
- Notes (M22, `notes.go`, migration `00030`, decision 0037): `note` (subject `device:<id>` | `service:<id>` | `""` = the
  lab, kind `note` | `runbook`, title, Markdown body, version), `note_version` (every save, all kept; saving the same
  text again makes no version; `UpdateNote` with a stale version is `ErrConflict`), `attachment` (bytes in the DB, ≤ 25 MB,
  once per note by SHA-256; cascades with the note), `credential_ref` (subject → *where* its login is kept; the API
  refuses secrets). Written **only** by the API; no foreign key to `device` (a note outlives its device). `NoteList`
  searches title, body and attachment names with `LIKE` (wildcards escaped), newest change first.
  M29 (migration `00041`, decision 0057): `note_link(note_id, kind, target)` holds every `[[link]]` of a note's latest text
  (kind `note` = by ID, `title` = by lower-cased title, resolved when read; `device`, `service`), **rewritten in the same
  transaction as each version** (`AddNote`, `UpdateNote`; `Open` indexes older notes once). `NoteBacklinks` (by ID, or by
  title when it's the oldest note of that title), `NotesMentioning(kind, targets…)`, `NoteRefs` (ID, title, kind, subject:
  what the picker and the page resolve links with). `note.review_every` (0 | 3 | 6 | 12 months) and `reviewed_at`: set by
  every save that changes the text and by `MarkNoteReviewed`; changing only the interval is no version and no review;
  `NoteInput.ReviewEvery` nil keeps it; `NoteQuery.Due` lists the notes due by a time. `EventQuery` gained `DeviceIDs` and `Since`.
- `nas_port(device_id, serial, mac, port)` (migration `00086`): confirmed Synology NAS network cards. Only
  `SetNASPorts` replaces them. One NAS per MAC, one MAC per known jack. Port zero leaves the jack unknown.
  A confirmed member can share its own bond's MAC. Rechecking an edit uses DSM's
  reported membership and ignores a MAC supplied by a previous manual assignment.
  `LoadState` includes them in `State.NASPorts` only for the matching serial. Removing the NAS clears its rows.
- `health_accepted(device_id, kind, name, status, reasons, note, accepted_by, accepted_at)` (`accepted.go`, migration `00087`, decision 0190): health items that are fine as they are. Only
  `AcceptHealth` writes it; `LoadState` applies it (`State.AcceptHealth`). `guest_fine_off` also holds machines.
- `wifi_manual(device_id, ap_id)` (`wifi_manual.go`, migration `00068`, decision 0136): which access point a device is on, said by hand. Never written by
  a cycle; loaded as `State.ManualWiFi`. One per device, no circles, gone with either device.
- Kubernetes (`cluster.go`, migration `00071`, decision 0139): `cluster_info`, each cluster's apps and links as of its last read, rewritten whole by SaveCycle. `link.speed_mbps`
  (migration `00070`) is the speed given to a cable added by hand; a scan never writes it.
- Floor plans + Wi-Fi (M23, `floor.go`, `wifi.go`, migration `00031`, decision 0038): `wifi_info` (each AP's radios and
  clients as of its last read, rewritten whole by `SaveCycle`, read back by `LoadState`). `floor` (name, size in metres,
  drawing JSON: walls with a material + named rooms, optional raster image ≤ 10 MB by content, never SVG), `floor_item`
  (a device at most once across floors and `SET NULL` with it; a jack with a label unique per floor and 1–24 ports; a rack;
  a patch panel; anything else), `jack_port` (a port's label and a device port it's wired straight to, one jack per device
  port), and `rack_cable.jack_id / jack_port`: the in-wall run into a rack is a rack cable that leaves the rack and ends at
  the jack, its `exit` the jack's name ("<floor> · <jack>[ / n]", kept in step on renames). Written **only** by the API
  (`AddFloor`, `UpdateFloor` (refuses shrinking under what's drawn or placed), `ScaleFloor` (everything, one transaction),
  `DeleteFloor`, `SetFloorImage`, `FloorImage`, `AddFloorItem`, `UpdateFloorItem`, `DeleteFloorItem`, `SetJackPort`
  (takes over a cable that already leaves the rack there, else lays one; rewiring removes the old run unless it carries a
  routed link, which is only detached)). `UpdateRackCable` plugging a run's far end into a port ends the run.
- Assets (M24, `assets.go`, migration `00032`, decision 0039): `asset` (a device by `device_id`, at most one record per
  device, no foreign key: the record outlives the device; or anything else by name; status `in_use | spare | retired`,
  vendor, model, serial, quantity (1 for a device), purchase date, price per unit in cents (NULL = not recorded), seller,
  warranty until (the last day covered), end of life, location, spare-parts bin, a short note). Written **only** by the
  API (`AddAsset`, `UpdateAsset`, `DeleteAsset`; dates are real `YYYY-MM-DD` days, a warranty can't end before the
  purchase) and by `SaveWarrantyEvents`, which sets `warned_for` to the warranty date it announces and inserts the
  `warranty_ending` event in one transaction (skipped when the date changed meanwhile or was already announced).
- Share links (M25, `share.go`, migration `00033`, decision 0041): `share` (token, title, spec = what was chosen as JSON,
  parts = the drawn SVGs as JSON, created / updated, optional expiry, creator, views, last viewed). Written **only** by the
  API (`AddShare`, `SetShareParts` (refresh), `DeleteShare` (revoke), `ShareViewed`); `ShareByToken` loads the images,
  `Shares` / `ShareByID` don't. The token is stored as is so the owner can copy the link again: what it opens is scrubbed.
  Pictures are PNGs in `share_image` (migration `00064`, decision 0132), read one at a time (`ShareImage`); they go with their share.
- Account (`account.go`, migrations `00020` + `00035`, decisions 0027 + 0044): `admin_account`, one row: username,
  bcrypt hash, `recovery_hash` (SHA-256 of the recovery code) and `replaces_config` (the config hash it stands in
  for). Written only by the API; `DeleteAccount` is `rackward reset-login`.
- Login sessions (`session.go`, migration `00043`, decision 0061): `login_session` (hash = SHA-256 of the cookie's token,
  never the token; cred = SHA-256 of the password hash it was opened with; expires_at in Unix seconds). Written only by
  the API; `LoginSessions` drops the expired ones as it reads.
- View-only users (`user.go`, migration `00077`, decision 0145): `user_account` (name unique whatever its case, role, bcrypt hash or "" = can't sign in,
  enabled, stay, comment). `login_session.user_id` and `api_token.user_id` point at it, NULL = the admin account; deleting a user deletes both.
  `ErrNoUser`: a token or session for a user who is gone.
- The sign-in app (`signinapp.go`, migration `00078`, decision 0146): `sign_in_app` has one row at most, its secret sealed by the caller. `user_account.issuer` + `subject` say who
  someone is there, unique together; empty for users made in Rackward. Going back below 00078 deletes the people who came in that way, with their tokens.
