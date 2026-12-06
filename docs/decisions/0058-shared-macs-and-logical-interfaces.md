# 0058 — A MAC two LLDP identities share identifies neither; logical interfaces stand for their port
Status: accepted
Date: 2026-12-05
Amends: plan §6 (identity merge), the snmp collector's port mapping

## Context
Two contributed fixes for Junos EX switches (PRs 3 and 4):
- Every EX switch has `00:0b:ca:fe:00:00` on its internal `bme0` interface. Correlation merges records that share any MAC,
  so two switches became one. The fix adds the MAC to `model.UsableMAC`, next to the VRRP ones.
- Junos (12.3, non-ELS) puts LLDP local ports, bridge ports and LAG members on logical units (`ge-0/1/0.0`) and advertises a
  port as the unit's ifIndex. The fix mapped units to their port by name, for Juniper agents only (sysObjectID).

Both work on the switches they were seen on, but each answers one vendor. A list of shared MACs lags behind every vendor that
has one, and a vendor gate leaves the same layering on other agents (VLAN sub-interfaces, other NOSes) unmapped.

## Decision
**Different LLDP identities veto a merge.** Two groups that each report their own LLDP chassis MAC (a self-reported record's
`ChassisID`; observed records don't count), with no chassis in common, are two devices. The veto applies to MAC and management-IP
evidence, not to a shared serial, which stays the strongest identity. A MAC whose merge this vetoes is *shared*: it is dropped
from both devices' MACs and from the interface-by-MAC index, so it identifies neither (no FDB entry, diff match or gate duplicate
lands on one of them by chance). The `UsableMAC` entry for the Junos MAC stays: it also covers switches with LLDP off.

**Logical interfaces stand for the port under them, for any vendor.** In the snmp collector, an LLDP local port, bridge port or
LAG member that is a logical interface is mapped to the physical port or aggregate under it: from IF-MIB `ifStackTable` (now
walked), followed down while each layer has exactly one interface under it; without a stack entry, by the name `<port>.<number>`.
A physical port is never mapped; an aggregate only to an aggregate (`ae0.0` → `ae0`), never to a member. An LLDP local port ID of
subtype 7 (locally assigned) becomes an alias of the port, since it is what neighbours report.

## Consequences
- Only snmp and unifi report a device's own chassis ID today, and both report the device's base MAC, so a device read by both
  keeps merging. A device whose sources disagree on its chassis ID would now show twice, with a note saying why.
- A database holding two switches merged before this splits in place: the first keeps the stored device and its history, the
  second is a new device (`TestMergedSwitchesSplit`).
- The ifStackTable path is tested on synthetic walks only; the name rule is what was seen on the EX2200s.
