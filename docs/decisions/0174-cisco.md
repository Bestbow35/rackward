# 0174 — Cisco switches, wireless controllers and access points

Status: accepted
Date: 2026-12-28
Amends: 0017 (generic SNMP), 0060 (presets of the SNMP source)

## Context
Asked for by somebody whose network is a Cisco switch and Cisco access points. An SNMP source read such a switch only in part. Replaying 40 recordings of real Cisco devices (LibreNMS's test
data, used on this machine only, nothing of it is in the repository) through the parser showed what was missing:

- **No model, serial or version** on every Catalyst that can be stacked: ENTITY-MIB puts its chassis inside a stack entry, also when it is alone.
- **Hardly any cable to an end device.** IOS and IOS XE keep a MAC table per VLAN and give VLAN 1's when none is named.
- **No neighbours.** They are in CISCO-CDP-MIB; LLDP is off until somebody turns it on.
- **No VLANs on ports, no port channel members, no PoE:** all in Cisco's own MIBs.
- **Ports that aren't there:** a 24-port SG350X listed 208 (every port of every switch it could be stacked with), a Catalyst 9300 those of every uplink module that fits.
- **No access points.** One under a controller answers no SNMP itself.

## Decision
- **A quirk of the `snmp` collector, not a new one** (`cisco.go`, `ciscowifi.go`), for agents whose sysObjectID is Cisco's or Airespace's. *Cisco* on the Sources page is a preset with its own
  guide. A Cisco device already added as an SNMP device gets all of this too.
- **The MAC table of each VLAN in use** is read under the community `<community>@<VLAN>` (v1, v2c) or the context `vlan-<VLAN>` (v3), as Cisco documents, unless the device serves Q-BRIDGE-MIB
  (the small business switches do). Each is a raw file of its own, `vlan-<VLAN>.txt`. A VLAN without an answer is given up after two tries of 2 s and not asked again for 15 minutes; after
  four of them the rest wait for the next read. It is a warning, never a failed read. When no VLAN answers, the warning says what to configure.
- **What a switch hears over CDP becomes a device** when it is a Cisco access point, phone, switch or router and has an address or MAC: observed (what the device or its controller says about
  itself wins) and merged by that address or MAC, never by name. Everything else over CDP (a hypervisor, a server) is only a neighbour: its own source brings it.
- **Links found over CDP count as LLDP's do** (100 from both ends, 80 from one). Their evidence says CDP.
- **Wireless controllers** give access points, radios and clients from AIRESPACE-WIRELESS-MIB, which AireOS and the Catalyst 9800 both serve. The 9800 leaves clients out of it, so
  CISCO-LWAPP-DOT11-CLIENT-MIB fills the list up, without band or signal. An access point without a controller gives its own from CISCO-DOT11-ASSOCIATION-MIB.
- **Ports not present are left out**, and those of an absent IOS XE module. The management port comes after the numbered ones, as on the front.
- The chassis inside a stack counts for every vendor: that is ENTITY-MIB, not Cisco.

## Consequences
- Tried on recordings of real switches and controllers, replayed over the network, and the v3 contexts through net-snmp 5.9.4. **Not on a real device.** The access points without a controller
  are from the MIBs alone.
- A computer behind a desk phone has no cable: the port already leads to the phone. The same as with a phone that speaks LLDP.
- A stack is one device with the model and serial of its first member.
- Transmit power is left out: the controller gives a level (1–8), not dBm.
- Not read: temperatures, fans and power supplies (CISCO-ENVMON-MIB), and Meraki, which is managed in its maker's cloud.
