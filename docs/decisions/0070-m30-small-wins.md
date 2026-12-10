# 0070 — M30: checks off, device inventory export (mDNS left for the test pass)
Status: accepted
Date: 2026-12-09
Builds on: 0011 (service checks), 0024 (reading service pages for the start page), 0044 (the port map export), 0050 (the
rules for M27–M31), 0055 (token routes)
Amends: the M30 checklist in four places (below): where *Export* is, what checks off also stops, the columns, mDNS

## Context
M30 is two small things for people who run Rackward next to other tools: a switch that stops it probing and checking the
lab (another tool monitors), and the inventory as a file. The plan says "Devices → *Export*", but Rackward has no Devices
list page: devices are on the map, the device pages, Assets and Labels. The third item, mDNS names, is marked optional and
depends on the systematic test pass finding many devices without a name. That pass hasn't run.

## Decision
**`services.checks: false`** (default true; `RACKWARD_SERVICES_CHECKS` too) means Rackward makes no connection of its own
choosing to a service:
- `serve` doesn't start the check loop: no checks, no discovery probes, no `services.manual` checks.
- **Page reads stop too.** `services.identify` reads every web service's page for the start page (0024). That is a probe,
  so `IdentifyOn()` is false whenever checks are off, whatever `identify` says. `DiscoverOn()` likewise.
- **Stored checks are paused once at start** (`CheckLoop.PauseAll`), not left as they were. A service that was down would
  otherwise stay down forever on Home, in `/metrics`, the summary and the alert engine. Paused is what a disabled check is
  already, and everything skips it. Turning checks on again resumes them like re-enabled checks (status unknown first,
  so no `service_up`).
- Said where it matters: the Services page and every device page (a note, also on a device with no services), `check-config`
  prints `checks on|off` plus a warning naming what is off (and a second one when `services.manual` lists checks that won't
  run), the start-up log, and `rackward checks` refuses (exit 1) without opening the database.
- **Not stopped**, because the person configured or clicked them, and they are reads, not monitoring: sources (the
  collectors), media apps, Home widgets, the certificate check when a source is added (0049), and media app suggestions
  when the setup is opened.

**The inventory export** is `GET /api/devices.csv` and `GET /api/devices.md`, both with a `read` token:
- One row per device that `GET /api/devices` lists, with **the same filters** (one shared `filterDevices`), so an
  export never disagrees with the list.
- Columns: Name, Kind (a guest adds its kind: `server (lxc)`), Vendor, Model (the resolved product name when known),
  Serial, Addresses (management first), MACs, Rack (`R1 · U10–11`), Floor, Connected to, **Host**, Sources, Status, **Last
  seen**, **ID**. The plan's "where it is: rack and U / floor / switch port" is three columns plus Host: a VM is where its
  host is. Last seen and ID are added so that a row can be matched to the next export.
- **Connected to** is the far end of each of the device's links, `name port`. A switch, router, access point or unmanaged
  switch lists only links to other network devices (its uplinks), not every client on its ports. A Wi-Fi device adds its
  access point (`ap-01 (Wi-Fi)`), from the controller's association (0045). A port that isn't known says `port unknown`.
- **Floor** is the floor the device is placed on, or the floor its rack is placed on.
- Status is the device's status; a device no longer seen is `gone`.
- CSV is RFC 4180 with CRLF and a UTF-8 byte order mark (Excel misreads accents without one). Names come from the
  network, so a cell starting with `=`, `+`, `-` or `@` gets a leading `'` and a spreadsheet won't run it as a formula.
  Markdown is one table under a heading. Pipes and backslashes are escaped, line breaks become spaces, `<` becomes
  `&lt;`. File names are `rackward-devices-YYYY-MM-DD.{csv,md}`.
- **Where in the app**: the map's download button (the port map menu, 0044) gains a *Device inventory* section, and
  Settings gets *Export the device inventory* next to *Export the port map*. There is no Devices page to put it on, and
  M30 doesn't add one.

**mDNS is not built.** Its own condition ("only if the systematic test pass finds many devices without a name") can't be
met before that pass. The item stays unticked in `docs/milestones.md`. If the pass finds the gap, it is built then, with
its form, guide and setup-guide section.

## Consequences
- With checks off, Home tiles have no status dot, Services lists only what was found before (paused), and no new service
  is found. That is what was asked for: Rackward describes the lab, another tool watches it.
- Nothing new reaches a token beyond what `GET /api/devices` and `/api/devices/{id}` already show. The M27 secret scan
  covers both new routes (they're in `tokenRoutes`).
- No dependency added: `encoding/csv` from the standard library.
