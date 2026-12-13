# 0080 — FRITZ!Box as a source
Status: accepted
Date: 2026-12-12
Amends: 0028 (routers and firewalls), 0079 (a card offers to read its app as a source)

## Context
The owner asked which of the apps Home widgets read could be sources, and chose to build them. The FRITZ!Box is the
most common home router in much of Europe; Rackward had no way to read one, so its devices reached the map only
through other sources.

## Decision
- **A `fritzbox` source kind** in `collector/router`, read over **TR-064** (SOAP), the interface FRITZ! documents
  for applications. It goes through the router package's vendor-neutral `info` and `build`, so it behaves like
  OpenWrt and OPNsense: the box as the router device, online hosts as observed clients, DHCP leases on the Routers
  page, the WAN as a gateway health item.
- **Read-only by the box's own rights.** FRITZ!OS has no read-only role: every setting, even reading one, needs the
  *FRITZ!Box settings* right, which can change everything. But TR-064 lets a user with **no rights at all** call a
  few reads (First Steps v60 §6.1): the host list one entry at a time, and the firmware state. Rackward uses only
  those, with a dedicated user that has every right unticked, plus the IGD's WAN status, which needs no login.
  `fritzCalls` lists the six actions; any other is refused before it's sent (`TestFritzCallsAreReads`).
- **Not read**, because they need the settings right: port forwards, DHCP ranges, Wi-Fi, the box's own device
  details beyond `tr64desc.xml`. The guide says so.
- **Firmware updates** go to `Snapshot.Updates` (product FRITZ!OS); `info` gained `Updates` for it. Reading never
  starts a check.
- **The digest transport** (httpx) now replays a request body that can be read again (`GetBody`), so a SOAP POST
  can answer a digest challenge.
- The address is the box's (`http://<ip>`): TR-064's port (49000, or 49443 for https) is used by itself, so the
  address a Home card offers (0079) works as is.

## Consequences
- Written from FRITZ!'s documents with synthetic fixtures and a fake box over HTTP; no FRITZ!Box in the lab. The
  menu names in the guide follow FRITZ!OS 7.5x/8.x in English.
- One SOAP request per host the box remembers: a box that has seen hundreds of devices takes a second or two.
- A box set up to log in with a password only (no user names) needs a user made for Rackward first; the guide's
  steps make one.
