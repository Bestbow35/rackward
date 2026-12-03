# collector/snmp — M8 (decision 0017)
Any device that answers SNMP v1, v2c or v3. **Read-only:** GET, GETNEXT (v1) and GETBULK only; there is no SET
code. Access setup: `docs/setup-guide.md` §9. Fixtures: `testdata/snmp/`.

- `Fetch` walks only the columns in `oids.go` (`walkRoots`, plus `vendorRoots` by sysObjectID). Each request has a
  3 s timeout and 1 retry, all under the cycle's ctx. The system group must answer; a timeout later fails the
  read; other per-subtree errors become warnings (`_missing.txt`).
- Raw files: `walk.txt` (one varbind per line, `walk.go`) and `target.txt` (the address read; an IP there is the
  device's management IP). `Parse` is pure.
- Interfaces: name = ifName if unique, else ifDescr, else `if<n>`; the other is an alias; ifAlias is the label.
  Loopbacks are skipped. `PortIndex` counts physical ports by ifIndex.
- MAC table: Q-BRIDGE (fdbId → VLAN via dot1qVlanCurrentTable) or BRIDGE-MIB, status self/invalid dropped.
  Bridge port → ifIndex via dot1dBasePortIfIndex; a bridge port without one gets a virtual `BridgePort<n>`.
- LLDP: the local port number is resolved through lldpLocPortTable (by name/alias, MAC), falling back to the
  same ifIndex. Chassis/port IDs: a MAC (subtype 4 / 3) is normalised; an IPv4 network address is printed;
  anything else is text.
- ENTITY-MIB: the top chassis (class 3, contained in 0) gives model, vendor, serial, version.
- LAG MIB: members' `BondParent`, `LACPPartner` (system MAC) and `LACPPartnerPort`.
- Vendor quirks (`vendor.go`) are keyed only on what the agent says (sysObjectID / sysDescr):
  - MikroTik SwitchOS: IF-MIB names are user labels, so ports are `Port<ifIndex>` (like the swos
    collector), the text is the label, and model/version come from sysDescr.
  - MikroTik: serial and version from MIKROTIK-MIB, SFP cages from its optical table.
  - Juniper: LLDP local ports, bridge ports and LAG members can be logical units (`ge-0/0/1.0`), so each is mapped
    to the physical port or aggregate under it; an LLDP port ID of subtype 7 (the unit's ifIndex) becomes an alias.
- Scrubbing: `Scrub(walk, mapper)` keeps only the OIDs above and maps names, labels, serials, MACs and IPs
  in values **and table indices** (FDB rows, ipAddrTable, LLDP management addresses).

| Fixture | What |
|---|---|
| `swos-2.18/` | CRS317-1G-16S+ on SwitchOS 2.18, v2c, scrubbed recording (2026-11-22). IF-MIB, BRIDGE-MIB, MikroTik OIDs |
| `synthetic-lldp/` | **SYNTHETIC**, hand-written from the MIBs: LLDP-MIB, Q-BRIDGE, ENTITY, LAG MIB, ipAddrTable |

### UPSes and PDUs (M21, decision 0036, `power.go`)
One probe GET (`upsIdentModel`; on APC agents also `upsBasicIdentModel` and `rPDU2IdentModelNumber.1`); an agent that
answers is read further with GETs of its scalars and walks of its outlet columns. APC PowerNet UPS (`upsBasic`,
`upsAdv`, `upsHighPrec`: state from `upsBasicOutputStatus` + the state flags, outlet groups), RFC 1628 UPS-MIB (output
source, battery status, per-line volts / watts / load, alarms, rated power), APC rPDU2 (total watts, energy, outlets).
The UPS's serial is the device's; an APC card's default sysName "Unknown" becomes the UPS's name or model. `WatchPower`
GETs four state OIDs for the UPS watch. Scrubbing maps the UPS / PDU serials and names.

| Fixture | What |
|---|---|
| `apc-smx3000/` | Smart-UPS X 3000 with an AP9630 card, v2c, recorded 2026-11-26, hand-scrubbed (serials, MAC, address) |
| `synthetic-apc-onbattery/` | **SYNTHETIC**: the same with the mains pulled (output status 3, flag 2, 95 s on battery) |
| `synthetic-upsmib/` | **SYNTHETIC**, from RFC 1628: an Eaton on battery, battery low, battery-bad alarm |
| `synthetic-apc-pdu/` | **SYNTHETIC**, from PowerNet-MIB: an AP8853 rPDU2 with three outlets |
