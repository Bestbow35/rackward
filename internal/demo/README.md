# internal/demo — M9 (decision 0018)
The built-in fake lab behind `rackward serve --demo`. Shaped like a real homelab (decision 0063): a UDM-SE gateway,
sw-core-01 (USW-Pro-Max-24-PoE), sw-access-01 (USW-Lite-16-PoE, ap-lounge-01 U6-Enterprise on it), sw-desk-01 (Flex Mini),
ap-hall-01 and ap-office-01 (U7-Lite), sw-agg-01 (CRS317: NAS bond sfp11/12, Proxmox bond sfp13/14, ws-01 on sfp15 seen only
in its MAC table, uplink sfp16 ↔ core Port 25), pve-01 (ProLiant-class, 23 guests) and nas-01 (R740xd2-class, 12 × 16 TB in
2 × RAID-Z2). Never imports or copies anything from `lab/`; every name, address, MAC and serial is invented.

- `New(now)` starts a lab; `Collectors()` are collectors of kind `demo` (`demo-unifi`, `demo-mikrotik`,
  `demo-proxmox`, `demo-truenas`, `demo-proxy`, `demo-router` (M13: the gateway's networks, VLANs, forwards; M17: a WireGuard server, UPnP on with one
  mapping, an SSH forward to build-01 while it runs → `exposure_new` / `exposure_gone`),
  `demo-docker` (M14: monitor-01 runs Docker; six containers, published ports, health checks, two without a port to check)). M18: demo-proxmox's
  nightly vzdump job (win-test excluded: a standing "no backup"; `BackupFail` makes a run fail for media-01 →
  `backup_failed`, a retry at its end works), demo-truenas's replication, cloud sync and local-only snapshots. M19: update reports (Proxmox 9.1 → 9.1.7, TrueNAS
  25.10.1 → 25.10.2, RouterOS 7.19.4 → 7.20.6, sw-core-01 firmware), phone-01 roams to ap-office-01 and back (`PhoneRoams`: two `wifi_roamed`), and ap-hall-01 takes its offered firmware once,
  `APUpgrade` after the start (`version_changed`). No online lookups in the demo. M20: sw-agg-01's RouterOS
  configuration (port 5's comment changes once, `PortRenamed` after the start: `config_changed`) and every guest's
  config. Each reports only what its kind of source would see (no merging), so the
  real correlate / diff / store / checks / alerts run on it. Health only when `collector.HealthDue`.
- `RunCheck` and `Probe` answer service checks and discovery for the guests (the check loop's `RunCheck` and
  `Discoverer`): no network access at all.
- `Script` (one `Period` = 15 min, repeating from start): an IP clash (tv-lounge takes printer-01's address: M16), web app 502, VM running, NAS disk offline → resilver,
  desk switch without power. Tests: `TestTopology` (exact links, no duplicates, one unmanaged-switch
  suggestion), `TestFaceplates` (hint files match), `TestScriptThroughPipeline` (one period through the
  scheduler, check loop and store; every scripted event, then calm).
- `Config(dir)`: the demo's whole config (30 s cycles, no login, loopback, a `logger://` alert target).
- Identifiers: `10.10.0.0/16`, `02:00:00:…` MACs, `DEMO…` serials, invented names. Keep it that way.
- USB printer (`printer.go`): `demo-cups` reports "Label printer" plugged into pve-01 (`AttachedIP`, no address or link
  of its own), its queue healthy and its one supply at 60 %. `TestUSBPrinter`.
- Power (M21, `power.go`): `demo-power` reports a UPS (mains gone 2:00–3:00 each period, battery low from 2:30), a
  metered PDU on it, a plug under sw-desk-01 (off while it has no power) and pve-01's controller reading. `serve --demo`
  seeds `PowerFeeds` once on a fresh database.
- Notes (M22, `notes.go`): `Notes` (a lab-wide runbook and note, runbooks / notes on gw-01, sw-core-01, pve-01,
  nas-01) and `Credentials` (where each login is kept), written by `SeedNotes` once on a fresh demo database;
  `SeedPower` does the same for the power feeds. `TestBlastRadiusAndDRDoc` checks M22's Done-when on the demo.
- Floor plan (M23, `floor.go`): a second AP (ap-office-01, core Port 2) and 7 wireless clients with signals (UniFi-like
  `WiFi`). `SeedFloor`, once on a database with no floor and no rack: rack-01 (12U) with gw-01, a 24-port patch panel
  cabled to sw-core-01, sw-core-01 and sw-agg-01; the "Ground floor" (16 × 10 m, walls, rooms), both APs, 7 wall jacks
  (`DemoJacks`: 6 ports wired through the panel's back, 3 not) and placed devices, 3 of them wireless clients that calibrate
  the coverage. `TestFloorPlanDoneWhen` checks M23's Done-when on the demo.
  It also seeds seven made-up rooms (decision 0213); htpc-01 and tv-lounge are in the living room.
- Assets (M24, `assets.go`): `Assets`, seeded once on a fresh demo database by `SeedAssets` with dates relative to the day:
  every infrastructure device priced, sw-core-01's and gw-01's warranties ending within 30 days (two `warranty_ending`),
  sw-desk-01's ended, pve-01 at end of life in 60 days, a UPS that isn't an inventory device, spares in three bins (SFP+
  modules, a disk, patch cables) and a retired router. The demo's currency is "€". `TestAssetsAndLabels` checks M24's
  Done-when on the demo (totals, warranties soonest first, once-only events, a label's QR link opens the device page).
- Address records (`ip_records.go`, decision 0199): `IPRecords`, seeded once on a fresh demo database by `SeedIPRecords`: a virtual IP, a planned NAS, two devices no source
  reads (one with who to ask), descriptions of discovered addresses, and two that don't agree with the network (decision 0206): another access point, and a planned device that is there.
- Subnet names (`ip_records.go`, decision 0200): `SubnetNames`, seeded with the address records: the one its DHCP server calls "dhcp" is "Clients".
- Widgets (M32–M33, `widgets.go`): `SeedWidgets` puts a widget on every recognised demo card whose app has answers in
  `widgets/*.json` (Pi-hole, NPM, Plex, Tautulli, Seerr, Prowlarr, qBittorrent, Radarr, Sonarr, OpenWrt, FileFlows), one per app
  and host. `WidgetTransport` answers their requests in process, through the real read-only guard and adapters; a
  stopped guest refuses, so its card goes stale. The answers are the synthetic fixtures of `testdata/widgets`
  (`TestDemoWidgetAnswers` keeps them equal). No network.
- Media stack (decision 0087, `media.go`): Seerr, Sonarr, Radarr, Prowlarr, FlareSolverr, qBittorrent, FileFlows and
  Plex (and a Discord bot on bot-01, a custom app: decision 0134) answer in process through `MediaTransport`, read by the real fetcher. Requests stand still at every stage the
  Media page explains (to approve, nothing found, stalled, import blocked, not released yet, ready), and others move on
  every 15 minutes; the libraries differ in a few titles. All titles are made up. `TestDemoMedia`. No network.
- Home's layout (M36, `homelayout.go`): `SeedHomeLayout` gives a fresh demo Home an info strip (a greeting, the clock,
  this host's resources, a web search), a *Docs* bookmark group of public documentation links, and two tabs (*Lab*,
  *Media*). It does nothing once Home has an info strip, bookmarks or page settings. The `uptime-kuma` container
  carries `homepage.*` labels (`demoHomeLabels`), so its card shows a suggestion in edit mode.
- Usage (`usage.go`, decision 0156): every Proxmox guest and host has processor, memory and running time; `demo-linux` reads web-01 once more the way node_exporter does
  (two filesystems, 14 waiting updates, a restart needed: a standing warning).
- Check-ins (`checkins.go`, decision 0157): `SeedCheckIns` writes two scripts once on a fresh demo database, one in order and one that went silent, and one tried restore.
