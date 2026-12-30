# 0193 — Centec switches (CentecOS) over SNMP

Status: proposed
Date: 2026-12-30

## Context
A Centec V530-24T8X on CentecOS 6.0.1.r1, read as an ordinary SNMP device, showed as "other" without vendor, model or serial. Its agent says little:

| | What it answers |
|---|---|
| `sysServices`, BRIDGE-MIB, Q-BRIDGE-MIB | nothing: the usual signs of a switch are missing |
| `sysObjectID` | `1.3.6.1.4.1.27975.99.5301`. 27975 is Centec Networks at IANA. FS sells Centec's switches and publishes a MIB of its own under it |
| ENTITY-MIB | one row, with model (`24T8X`), serial and version, but no class and no "contained in" |
| IF-MIB | complete: `eth-0-1` to `eth-0-32` and the VLANs, every port the same `ifType`, copper or cage |
| IP-MIB: addresses, ARP | numbers the interfaces differently from IF-MIB: an address of a VLAN looked as if it was on a port. Every ARP entry is "static" |
| LLDP-MIB | its own side only; the chassis ID is the MAC as text. VLANs are in the table of local ports |
| `27975.42.1.1` | the ports again. FS's MIB names columns 2, 7, 8, 9 and 15 (name, speed, duplex, reset count, bandwidth), but not 31, 33 and 41 to 44 |

## Decision
- **A known family makes it a switch, not the enterprise number.** The family is read from sysDescr (`CentecOS software, V530 24T8X, Version …`), and must be in a
  short list. The V530's sysObjectID counts too when sysDescr is something else. Any other device under 27975 only gets the vendor's name; its kind is
  worked out as before.
- **ENTITY-MIB without classes:** when no row has a class, and exactly one row names a model or a serial number, that row is the device. For every vendor. With two such
  rows, or any class at all, nothing changes: a module is never taken for the switch it is in.
- **The kind of a port comes from its model,** by its number, and only for a model somebody recorded: V530-24T8X, 24 × RJ45 and 8 × SFP+. That a port is 10G doesn't
  say that it is a cage, so other models keep plain Ethernet ports.
- **Addresses without an interface,** and none of the link-local networks between its own parts (169.254.0.0/16), which every such switch has alike.
- **A neighbour heard on a VLAN is dropped:** no cable ends in one.
- **`NoMACTable` when the agent has nothing about bridging,** so that the MAC tables of the switches around it can place it (0188). Not when a part of the read failed.
- **A cable never ends on a switch's VLAN interface.** The switch's own MAC is also its VLANs', so 0188 put the cable on `vlan200`. Now the port is unknown. For any switch.
- **The front panel says "approximate".** The number and type of the ports are from a distributor's data sheet; no photo of a V530-24T8X was found. The two rows with
  odd numbers on top are how other V530 models look. To check it: a photo of the front, then `checked: true` in `gear/centec/v530-24t8x.yaml`.

## Not included
- **The devices in its ARP table.** They are static entries, which 0181 leaves out. Reading them would add every host of the management network without a cable: ARP says who has
  an address, not which port they are on.
- **`27975.42.1.1`:** IF-MIB has the same, and the other columns aren't documented.
- **The MAC table and VLANs in FS's MIB** (`27975.11.…`): this switch answers nothing there. Not written without a recording.
- **Choosing a device's type by hand.** The store can already lock a kind; the API and the page for it are a change of their own.

## Testing
A scrubbed recording of the switch (`testdata/snmp/centec-v530-24t8x-6.0.1`), and tests for what it is, its ports, its neighbours, the change from "other" to a switch
(same device, name, cables), and the MAC tables around it. The recording was also read over the network, from a stand-in agent: first by v1.32.0, then by this version on the
same database. Then the switch itself was read live, in an inventory of about 200 devices where it was already "other": it became a switch with its name, place and cable, and no other
device's details, link or place on the map changed.
