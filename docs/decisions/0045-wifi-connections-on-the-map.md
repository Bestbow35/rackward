# 0045 — Wi-Fi connections on the map
Status: accepted
Date: 2026-11-29
Amends: 0009 (map rules: a device could only be joined by a cable), 0038 (Wi-Fi data fed the floor plan only)

## Context
Wi-Fi cameras appeared on the map joined to nothing. The UniFi controller already said which access point each was
on (decision 0038 stores it), but only the floor plans used it. The collector also gave every camera from the
Protect list an Ethernet interface, including the ones the same controller has as wireless clients.

## Decision
- **A Wi-Fi connection isn't a link.** It stays what it was, a report in `wifi_info`, read when the map and device
  pages are drawn (`diff.State.Associations`: one access point per device; the newer read wins, then the stronger
  signal). It is never stored as a link, so a roaming device raises no `link_down`, no alert, and adds no cable to
  the port map, labels or racks.
- `GET /api/topology` adds `wireless` for pairs that are both on the map; `GET /api/devices/{id}` lists the device's
  access point, or every device on an access point.
- The map draws them as dotted arcs from the access point, colored by signal (the floor plan's levels), labelled
  with the band; cards carry a Wi-Fi chip; the layout puts new devices under their access point. Devices already
  placed don't move.
- Which devices show by default is unchanged (0009): wireless **clients** (phones, laptops) don't appear on the map
  because they're on Wi-Fi; they're listed on their access point.
- A **Wi-Fi button** on the map shows them all (`?wifi=1`, kept per browser, off by default): every present device on
  an access point that's on the map, marked `wifi_only`. They're drawn as pills in a block by their access point,
  with unlabelled arcs until pointed at. They don't count in the up / down tally, take no room in the layout and their
  places aren't saved, so they follow a device that roams; one that is dragged keeps where it was put.
- UniFi: a Protect / Access / Talk device the controller has as a wireless client gets a `wireless` interface, not
  `ethernet`.

## Consequences
- Only sources that report associations draw these: UniFi today. Other controllers need their collector to fill
  `Snapshot.WiFi`.
- A wireless camera from another maker is a *client* to the controller: it is drawn only with the Wi-Fi button on,
  like any client without a cable.
- Mesh uplinks between access points and the blast radius of an access point don't follow Wi-Fi yet.
