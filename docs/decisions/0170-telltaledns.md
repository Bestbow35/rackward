# 0170 — TelltaleDNS
Status: accepted
Date: 2026-12-28
Amends: 0030 (DNS and DHCP servers), 0155 (widgets of our own)

## Context
TelltaleDNS is a self-hosted DNS resolver and ad blocker with a documented REST API and API tokens that can only read. Rackward reads Pi-hole, AdGuard Home and Technitium
already; this is the same job for one more server.

## Approaches
- **A fifth kind in `collector/dns`** (chosen): the reader fills the same vendor-neutral `info`, and everything after it exists.
- Reuse the Technitium reader: no, the two APIs share nothing.
- Its Prometheus metrics: no records and no device names in them.

## Decision
- **Source `telltaledns`**, GET only, with a token of scope `read` as a bearer token: `system/info` (required), `blocking`, `upstreams`, `records`, `clients`, `dhcp/leases`.
- **Its leases are names only.** TelltaleDNS runs no DHCP server: what it lists are its router's leases and mDNS names. They become name hints (`NameLease`), never leases or pools.
  Devices named in it by MAC or address are `NameChosen`; a match by network or client ID isn't one device and names nothing.
- **Blocking is off only when it is paused for everyone.** A pause of one group is part of using it, not a warning.
- **A cluster is read through one node.** `blocking` lists the node asked first; only that row counts. `clients` is asked with `lastSeen=false`, which spares the other nodes.
- **Only A, AAAA and CNAME records are kept**: the others are dropped as they arrive, since a TXT record can hold a secret.
- **A widget of our own** (Homepage has none): the totals of the last 24 hours from `stats/summary`, borrowing the source's token.
- New releases come from GitHub, like the other DNS servers'.

## Consequences
- Not read: records inside its authoritative zones (the API gives their number only) and conditional forwards.
- No icon in the bundled set yet, so the source and its card get a drawn one.
- Written from the API document of 0.14.0 and tried on a real 0.14.0 in Docker (2026-12-28), but for names from a router or mDNS, and clusters.
- In a container it names itself by the container's ID. `build` takes that for no name, for every DNS kind; the source's name is used.
