# 0209 — Your own type for a device

Status: accepted
Date: 2026-12-31
Amends: 0142 (only the name could be changed)

## Context
A device that no source reads itself is known from another one's view of it, such as a router's ARP table, and is then a client, whatever it is. A provider's
router in front of your own is the usual case. As a client it is drawn as a small pill, is on the map only with a cable, and nothing is said when it goes
away. Adding it a second time by hand, as a router, gives an IP address conflict and a device whose state nobody knows. A user asked to change its type.

## Decision
- **Any discovered device that isn't a guest can be given another type**: *Change type…* on its page and in the map's side panel, `PUT /api/devices/{id}`
  `{"kind": "router"}`. The choices are those of a device added by hand, without the unmanaged switch: no source sees one.
- **The type is an ordinary locked field** (`manual_fields`), like the name (0142). The map, alerts, lists, exports and metrics go by it.
- **The source's type is kept next to it** (`device.reported_kind`, migration 00097), read again on every scan and shown on the device page. An empty type, or the
  source's own, goes back to it at once.
- **Where the type decides what a source can do with a device, only the source's counts** (`SourceKind()`): whether a UniFi access point can be rebooted, whether
  a controller's list decides that a device was removed, which Synology ports can be assigned.
- **Cables are worked out as before.** `correlate` sees what the sources report, so a wrong choice can't move a cable.
- **A device changed into a router, switch or access point loses *Fine when it's off*** (0190): the network hangs on it.
- Nothing is written to the device or its source.

## Consequences
- A client that becomes something else counts as a device in the summary, the metrics and Assets, and `device_gone` and `device_back` are raised for it.
- A device whose type is changed to client leaves the map when no cable to it is known.
- Guests are left out: their host says what they are. A device added by hand has its type under *Edit*.
