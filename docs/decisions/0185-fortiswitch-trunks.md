# 0185 — FortiSwitch trunks, and cables in an aggregate that LLDP hears on the aggregate
Status: accepted
Date: 2026-12-29
Amends: 0006 (link rules), 0017 (SNMP)

## Context
Issue 59: FortiSwitches managed over FortiLink showed the same cable twice, missed the second cable of an aggregate, and had logical trunk names in place of ports. Recordings of a FortiGate 120G (FortiOS
8.0.3) and two FortiSwitches (124G and 124G-FPOE, FortiSwitchOS 8.0.0) show why:
- Trunks have ifType 54, not 161. `ifStackTable` doesn't have them (tried by the reporter), and LAG-MIB has no row per port. Only a text of Fortinet's own, `1.3.6.1.4.1.12356.106.3.1.0`, says which ports are in which trunk.
- LLDP neighbours are reported on the trunk's ifIndex, one row per cable. Which port of its own a cable is in, the switch doesn't say.
- MAC chassis IDs are spelled out (`"02:00:00:00:00:07"`) instead of six bytes, and the table of the neighbours' addresses leaves the length out of its index.

`correlate` took one neighbour per reported port, and compared ports by name only. Two switches that both report on their trunks never agreed.

## Decision
**The snmp source reads the text**, from FortiSwitches only, and reports the trunks as bonds and their ports as members. It reports a neighbour where the switch does: on the trunk. A text that is cut short
loses its last trunk, whose last port could be half a name.

`internal`, which IF-MIB calls Ethernet, is the switch's own address and not a port. The reporter's UniFi gateway gives a FortiSwitch's chassis MAC
for the port it is connected to, and that MAC is on `internal`: such a cable's port is unknown. The switch's own description of a port may say where it goes, but a text someone typed is no evidence.

**`correlate` knows what a report on a bond means,** for every source:
- A bond with one port is that port.
- On a bond, each physical port of the neighbour is a cable. On a port, a second report of the same neighbour still is the same cable.
- An end that reports its bond agrees with the other end naming a port in it, and the cable is in that port. So one end that reports its ports is enough to know both.
- When both ends report on a bond of several cables, each names the other's ports and nothing says which goes to which. Every cable is there once, with the port one side names and the bond on the other side.
  Port 25 to port 25 is likely, but the order of the ports is no evidence, so it isn't filled in. The evidence says so, and the map names the ports the cable can be in
  ("port25 or port26"). A cable added by hand sets it, and when that leaves one port of the bond without a cable, the last cable is in that one.

**`diff`:** a cable named by its bond in one cycle and by its port in the next is the same cable. An aggregate that loses a cable reports that one, not that the other one moved.
Before this, each of two switches put the cable between them in the inventory once, by its own trunk. The second entry is dropped quietly, also when it already went down. The map
puts a cable on a bond in the sockets of the bond's ports.

## Consequences
- The map draws an aggregate as one line with its number of cables and their speed together. The port map says which bond a port belongs to and that the exact cable isn't known.
- LACP partners of FortiSwitches aren't read: their LAG-MIB numbers the trunks on its own, and LLDP says more. With LLDP off, the cables of a trunk come from the MAC tables only.
- The recorded FortiGate has no LAG-MIB, so which ports are in its `fortilink` aggregate isn't known. Its cables are: it reports LLDP on its ports.
- MAC tables and VLANs of FortiSwitches weren't in the recordings. They are read from the standard tables, as before.
