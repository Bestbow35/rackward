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
  A FortiSwitch numbers the rows, so its columns only belong together while no entry comes or goes: they are read again until the
  addresses are the same before and after (`steadyMACs`). If they never are, the last table that held still is used, or none, with a warning. Never part of one:
  a port with some of its devices missing looks like a cable to the one that is left.
- LLDP: the local port number is resolved through lldpLocPortTable (by name/alias, MAC), falling back to the
  same ifIndex. Chassis/port IDs: a MAC (subtype 4 / 3; six bytes or spelled out) is normalised; an IPv4 network address is printed;
  anything else is text. A management address is read from its index with or without the length before it.
- ENTITY-MIB: the top chassis (class 3, contained in 0 or in a stack, class 11, that is) gives model, vendor, serial, version.
  When no row has a class, the only one that names a model or serial does (decision 0193).
- ARP (decision 0181): ipNetToMediaTable → observed clients, without the default route's interface (`ipRouteIfIndex.0.0.0.0`),
  container networks, typed-in entries and the device's own MACs.
- LAG MIB: members' `BondParent`, `LACPPartner` (system MAC) and `LACPPartnerPort`.
- Vendor quirks (`vendor.go`) are keyed only on what the agent says (sysObjectID / sysDescr):
  - MikroTik SwitchOS: IF-MIB names are user labels, so ports are `Port<ifIndex>` (like the swos
    collector), the text is the label, and model/version come from sysDescr.
  - MikroTik: serial and version from MIKROTIK-MIB, SFP cages from its optical table.
  - EdgeOS: calls its switch, VLANs and internal interfaces Ethernet, so only `eth<n>` is a port; the version is from sysDescr.
  - net-snmp (Linux, the BSDs, UniFi gateways) does too: bridges, bonds, dummy interfaces and `<port>.<vlan>` go by their name (`linuxKind`).
  - VMware ESXi: the host, its VMs as guests and its datastores ("VMware ESXi" below).
  - FortiSwitch (decision 0185, `fortinet.go`): its trunks are bonds, with their ports, from a text of Fortinet's own. A neighbour heard on a trunk is
    reported on the trunk: `correlate` works out the port, with the bytes that went through the trunks' ports (`Snapshot.Traffic`). Its `internal` is its own
    address, not a port.
  - Fortinet, FortiGates too (`fortiAddresses`): the factory address 192.168.1.99/24 is left out when its interface is down or has another
    address in another network. The others have it too, so it would be an IP conflict between all of them. Kept when the device is read at it.
  - Centec (decision 0193, `centec.go`): a switch by its family, not by the enterprise number; port kinds by model; addresses without an interface,
    because its IP-MIB numbers them differently; `NoMACTable` when it has nothing about bridging.
- Logical interfaces (`stack.go`, any vendor): an LLDP local port, bridge port or LAG member that is a logical
  interface (a Junos unit `ge-0/0/1.0`, a VLAN sub-interface) stands for the port under it: from IF-MIB
  ifStackTable while each layer has one interface under it, else the name `<port>.<number>`. Physical ports are
  never mapped, and an aggregate only to an aggregate (`ae0.0` → `ae0`), never to a member.
- An LLDP local port ID of subtype 7 (locally assigned, often an ifIndex) is what neighbours report, so the port
  takes it as an alias.
- Scrubbing: `Scrub(walk, mapper)` keeps only the OIDs above and maps names, labels, serials, MACs and IPs
  in values **and table indices** (FDB rows, ipAddrTable, LLDP management addresses).

| Fixture | What |
|---|---|
| `swos-2.18/` | CRS317-1G-16S+ on SwitchOS 2.18, v2c, scrubbed recording (2026-11-22). IF-MIB, BRIDGE-MIB, MikroTik OIDs |
| `ex2200c-12.3-01/`, `-02/` | Two Juniper EX2200-C on Junos 12.3R12-S21, v2c, scrubbed recordings (2026-12-07). IF-MIB with ifStackTable, BRIDGE-MIB, LLDP, LAG |
| `edgeos-3.0.1/` | An EdgeRouter X on EdgeOS 3.0.1, v2c, scrubbed recording (2026-12-29): IF-MIB, ARP table |
| `fortigate-120g-8.0.3/`, `fortiswitch-124g-8.0.0/`, `fortiswitch-124g-fpoe-8.0.0/` | A FortiGate and two of its FortiSwitches, v3 (SHA256/AES256), scrubbed recordings (2026-12-29): IF-MIB, LLDP, the switches' trunks. No BRIDGE-MIB or ENTITY-MIB recorded |
| `centec-v530-24t8x-6.0.1/` | A Centec V530-24T8X on CentecOS 6.0.1.r1, v2c, scrubbed recording (2026-12-29): IF-MIB, ENTITY-MIB without classes, IP-MIB, its own side of LLDP. No BRIDGE-MIB |
| `synthetic-lldp/` | **SYNTHETIC**, hand-written from the MIBs: LLDP-MIB, Q-BRIDGE, ENTITY, LAG MIB, ipAddrTable |

### VMware ESXi (decision 0051, `esxi.go`)
An agent with sysObjectID `…6876.4.1` is read as a hypervisor. Its sysDescr only fills the version when
VMWARE-SYSTEM-MIB is missing.

- **Extra walks**, only from VMware agents:
  - VMWARE-SYSTEM-MIB product, version, build and update;
  - VMWARE-VMINFO-MIB vmwVmTable (name, guest OS, state) and vmwVmNetTable (NIC name, port group, connected,
    MAC);
  - when health is due (`vendorHealthRoots`), hrStorageTable.
- **Host:** kind server. Vendor, model and serial come from the top ENTITY-MIB entry, which ESXi reports as
  class backplane(4), not chassis. Backplane is accepted only from ESXi agents (`hostEntity`); for every other
  vendor `entity()` still reads chassis only. OS "VMware ESXi". Version `6.7.0 U3 (build 15160138)` on 6.x; from 7.0 the
  update is the third number, so `8.0.3 (build 24677879)`.
- **Guests:**
  - in `Snapshot.Guests`, `vm:<VM ID>` with parent `self` (how they're keyed: decision 0051);
  - up when powered on, down when powered off or suspended;
  - OS from VMware Tools; without Tools the agent says "E: tools not installed", and the OS stays empty;
  - NICs are virtual interfaces with their MAC (none until the VM first runs: ESXi reports zeros),
    `Bridge` = port group.
- **Health:** VMFS and NFS volumes become `storage` items named by the path's last element (ESXi gives no
  datastore name over SNMP). RAM-disk rows (boot banks) and memory are skipped. ESXi 7+ lists OSDATA (VMFS-L)
  as a fixed disk too. A row missing its size or use (a column's walk failed) is `unknown`, not 0 % used.
- **Not served:** BRIDGE-MIB, LLDP-MIB, ipAddrTable. The agent also has no SET support at all.
- **Scrubbing:** VM names → names; NIC names, port groups and volume paths → labels; VM MACs → MACs; guest OS →
  free text.

| Fixture | What |
|---|---|
| `esxi-6.7u3/` | ESXi 6.7 U3 on a mini PC, v3 (SHA/AES), scrubbed recording with health (2026-12-02): 4 VMs, one VMFS volume |
| `esxi-8.0u3/` | ESXi 8.0 U3 nested under VMware Workstation, v3 (SHA/AES), scrubbed recording with health (2026-12-02): one never-run VM without Tools, a datastore and OSDATA |

### Cisco (decision 0174, `cisco.go`, `ciscowifi.go`)
Agents under 1.3.6.1.4.1.9 and .14179 (Airespace).

- **Extra walks** (`ciscoRoots`): CDP, VTP and VLAN membership, PAgP, PoE, ENTITY-MIB's descriptions and ifIndex mapping. The Wi-Fi tables only once `bsnAPName` has rows (a controller) or
  IF-MIB has a radio (an access point of its own): `ciscoWiFiRoots`.
- **One MAC table per VLAN** (`fetchVLANs`): community `<community>@<VLAN>` or v3 context `vlan-<VLAN>`, on the same connection, into the raw file `vlan-<VLAN>.txt`. The plain walk's is VLAN 1's.
  Skipped for agents with Q-BRIDGE rows, for controllers, and when the community has an `@` itself. `quietVLANs` remembers for 15 minutes which ones didn't answer.
- **Ports** (`ciscoRows`): rows with ifOperStatus notPresent and those of an absent IOS XE module are dropped (on a Stratix, `Gi1/1`, one stays while another port of its module is there: an empty cage); `Ap1/1` is virtual; port channels are bonds; the management port is last.
- **Maker** (`ciscoMaker`): `1783-…` is Rockwell Automation, on the switch itself and as a CDP neighbour (decision 0195).
- **CDP** (`cdp`): every row is a neighbour; Cisco access points, phones, switches and routers with an address or MAC are observed devices `cdp:<name>` too.
- **Controller** (`controller`): access points `ap:<radio MAC>` with the MAC of their cable first, clients `client:<MAC>`.
- **Scrubbing:** names, serials, MACs in values and table indices, addresses given as four bytes; a network's name in an index becomes "wifi".

| Fixture | What |
|---|---|
| `synthetic-cisco-catalyst/` | **SYNTHETIC**: a lone C9200L with trunks, a voice VLAN, a port channel, PoE, four CDP neighbours, and VLAN 20's MAC table in `vlan-20.txt` |
| `synthetic-cisco-controller/` | **SYNTHETIC**: a Catalyst 9800 with two access points, one of them gone, and clients in two tables |
| `synthetic-cisco-aironet/` | **SYNTHETIC**: an access point without a controller |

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
