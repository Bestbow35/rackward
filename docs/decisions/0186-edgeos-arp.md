# 0186 — The EdgeRouter source reads its ARP table itself
Status: accepted
Date: 2026-12-29
Amends: 0180 (EdgeOS), 0181 (the ARP table over SNMP)

## Context
To see the devices behind an EdgeRouter you had to add it twice: as `edgeos` and as `snmp` (0181). In the recordings of one ER-X, SNMP adds the ARP table, a port order number and two internal interfaces
(`imq0`, `itf0`); the rest the web API gives too.

## Decision
- `edgeos` takes an optional `snmp_community`. With it, `snmp.ARP` reads the two columns of `ipNetToMediaTable` over SNMP v2c, from the address in the URL. The result goes through the same
  `info.Neighbors` as the other routers' ARP tables, which names the devices from the leases.
- **Which hosts count:** those on one of the router's LANs. The web API says what the WAN is, so the default route isn't needed, and `keepWAN`'s gap (0181: a restart during an outage) isn't there.
- **SNMP that doesn't answer never fails the read.** It is a missing part, and the snapshot lists `client:` as `Unread`, so the devices keep their last state instead of going missing.
- **Only v2c on port 161.** v3 would add five fields to the form. Who needs it, or another port, adds the `snmp` source as before.

## Consequences
- Having both sources stays possible: correlate merges them, without doubles (`TestEdgeRouterOneSource`).
- v2c sends the community unencrypted, as the `snmp` source does. It only allows reading.
- The table was read from a real ER-X by the `snmp` source (0181). This source reads it with the same code, tested against a stand-in agent that serves that recording, not yet live.
