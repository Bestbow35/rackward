# 0161 — Clients from RouterOS, and clients without an address

Status: accepted
Date: 2026-12-27
Amends: 0028 (routers), 0137 (Linksys Velop)

## Context
A user with a MikroTik router, DHCP on Pi-hole and a Velop in bridge mode had 23 leases and 16 of those clients missing: the MikroTik source listed no
clients, and leases only name devices another source sees (issue 25). Two cameras on the Velop were missing as well, because the mesh gave no address
for them (issue 26).

RouterOS 7 keeps an ARP entry (`stale`) long after its host has left; users clear the table with a script. Taken as it is, everything that ever visited
would stay online.

## Decision
- **RouterOS's ARP table (`GET /ip/arp`) gives clients**, by the rules of the other routers, which are now in one place (`Snapshot.AddClients`): observed `client:<mac>`
  records, not the router's own MACs, named by the router's own DHCP leases when it has any.
- **An entry counts when a host is there now.** `reachable`: yes. Any other (aged, typed in, added for a lease): only when the bridge's MAC table still has the MAC. Where no
  MAC table can tell (an interface outside the bridges, or a table that comes back empty), what the router learned counts and what was typed in doesn't.
  `failed`, `incomplete`, disabled, invalid and published (proxy ARP) entries never do.
- **Not the internet's side**: the interfaces in the interface list `WAN`. Without that list, the interface of a router's default route, unless that is a bridge or its only network.
- **A device a mesh says is connected is a client, also without an address** (`Seen.Connected`; Velop). An ARP entry without an address stays out.

## Consequences
- After the update a MikroTik source can add many clients at once, which are news once.
- A silent device leaves after the MAC table's five minutes, two scans later. It is a client: it doesn't alert.
- Address and lease of a client without an address come from another source, by its MAC.
- Written from MikroTik's manual and tested on fixtures. The user who asked offered to try it.
