# 0038 — M23: floor plans, wall jacks and the Wi-Fi heatmap
Status: accepted
Date: 2026-11-26
Amends: 0019 (a rack cable that leaves the rack can end at a wall jack), 0022 (M23's checklist); continues past M13–M22
while their live checks wait (owner's call: build everything, then test)

## Context
M23: draw or upload a floor plan; place APs, wall jacks, patch panels, cameras, any device; trace wall jack → patch
panel → switch port (into the M4 / rack cabling); a Wi-Fi heatmap from AP positions + client signal, marked as an
estimate. Done-when: a wall jack traces to its switch port; APs show coverage on the plan.

Found while designing:
- The UniFi collector already fetches `stat/device` and `stat/sta`. They carry each AP's `radio_table` (settings,
  often `"auto"`) and `radio_table_stats` (the running channel and transmit power, clients, channel use), and each
  wireless client's `ap_mac`, `signal` (dBm: how well the AP hears it), `noise`, `radio`, `channel`, rates. The
  parser dropped all of it. No other collector reads Wi-Fi yet (OpenWrt's rpcd ACL doesn't cover `iwinfo`).
- A cable that leaves the rack (0019) already says where it goes in free text ("office jack 7"): the in-wall run.
  The patch panel's back port is `r<N>`, its front `<N>`; the rack draws runs leaving the rack.
- 0022: floor plans stay optional and never block the small-lab path; many labs have no rack.
- A client's signal is measured at an unknown spot. It says nothing about coverage on a plan unless the client is
  placed on it.

## Decision
- **Wi-Fi data** (`model.WiFiAP`: radios + clients, `Snapshot.WiFi`): UniFi reports, per AP, every radio (band 2.4 /
  5 / 6, channel and transmit power from what the radio runs, else its settings, else its maximum; antenna gain;
  width; clients; channel use) and every wireless client on it (its device, MAC, band, channel, signal, noise, rates,
  satisfaction). Correlate gives the AP and each client device IDs; diff carries it per source like power (a failed
  source keeps its last); the store keeps it whole in `wifi_info` (migration `00031`). No events. No new endpoint or
  permission (setup guide §3 says what's kept).
- **Floors are drawn by the user** (migration `00031`, store `floor.go`, written only by the API; discovery never
  reads or writes them): `floor(name, width_m, height_m, drawing, image)`. Coordinates are metres from the top-left.
  The drawing is walls (segments with a material: drywall, wood, glass, brick, concrete, metal) and rooms (named
  polygons), stored as JSON, checked against the floor's size. An uploaded image (PNG / JPEG / GIF / WebP by content,
  ≤ 10 MB; **never SVG**: it can carry script) is stretched over the whole floor; the UI sets the depth from its aspect
  ratio, and *Set scale* (two clicks on something of known length) rescales the floor and everything on it in one
  transaction (`ScaleFloor`). Served with its type confirmed by its bytes, a sandbox CSP and an ETag.
- **Placed items** (`floor_item`): an inventory device (at most once across floors), a wall jack (a label unique per
  floor, 1–24 ports), a rack, a patch panel (a `patch` rack item, for one that isn't where its rack is), or anything
  else (a label and an icon). A device's item survives the device (`SET NULL`); a rack's or panel's goes with it.
- **Wiring a jack port** (`SetJackPort`, one transaction): either **into a rack** (an item's port: a panel's back
  `r7`, a switch port), stored as **the rack cable itself**: a cable that leaves the rack at that port, with
  `rack_cable.jack_id / jack_port` (columns added by `00031`) and its `exit` set to "<floor> · <jack>[ / port]" and
  kept in step when the floor or jack is renamed. An existing cable that already leaves the rack there is taken over;
  else a new one is laid (white, copper). The rack view needs no change to show where the run goes. Or **straight to
  a device's port** (`jack_port.device_id + iface`) for labs with no rack; one jack per device port. Rewiring or
  unwiring removes the old run, except a cable that carries a routed discovered link (0019), which is only detached.
  Plugging a run's far end into another rack port ends the run. Deleting a jack or floor keeps its runs in the rack,
  leaving to the old name.
- **The trace** (`internal/floorplan.Traces`, pure): jack → in-wall cable → through each patch panel (back `rN` ↔
  front `N`) along the cords → the first port that isn't a patch panel's. A linked item's port is its live
  interface (a drawn `p7` is the port at index 7; `bmc` is the server's controller, 0019; `nic` the device). The end
  says whether the port is up, its speed and PoE, and **what discovery sees on it now** (its links, a bond member's
  bond's links too). Problems are named: not wired, nothing in the panel's other side, the cable leaves the rack
  again, an item not linked to a device, a loop. `JacksAt` gives the reverse: the device's ports page names the jack.
- **The coverage estimate** (`internal/floorplan.Coverages`, pure; drawn by `web/src/coverage.ts`, same formula):
  `signal(d) = ref − 10·n·log10(max(d, 1 m)) − Σ walls crossed`, with `ref = transmit power + antenna gain − free-space
  loss at 1 m` per radio (defaults when not reported, marked *assumed*), and per-material, per-band wall losses
  (typical published values: drywall 3/4/5 dB … concrete 12/18/22, metal 25/30/32 at 2.4/5/6 GHz). **n is fitted from
  placed wireless clients**: the AP hears each at a known distance through known walls, which (assuming the client
  sends at 15 dBm) is a measured path loss; n is the median over clients ≥ 1.5 m away, per band, else pooled over the
  floor's other bands, else a typical indoor value (2.2 with walls drawn, 3.0 without), clamped to 1.6–6. Each placed
  client shows its measured and expected signal; the fit's mean error is shown. Only APs on the same floor count (no
  bleed between floors). The heatmap colours the best AP's signal per cell (≤ 40 000 cells) in five bands (≥ −55
  excellent, −65 good, −72 fair, −80 weak, weaker) and is **always labelled an estimate**, never a survey.
- **API**: `GET /api/floors` (floors, every jack's trace, every floor's coverage, the vocabulary), `POST /api/floors`,
  `PUT|DELETE /api/floors/{id}` (PUT takes a drawing of up to 2 MB), `POST /api/floors/{id}/scale`,
  `GET|PUT|DELETE /api/floors/{id}/image` (PUT: the raw bytes), `POST /api/floor-items`,
  `PUT|DELETE /api/floor-items/{id}`, `PUT /api/floor-items/{id}/ports/{port}` (→ the port's new trace).
  `GET /api/devices/{id}/ports` adds each port's `jacks`. Writes are in the audit log. Rack cables add `jack_id` /
  `jack_port`.
- **UI**: Network → **Floor plans** (`#/floors[/<floor>[/<item>]]`): floor tabs; tools Select (drag to move), Wall
  (with material; ends snap to walls, nearly level lines straighten), Room, *Set scale*, *Place…*; the coverage per
  band with its legend; a side panel per selection: a jack's ports with their trace hop by hop (and a dashed line to
  the rack on the plan) and wiring form; an AP's radios and its clients weakest first; a placed client's measured vs
  expected signal; walls, rooms; floor settings (size, image, remove). A switch port's panel links to its jack.
- **Demo**: a second AP (ap-office-01 on core Port 2), 7 wireless clients, and, once on a fresh demo database, a 12U
  rack with a 24-port patch panel cabled to the core switch and the ground floor of a house: walls, rooms, both APs,
  7 wall jacks (6 ports wired through the panel, 3 not), 3 placed wireless clients that calibrate the estimate.

## Consequences
- Coverage is an estimate from a simple model; walls not drawn, furniture, floors above and below, and the client's
  real transmit power all move the truth. The page says so, and shows how far the model is from each placed client.
- Without placed wireless clients, n is a guess; placing two or three things that don't move fixes it.
- Only UniFi reports Wi-Fi today. The shape is generic: OpenWrt (`iwinfo` assoclist) or Omada can fill it later.
- The in-wall run is a rack cable: removing it in the rack view unwires the jack. A cable that leaves the rack and is
  then wired to a jack loses its hand-typed exit text (it becomes the jack's name).
- `styles.css`: the floor plan's classes are `fl-*` (`fp-*` belongs to the faceplate).
