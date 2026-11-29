# 0030 — M15: DNS and DHCP servers, and where device names come from
Status: accepted
Date: 2026-11-25
Amends: 0011 (which devices service discovery probes), 0016 (an eighth health kind), 0008 (how a merged device's
name is chosen); continues past M13 / M14 while their live checks wait (owner's call, as in 0029)

## Context
M15: Pi-hole, AdGuard Home, Technitium and Kea — local records, DHCP leases and reservations, upstreams, blocking
on/off; names from DNS/DHCP feed device naming "below manual, above MAC-vendor guesses"; DNS server down / blocking
disabled → events. Done-when: clients get real names from DNS/DHCP; stopping the DNS server raises one alert.

Started while M13 and M14 still wait for their live checks, at the owner's request ("continue building").

Found while designing:
- **None of the four is in the lab** (the UniFi gateway serves DNS and DHCP). As for M12 (0022), they are built from
  their API documentation and tested on synthetic fixtures.
- **Read-only access:** Pi-hole v6 has none (an app password can change settings; its login is a POST). AdGuard Home
  has one user kind. Technitium has users and groups with per-section View permission. Kea's free Control Agent has
  no users beyond optional basic auth, and every command is a POST.
- **Names were "first non-empty"**: self-reported records first, then snapshot order. A UniFi alias and a hostname
  the device announced were worth the same, and which observed source won depended on the order of kinds.
- **DNS/DHCP data is about addresses and MACs, not presence.** A lease outlives the device; a local record can point
  at an address nothing has any more; several records often point at one reverse proxy. Turning them into device
  records (merged by MAC / IP) would invent devices, and a stale lease could glue two devices together.
- **A DNS server on bare metal (a Raspberry Pi) is never probed**: discovery checks guests only (0011). Stopping
  Pi-hole there would raise nothing.
- Pi-hole keeps records and reservations as lines of text, which the fixture scrubber can't reach by field: a name
  in them would pass its leak check (found with the scrubber, before any recording existed).

## Decision
- **One package, four sources** (`internal/collector/dns`): `pihole` (v6 only), `adguard`, `technitium`, `kea`, each a
  normal source (config or Sources page, form + guide, setup guide §5d, fixtures + parser tests). One
  vendor-neutral `info`, one `build`.
- **Read-only, as far as each allows:** Pi-hole: GETs plus one allow-listed `POST /api/auth`, the session kept
  (re-login once on 401). AdGuard: GET, basic auth. Technitium: GET with the token of a View-only user. Kea:
  `POST /` with only `config-get` and `lease4-get-all` (`keaAllowed`). Answers re-encoded through wire types at
  fetch (Technitium's TSIG keys and proxy password, Kea's lease-database password dropped). Pi-hole's text lines
  get wire types that read and write the same text with names in fields of their own; dnsmasq `id:` tags dropped.
  Technitium's zone files are numbered, not named after the zone.
- **Names are ranked** (`Device.NameRank`, correlation only): a self-reported name always wins; among observed
  records, `NameChosen` (a UniFi alias, a DHCP reservation, an AdGuard named client, a local DNS record) beats
  `NameLease` (an announced hostname: UniFi's, a lease's, a router's host hint) beats nothing. Manual names stay
  locked in diff, above all of it. There are no MAC-vendor names; the vendor stays in its own field.
- **DNS/DHCP names are hints, not devices** (`Snapshot.Names`, `model.NameHint`): applied after merging to the
  device with the hint's MAC, else the one device with its address, when they rank higher than its name. They
  never make a device and never merge two. A local A/AAAA record names its address only when that address has one
  name in that server (several are service names on a proxy). Wildcards and disabled records name nothing.
- **The server is an observed device** with its URL's address (M11's pattern), with **port hints** for 53/tcp and
  its web UI. **Discovery probes a device that isn't a guest at its hinted ports only** (on its own addresses), so a
  Pi-hole on a Raspberry Pi is checked like one in an LXC. No existing source hints a non-guest, so nothing else
  is probed that wasn't. Stopping a server fails both checks, which group under its device: one alert, one
  recovery (M6's grouping), no new event kind.
- **Server state is health** (`model.HealthDNS`, an eighth kind, read every cycle): `blocking` off is a *warning*
  (`health_warning`, a notice; back on → `health_ok`), with when a timed pause ends; AdGuard's DNS server not
  running and Kea's `kea-dhcp4` not answering its agent are *degraded* (an alert).
- **Records, upstreams, pools, leases, reservations** travel as `Snapshot.DNS` (`model.DNSServer`), carried like
  routers (0028) into a `dns_server` table (migration `00023`, one JSON row per source). No events. `GET /api/dns`
  joins leases and records to devices; the device page shows a DNS / DHCP card. M16 (IPAM) will read them.
- **The demo lab** gets a Pi-hole on `dns-01`: records, a pool, leases, a reservation that names the demo printer
  "Office printer", and blocking paused during the desk-switch window of its script.

## Consequences
- **Not verified on a real server.** Checked without the lab (2026-11-25), in a rootless network namespace (so a
  fake server could listen on port 53 without root): a fake OpenWrt's ARP clients, named by its leases, were renamed
  by a fake Pi-hole's reservation and local record; the Pi-hole (not a guest) was found and checked on 53 and 80;
  stopping it sent one alert (both ports in it) to a local webhook, starting it one recovery. First owners of a real
  server: `rackward probe pihole|adguard|technitium|kea -record <dir>` and the fixture scrubber (all have wire types).
- A device another source names by an announced hostname can be renamed by a reservation or a record; a device
  nothing else reports isn't added from leases (M16's IPAM will list every leased address).
- Pi-hole 5 (its PHP API) isn't read.
