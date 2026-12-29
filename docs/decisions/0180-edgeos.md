# 0180 — Ubiquiti EdgeRouter (EdgeOS)
Status: accepted
Date: 2026-12-28
Amends: 0028 (routers)
Amended by: 0183

## Context
An EdgeRouter isn't managed by UniFi, so the UniFi source doesn't see it. SNMP gives its ports and addresses, but no DHCP leases, forwards or WAN state. EdgeOS documents no API.
Its web UI has one, and a user of the level *Operator* can read the configuration and the leases through it (tried on an ER-X, 2026-12-28).

## Approaches
- **The web UI's API** (chosen): one login, JSON, and an Operator can't change anything.
- SSH and `show …` commands: a new dependency, text to parse, and a login that can run commands.
- SNMP only: what it adds is little (above).

## Decision
- **Source `edgeos`** in `collector/router`, filling the same `info` as the others. GETs of `/api/edge/get.json`, `/api/info` and three `/api/edge/data.json` parts.
- **Two things besides GETs:** the login (`/api/login2`; the form on `/` for EdgeOS 2) and one message on the UI's statistics stream (`/ws/stats`), which subscribes to `interfaces`.
  The stream is the only place with link state, MACs and the address a provider gave. It is required: without it every port would look down.
- **The session is kept** until a read fails (how EdgeOS refuses an old one isn't documented), instead of a login every cycle.
- **What is a WAN:** the interface of the default route in use. For when that is gone: the default gateway or the next hop of a static default route, the forwards' WAN interface, or masquerading out of an
  interface that gets its address by DHCP or PPPoE. Masquerading alone isn't enough, since hairpin NAT goes out of the LAN.
- **WAN state** is no link, no address, or no default route. EdgeOS doesn't probe the line by itself.
- **Forwards** come from the Port Forwarding page and from destination NAT rules, with their firewall groups filled in. Left out: rules with `exclude`, and rules for traffic
  that comes in from one of the router's own private networks, which open nothing to the internet.
- Passwords, keys and users in the configuration have no field in the wire types, so they are dropped as they arrive.

## Consequences
- **No ARP table:** the API has none. Leases and reservations are listed, but devices don't get on the map from them, since a lease doesn't say a device is there.
- Not read: VPN peers, load balancing groups, config history.
- An undocumented API can change with any firmware. The formats are from EdgeOS 3.0.1's own scripts and a recording of an ER-X
  (2026-12-29, no port forwards in it); EdgeOS 2's login is from memory of it and not tried.
- A part with nothing in it can come as `""` instead of an object, so every answer is read with `""` as null.
- A lease's end is read as UTC: dhcpd.leases(5) says so, the date has that format, and Vyatta's config script never sets `db-time-format local`.
  Not confirmed against a router's clock.
