# 0051 — VMware ESXi over SNMP, as a quirk of the snmp collector
Status: accepted
Date: 2026-12-02
Amends: 0017 (the snmp collector), 0022 (ESXi was on the "Later" list)

## Context
ESXi was on the roadmap's "Later" list (decision 0022). A standalone ESXi host has two read paths: the vSphere API
(HTTPS, a read-only role) and its built-in SNMP agent. Issue #1 proposed SNMPv3 first:
- the agent is **read-only by design**, because it has no SET support;
- it needs no vSphere login and no license feature;
- the `snmp` collector already brings v3, the per-request bounds, the walk format and the scrubber.

A 6.7 U3 host (SNMPv3, SHA1/AES128) was walked on 2026-12-02. Its agent serves:
- SNMPv2-MIB and IF-MIB (vmnics, vSwitches, vmks);
- ENTITY-MIB: one entry with the hardware's vendor, model and serial, as class **backplane(4)**, not chassis(3);
- VMWARE-SYSTEM-MIB (product, version, build, update);
- VMWARE-VMINFO-MIB (VMs, their NICs' MACs and port groups);
- HOST-RESOURCES-MIB.

It serves **no** BRIDGE-MIB, LLDP-MIB or ipAddrTable. hrStorageTable names volumes only by path
(`/vmfs/volumes/<uuid>`); the datastore's display name is not in any MIB it serves.

An 8.0 U3 host (nested under VMware Workstation, same day) serves the same tables in the same layout. The
differences:
- the OSDATA volume (VMFS-L, ESXi 7+) is in hrStorageTable as a fixed disk, like a datastore;
- a VM without VMware Tools has the guest OS "E: tools not installed";
- a VM that never ran has an all-zero MAC;
- the `snmp` firewall ruleset shows off until the agent starts, then on.

Both releases offer only SHA1 and AES128 for v3. Neither answers a SET: no response, nothing changed.

## Decision
- **Not a new kind.** ESXi is a quirk of `snmp` (`esxi.go`), keyed on what the agent says: sysObjectID
  `.1.3.6.1.4.1.6876.4.1`, as MikroTik is keyed on its enterprise. sysDescr ("VMware ESXi 6.7.0 build-…") only
  fills the version when VMWARE-SYSTEM-MIB is missing. A config entry stays an ordinary SNMP device.
- **Extra columns** under the VMware entry of `vendorRoots`, walked only from agents under enterprise 6876:
  - `vmwProdName`, `vmwProdVersion`, `vmwProdBuild`, `vmwProdUpdate`;
  - `vmwVmDisplayName`, `vmwVmGuestOS`, `vmwVmState`;
  - `vmwVmNetName`, `vmwVmNetNetwork`, `vmwVmNetConnected`, `vmwVmMAC`.

  `vmwVmConfigFile`, `vmwVmUUID` and the disk/controller tables are not read: they would only add identifiers
  to scrub.
- **Host:**
  - kind `server`;
  - vendor, model and serial from the top ENTITY-MIB entry (contained in 0) of class backplane(4). That class is
    accepted only from ESXi agents (`hostEntity` in `esxi.go`); `entity()` still reads chassis(3) only, so no
    other vendor's record changes;
  - OS "VMware ESXi", version `<version> U<update> (build <build>)`, else from sysDescr. From 7.0 the
    version's third number is the update ("8.0.3" is 8.0 U3), and then " U<n>" isn't added;
  - no vendor guessed from the enterprise number: VMware makes the OS, not the box.
- **Guests** go in `Snapshot.Guests`, as Proxmox's do (the `snmp` collector reported none before):
  - one per vmwVmTable row, `GuestKind` vm, parent `self` (the host's key), keyed as below;
  - status up when powered on, down when powered off or suspended, else unknown;
  - OS is the first line of what VMware Tools reports. An "E: …" or "W: …" status in its place is not an OS, so
    the OS stays empty;
  - each NIC is a virtual interface named as ESXi names it ("Ethernet 1", else `nic<n>`), with its MAC,
    `Bridge` = the port group, and link up when connected.

  The MACs are normalised like every other MAC (`aa:bb:cc:dd:ee:ff`, lowercase). One that `model.UsableMAC`
  refuses (a never-run VM's all-zero MAC) is left empty. They are what lets `correlate` find VMs in switches' MAC
  tables. The agent gives no guest IPs.

### How guests are keyed
- **Key `vm:<VM ID>`**, `GuestID` `<VM ID>`. The VM ID is the vmwVmTable index, which is the host's own VM ID
  (the one `vim-cmd vmsvc/getallvms` lists; checked on both hosts). This is the same shape as Proxmox's
  `qemu:<vmid>`.
- **The key is only unique within the snapshot** (model.go). Across cycles a guest is matched by host + guest
  kind + guest ID (0008), so two ESXi hosts can each have a `vm:1`.
- **Not the name:** a renamed VM stays the same guest.
- **Not `vmwVmUUID`:** it would be one more identifier to read and scrub, for no gain on a standalone host.
- **A VM registered on another host is a different guest there**, because its parent and ID are the other host's.
  Merging it across hosts would need vCenter, which this collector doesn't read.
- **Health:**
  - `vendorHealthRoots` (new) are walked like `vendorRoots` but only when `collector.HealthDue`;
  - for ESXi, that's hrStorageTable;
  - fixed-disk (VMFS) and network-disk (NFS) rows become `storage` items named by the path's last element,
    with `UsedPct` and the sizes in `Detail`. Each column is walked on its own, so a row can arrive without its
    size or use; it is then `unknown`, with no use, rather than 0 % used;
  - RAM-disk rows (boot banks, scratch) and memory are skipped. OSDATA can't be told from a datastore over
    SNMP, so it is reported too: its filling up matters as much;
  - a walk with the table lists the host in `HealthRead`; one without (health not due) doesn't.
- **Scrubbing:**
  - VM names are names;
  - NIC names, port groups and volume paths are labels (a volume UUID ends in the host's MAC);
  - VM MACs are MACs;
  - the guest OS is free text.

## Consequences
- Pointing an `snmp` source at an ESXi host now gives its VMs as the host's guests, with their MACs. Before, it
  gave three interfaces and no guests. The MACs are what lets `correlate` put a VM behind the switch port it's
  seen on. That wasn't checked end to end: no switch was read in the test network.
- A VM deleted on the host stays in the inventory as gone, like every guest except Proxmox's. Decision 0048
  removes only Proxmox's, whose guest list is complete or an error. Treating vmwVmTable the same way would be
  a change to 0048, left for later.
- Datastores show by UUID, not by name. Reading names would need the vSphere API, a separate future collector.
- A host read over both SNMP and a future vSphere collector would merge by MAC/serial as usual.
- Fixtures: `testdata/snmp/esxi-6.7u3` and `testdata/snmp/esxi-8.0u3` (both recorded, scrubbed).
- The issue also asked for each VM's memory and vCPUs. `model.Device` has no field for either, and adding one
  belongs to its own change, so they aren't read.
