# 0195 — TR-069 routers, read through GenieACS

Status: accepted
Date: 2026-12-30
Amends: 0028 (routers and firewalls), 0035 (configs)

## Context
Many routers, providers' ones above all, have no API but do have TR-069 (CWMP) management. In TR-069 the router calls a server, the ACS. The owner asked
for such a router as a source, and later to control it.

## Decision
- **GenieACS is the ACS; Rackward reads its API.** An ACS of our own would mean a listener for routers, CWMP sessions and every vendor's quirks.
- **A `genieacs` kind** in `collector/router`, one source per router. `GET /devices/` only. It fills the package's `info`, like the others.
- **Both data models:** `InternetGatewayDevice` (TR-098) and `Device` (TR-181), chosen by the root the device has. What isn't stored is a missing part.
- **Stored values have an age.** The WAN's state and who is connected count only when read within three inform intervals (at least an hour). A router
  silent for longer has the status unknown.
- **Its configuration** (`Snapshot.Configs`) is its writable parameters: the others are states and counters, which would be a change on every read. It
  starts with the capabilities: whether Wi-Fi on/off, name, password and channel are there and writable, with their paths.
- **Secrets are masked at fetch**, by parameter name.
- **Refreshing is GenieACS's work.** Asking it to refresh is a POST that queues a task. The guide gives a provision script instead.

## Consequences
- Reboot and Wi-Fi changes are left for later. They belong in `internal/actions` (0042), aimed at the paths found here.
- Written from the data models and GenieACS's API, then run against a real router, where it read what it should. The tests use made-up devices, not recordings.
