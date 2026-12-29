# 0181 — The ARP table over SNMP
Status: accepted
Date: 2026-12-29
Amends: 0017 (SNMP), 0180 (EdgeOS)
Amended by: 0186

## Context
A router's ARP table says which devices are on its networks. EdgeOS doesn't give it in its web API, but does over SNMP (tried on an ER-X, 2026-12-29).

## Decision
- The `snmp` source reads IP-MIB `ipNetToMediaTable` (address, MAC, type) and passes it to `AddClients`, like the other routers' ARP tables. IPv4 only.
- **Left out:** the interface of the default route (`ipRouteIfIndex.0.0.0.0`), which on a router is the provider's side; container and VM networks; entries that are invalid or typed in; the device's
  own MACs. Most switches, servers and UPSes have their whole ARP table on that one interface, so
  nothing changes for them; one with a second network (storage) now shows the devices there.
- **Names:** SNMP gives none. The `edgeos` source passes the names of its reservations and leases as name hints, so they land on the devices the same router shows over SNMP.
- An EdgeRouter is read by both sources; correlate merges them by MAC.

## Consequences
- With the internet down there is no default route, so the last one seen counts (`keepWAN`, in memory). The provider's router can still show up as a device after a restart of Rackward
  during an outage, on a second internet connection, and with an agent that has no `ipRouteTable`.
- The three tables are optional: an agent that doesn't answer them still gives the rest.
- Linux keeps an ARP entry for a while after a device leaves, so a device can stay up on the map longer than it is there. The same holds for OpenWrt.
- `ipNetToPhysicalTable` (IPv6 too) isn't read: IPv4 is enough to find a device.
