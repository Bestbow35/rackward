# 0034 — M19: update tracker, version history, Rackward releases
Status: accepted
Date: 2026-11-26
Amends: 0018 (release workflow: notes from CHANGELOG.md, the file attached; install.sh keeps the previous binary and
rolls back), 0013 (one more notice kind); continues past M13–M18 while their live checks wait (owner's call:
"keep building")

## Context
M19: the running version of every device / OS / app / container; the newest release from vendor feeds, GitHub
releases and registry tags (cached, opt-in network fetch); known CVEs (OSV / NVD, cached); "N things need updating"
on the start page; version history (`version_changed` → Logs, device page, "time machine"). Rackward's own version:
shown in the app, semver releases with a CHANGELOG.md, an opt-in daily update notice, What's new after an upgrade,
safe upgrades (DB copied before migrations, previous binary kept, `rackward rollback`), one-click upgrade as an M26
action. Done-when: an outdated firmware and an outdated container listed with the newer version; a firmware change in
the device's version history; the app shows its version and an available newer release; an upgrade that fails its
migration rolls back to the old binary and DB.

Found while designing (live lab, 2026-11-26):
- **The systems know their own updates, through the read-only access Rackward already has**: Proxmox's PVEAuditor
  token reads `/nodes/<n>/apt/update` (38 pending, `pve-manager` 9.2.32 → 9.3.1); TrueNAS's Read-only Administrator
  key reads `update.status` (25.10.3 → 25.10.8, with release notes); the UniFi device list carries `upgradable` /
  `upgrade_to_firmware` (all 7 devices current). RouterOS has `/system/package/update` (last check's result).
  None of these starts a check or downloads anything.
- NVD's CPE dictionary has RouterOS, OpenWrt, OPNsense, pfSense, Proxmox VE, Synology DSM, Unraid, Pi-hole,
  AdGuard Home, Technitium, Sonarr, Plex, qBittorrent; not TrueNAS SCALE, SwitchOS, Radarr or UniFi firmware by a
  usable name. NVD lists versions loosely (`virtual_environment:8.4` for 8.4.x). OSV covers language and distro
  packages, not appliances or firmware.
- The repository is private and has no release yet; there is no "time machine" page (the event timeline and the
  device page are where history is).
- SQLite DDL is transactional per migration, but an upgrade that applies several and fails on a later one leaves the
  earlier ones applied: the old binary would then run on a newer schema.

## Decision
- **Running versions** (diff `versions.go`, state `version_state`, migration `00027`): `os:<device>` (OS / firmware,
  `Device.OSVersion`), `container:<device>` (image + digest), `app:<device>/<kind>` (DNS servers). A fresh read with
  another version raises **`version_changed`** (never on first sight, never on the baseline; a digest change under the
  same tag counts). Media apps raise it from the media loop (`version:media:<name>`). The history *is* those events
  (never pruned), by subject or device. A notice kind, in no preset; Logs *config* category.
- **What systems report** (`model.UpdateInfo`, `Snapshot.Updates`, carried per source like backups, table
  `update_info`): Proxmox `apt/update` (with health; Proxmox VE's newer version + pending package count), TrueNAS
  `update.status` (with health; added to the RPC read allow-list), UniFi firmware (every cycle), RouterOS
  `system/package/update` + RouterBOOT `upgrade-firmware`. Always on: no new access, no new requests to the internet.
- **Online lookups are opt-in** (`updates.online`, default off; a switch on the Updates page stored in a new
  `setting` table overrides the config once used): `internal/feeds` — GitHub latest release per known repository,
  MikroTik's `NEWESTa7.stable`, OpenWrt's `.versions.json`, each image's registry (OCI distribution API, anonymous
  pull token, tags of the same shape, HEAD for the tag's digest), NVD CVEs per product (`updates.cves`, default on
  with online). At most daily per thing (`updates.interval`, ≥ 6h), failures retried after 6h, NVD spaced 6.5 s
  apart (0.7 s with a key), results cached in `release_cache`. Only product / image names and image tags leave the
  host, User-Agent `rackward`: **NVD is asked for the product, never the version**; matching is local. No lookups in
  the demo.
- **`internal/updates`** (pure): `Compare` (numeric parts, `v` prefix, pre-releases first), image references and
  `NewerTag`, the product catalog (feed + CPE per product), CVE ranges (`Version` alone also covers its release line
  when it has two or more parts), `Assess`: a system's own report first, then a feed or the registry; outdated /
  current / unknown; reports that belong to nothing running (RouterBOOT) are items of their own.
- **API / UI**: `GET /api/updates`, `PUT /api/updates/settings`, `POST /api/updates/check`,
  `GET /api/devices/{id}/versions`; Monitoring → **Updates**; the start page says "N things need updating"; the
  device page has *Versions* (what runs, newer, history with dates).
- **Rackward's own version**: `GET /api/about` + `POST /api/about/seen`; the sidebar shows the version (a badge
  when a newer release is known) and links to **About** (version, commit, build date, schema, last upgrade, release
  notes, the release-check switch, how to upgrade / roll back). `CHANGELOG.md` at the root, embedded (root package
  `rackward`); *What's new* is shown once after an upgrade between two release versions (never for dev builds or a
  first install). The release check (`updates.rackward_releases`, default off; a switch on About) asks GitHub's
  `releases/latest` daily, nothing else sent.
- **Releases**: semver tags; the release workflow takes the tag's `## vX.Y.Z — date` section of CHANGELOG.md as the
  notes (no section → no release) and attaches CHANGELOG.md (`make dist`, in SHA256SUMS).
- **Safe upgrades**: `store.Open` copies an existing database (`VACUUM INTO <db>.pre-upgrade`, record in
  `.pre-upgrade.json`) before applying pending migrations; if one fails it puts the copy back (owner kept) and
  returns an error naming it. `install.sh` keeps the running binary as `rackward.prev` when it installs a different
  one, and if the new version isn't healthy within 30 s runs `rackward rollback` (previous binary + pre-upgrade
  database, the new binary kept as `.failed`) and restarts. `rackward rollback` by hand asks first (changes since
  the upgrade are lost). `rackward version` prints the schema version. A build tag `upgradetest` adds a migration
  that always fails, for the live check.
- **One-click upgrade** stays an M26 action (decision 0023): not built here.

## Consequences
- An outdated firmware is listed without any internet lookup for Proxmox, TrueNAS, UniFi and RouterOS (whatever the
  system's own check found: a NAS that can't reach its update server says so as a warning, the last report stays).
- Containers, most apps and OpenWrt need online lookups on to be compared; without, they're *not known*. Private
  images can't be compared (no credentials are used).
- NVD matching over-reports rather than under-reports (a release line matches its patch versions); the page says to
  check the vendor's advisory.
- The release check answers "not found" until the repository is public and has a release.
- `rackward rollback` loses what was recorded after the upgrade; the copy is replaced on the next upgrade that
  migrates.
- The UniFi fixture gains `upgradable` on one switch (7.5.15 → 7.6.11, the lab's next version); the RouterOS
  synthetic fixture gains a package-update answer and RouterBOOT's `upgrade-firmware`; the Proxmox fixture a
  synthetic `apt-update.json`; the TrueNAS fixture the lab's `update.status` (release notes cut to two paragraphs).

## Amendment (2026-11-27, owner)
Builds from source carry a version number instead of a commit hash: the root `VERSION` file (first `0.9.0`, so
`v1.0.0` stays the first release), which the Makefile uses unless `VERSION` is passed (the release workflow passes
the tag and refuses one that differs from the file). `rackward version` prints the version, build date and schema; the
commit (`-dirty` with uncommitted changes) is on the About page and in the start-up log.
