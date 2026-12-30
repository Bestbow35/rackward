# 0195 — Wi-Fi clients from RouterOS

Status: accepted
Date: 2026-12-30
Amends: 0161 (clients from RouterOS)

## Context
A RouterOS access point, or a CAPsMAN with its CAPs, knows which clients are on which radio and how well it hears them, but Rackward read only the ARP
table: Wi-Fi clients were clients without an access point, and none at all when they had no ARP entry yet (issue 91).

## Decision
- **The registration table of the wifi package** (RouterOS 7.13 and later, `GET /rest/interface/wifi/registration-table`) gives each client its access
  point, band, signal and rates (`Snapshot.WiFi`), and makes it a client also without an ARP entry (`Seen.Connected`), with the address and name it asked DHCP for.
- **Which access point**, by `interface` → `/interface/wifi` (a virtual interface through its `master-interface`):
  - an interface that names no CAP is one of the device's own radios. On a CAPsMAN only when `/interface/wifi/radio` lists its radio without a CAP;
  - a CAP's interface (`cap`, else the `cap` of its radio) is matched to `/interface/wifi/capsman/remote-cap` **by MAC address first**: a MAC in the
    name, or in a CAP certificate's common name, that is exactly one CAP's `base-mac` or the MAC it connected from. **Then by identity**, only when exactly
    one CAP has it (or that common name). **Otherwise the access point stays unknown**: the client is a client, without an access point, and the source warns.
- **Each CAP is an access point** of the CAPsMAN's source, `cap:<base-mac>`, with its identity, model, serial, version and base MAC: it merges with the
  CAP's own source by serial number or MAC. It is an observed record: what the CAP says about itself wins. A CAP without a usable base MAC gets no record, and its clients no access point.
- **Not a client:** the row of a station interface, which is the access point the device itself is on. The mode is the interface's own
  `configuration.mode`, else that of its configuration profile (`/interface/wifi/configuration`): REST shows an interface only the profile's name.
- **Read quietly and kept small:** most RouterOS devices have no wifi package, so a missing menu is no warning. Each file is re-encoded through its wire
  type when read: a passphrase a user with the `sensitive` policy would see isn't kept. The read-only group needs nothing new.
- The legacy `wireless` package and its CAPsMAN (`/caps-man`) aren't read.

## Consequences
- A RouterOS access point or CAPsMAN adds its Wi-Fi clients to the map at once, on their access point, with their signal.
- The radios' channels aren't known (RouterOS shows the running channel only to a monitor command): a radio has its band from
  `channel.band`, else from `bands` in `/interface/wifi/radio` when those are all one band.
- `cap` isn't documented; RouterOS 7.25.3 shows `identity@<MAC it connected from>%<interface>` (the MAC of `remote-cap.address`, not `base-mac`), rates
  in bits per second and bands like `5ghz-a`. The fields were checked on a CAPsMAN with one CAP and a radio of its own; the matching stays strict for other formats.
