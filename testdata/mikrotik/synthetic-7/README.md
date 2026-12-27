# SYNTHETIC RouterOS v7 fixtures — not a recording

Hand-written from MikroTik's REST documentation, because the lab CRS317 runs
SwitchOS at the time of M1 (decision 0004). Shapes follow RouterOS v7 REST
(every value a string, `.id` keys, `default-name`, `on-interface`, …).

It models the same switch and cabling as the scrubbed SwitchOS recording in
`../../swos/2.18/`, as it would look on RouterOS, using the same fake identities
as the other lab fixtures (switch `02:00:00:00:00:42`, the server `eno5` = `02:00:00:00:00:06`):
- `sfp-sfpplus13/14` = `bond-srv1` → the server `bond0` (LLDP from lldpd: `eno6` / `eno5`)
- `sfp-sfpplus11/12` = `bond-nas` → NAS (no LLDP: LACP partner only)
- `sfp-sfpplus15` → one MAC (the PC), `sfp-sfpplus16` → USW port 25 (LLDP)

Unverified assumptions (check when recording a real RouterOS device, then
replace this directory with a scrubbed recording):
- `ip/neighbor.interface` lists the bond member first for LLDP on a bond slave.
- `monitor-slaves` field names `partner-sys-id` / `partner-port-number`.

M16 (decision 0031): `interface/bridge.json`, `interface/bridge/port.json` and `interface/bridge/vlan.json` add
bridge VLAN filtering: the bonds and `sfp-sfpplus15` untagged in VLAN 1, the uplink `sfp-sfpplus16` tagged only
(10, 40, 50–51, 60), the bonds tagged 10 + 40, `ether1` an access port in VLAN 60. Unverified: field names follow
the REST docs (`vlan-filtering`, `pvid`, `frame-types`, `vlan-ids`, `current-tagged`).

M19 (decision 0034): `system/package/update.json` is the result of an earlier *Check for updates* (7.20.4 → 7.20.6,
stable channel); `system/routerboard.json` gains `upgrade-firmware` (RouterBOOT 7.19.4, 7.20.4 waiting to be installed).

M20 (decision 0035): `ip/route.json` (one static route, one dynamic connected route), `ip/firewall/filter.json`
(counters included) and `snmp/community.json` are menus of the configuration; the parser renders them with the
others it already reads as `RouterOS configuration` (dynamic items and counters left out, the community masked).

Decision 0161: `ip/arp.json` holds the PC on `sfp-sfpplus15` and an address nobody answered for. Fields and states follow
MikroTik's manual (`/ip/arp`); that an incomplete entry has no `mac-address` in REST is an assumption.
