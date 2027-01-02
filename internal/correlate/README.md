# internal/correlate — M1 (the hard part, plan §6)
Input: all Snapshots from one cycle (+ manual devices/links from the store via `CorrelateWith`, M8).
Output: `Result` — one device per real thing, its interfaces and addresses, the links,
plus `unresolved` evidence (LLDP/LACP pointing at nothing known) and `notes`
(refused merges, conflicting evidence, dropped self-neighbours). Pure: no I/O.

## Identity (union-find, strongest first)
serial → LLDP chassis ID (non-MAC) → any shared MAC (device, interface, chassis) → mgmt IP
(one record's mgmt IP among another's addresses). Names never merge devices; they only break
ties when an LLDP neighbour offers nothing else. Two exceptions (decision 0166): a Docker host its manager knows only by host name joins the one
machine that has it, and containers with one name on one host are one. `Result.Joined` lists the records that are part of another's device.

After MAC and management IP, a Redfish `Snapshot.SerialHints` entry can join one unmatched system to one
unmatched server or NAS with the same serial (decision 0184). A hint never sets `Device.Serial` or vetoes a match.

Vetoes: same snapshot (except `observed` records whose MACs one self-reported record all has: the network cards of one
VM, which a controller lists as a client each) · different serials · guest vs physical device · (not on a shared serial) each reports its own,
different LLDP chassis MAC: a MAC that merge would have used is *shared* and identifies neither (decision 0058) · (mgmt IP only) the address is on
different MACs: the MACs of the interfaces each record puts it on, or an observed single-MAC record's MAC
(an ARP entry, a lease, a client). That is two devices on one address (an IP conflict, or a stale entry), so
both keep it and M16 reports the conflict. No MAC known on one side (a bridge the API gives no MAC for): merge.
Merged fields: self-reported records first (an `observed` client entry never wins), then
snapshot order. Device ID = `<collector>/<key>` of the winning record (M2 store assigns its own).
**Names (M15, decision 0030):** a self-reported name wins; among observed records the highest `NameRank` wins
(`NameChosen`: an alias, a reservation > `NameLease`: an announced hostname > 0). Then `Snapshot.Names` hints are
applied (`names()`): to the device with the hint's MAC, else the only device with its address, when the hint ranks
higher than the name it has. Hints never make or merge devices. Manual names stay locked in diff.
Guests: a guest's MAC resolves to its host for link purposes; guests never get links.

## Plugged into (USB)
`Device.AttachedIP` (from `cups`: its server's address) becomes `AttachedID`, the one machine with that address; a VM's or
container's address means its physical host, and a guest whose host isn't known doesn't count. None or several: empty, meaning not found this scan. It is never a link,
never merges devices and never makes one.

## Links (one per physical port; decision 0006)
| Evidence | Source | Conf |
|---|---|---|
| LLDP from both ends, ports agree (or one side's port ID unresolvable but unambiguous; a bond agrees with a port in it) | lldp | 100 |
| LLDP from one end | lldp | 80 |
| LACP partner system MAC = a known device (far end = its bond when the MAC is a bond member) | lacp | 60 |
| MAC tables, switch↔switch: each learned the other, nothing known behind both | fdb | 50 |
| MAC table holds exactly one known device (guests count as host) and no unknown MACs | fdb | 50 |
| Manual (M8): a cable added by hand (takes its ports first) | manual | 100 |
| A switch that never shows a MAC table (`aroundTableless`, decision 0188): the only port of all switches that holds it and no other switch, router, AP or unknown MAC, when the other switches' tables agree; the other devices there are behind it | fdb | 50 |
| Behind a manual unmanaged switch: the known devices in its switch port's MAC table (not an uplink), except those with a cable of their own added by hand | fdb | 50 |
A MAC table entry on a port its device doesn't have (`FDBEntry.NoSuchPort`) makes no link and no suggestion; `Result.NoSuchPorts` lists them.
A device whose MACs behind a port are all clients of an access point (`Snapshot.WiFi`) gets no fdb link: the access point is behind that port. `Result.WiFiBehind` lists them.
An access point on another one's Wi-Fi is not left out: it can have a cable on its other side.
When learned MACs identify one host but match several of its ports, the link keeps the host and leaves its port unknown unless all matches belong to the same bond.
A UniFi group can learn the unique MAC of a Synology bond on just one member. If both groups
report the same active member speeds, DSM confirms the total and there is no competing
device or stronger evidence, report one FDB link between the two groups. Another client,
an unknown address or an incomplete group keeps the normal per-port rules. No physical
port pairing can be inferred from that observation.
A switch's VLAN interface has the switch's own MAC and is never the end of such a link (decision 0193).
Several devices on one port that cables added by hand join, such as a door reader behind its hub, make no new link (which one is plugged in isn't said) and no suggestion.
`Result.SharedPorts` lists them, so that diff keeps a link drawn before.
Weaker agreeing evidence is merged into the link's `evidence`; disagreeing evidence → `notes`.

## Manual input and suggestions (M8, decision 0017)
- Before identity matching, `confirmNASPorts` can fill a missing DSM interface on a matching source key and serial
  (decision 0189). Port zero supplies a device MAC only. A different owner, wireless observation or conflicting DSM
  report prevents the assignment. Switch ports still come from the normal link evidence.
- `CorrelateWith(snaps, *Manual)`: manual devices (stable IDs) become records of a `manual` snapshot, correlate
  ID `manual/<stable id>`, merged with nothing (veto) but the observed records with its MACs, when the user said it is that device (`mergeSaidSame`, decision 0217). Manual links' discovered ends are found through
  `Manual.CorrelateIDs` (last cycle's correlate ID); a link whose end isn't present is skipped (the store keeps it).
- `Result.Suggestions`: possible unmanaged switches — a port with no link, no manual/LLDP/LACP evidence, no LLDP
  neighbour, holding MACs of ≥ 2 devices (known or unknown) none of which is a switch/router/AP/MAC-table device. Never a radio: those are its
  Wi-Fi clients.
Bond grouping: each endpoint carries `bond` (its BondParent); member links are listed individually.

Neighbour port resolution: name → alias (ifname/altname) → port MAC → "port ID is the chassis
MAC and the device has one physical port". Never labels.

## Pitfalls (each has a test in correlate_test.go)
- A port first seen by its MAC alone (a lease, a client list) takes everything from the source that knows the port, its bond above all.
- LAG/bond members: one link per member, grouped by bond; LACP on SwOS is bond-level only.
- LLDP reported on a bond (FortiSwitch, decision 0185): a bond of one is its port; on a bond of several, each physical port of the neighbour is a cable. Both ends
  on a bond: each cable once, a port on one side and the bond on the other. Never paired by the order of the ports, only by traffic (`byTraffic`): what one end
  sends, the other receives, and no other port fits. Only traffic since an earlier scan (`Traffic.Since`): a total may be another cable's.
  When every other port of the bond has a cable of its own (one added by hand counts), the last cable is in the port that is left.
- A neighbour's port ID that is its chassis' MAC, on an interface without a socket (a FortiSwitch's `internal`), names no port: the far port is unknown.
- Switch's own MACs (per-port and bridge MAC) are not downstream devices.
- Uplink ports carry every MAC — no FDB inference on ports with LLDP/LACP evidence.
- VMs bridged on a host share the host's uplink in FDB; virtual MACs are not physical devices.
- Self-neighbours (lldpd over Proxmox `fwpr*`/`fwln*`): dropped, noted.
- Some switches pass LLDP on (seen with a TP-Link TL-SG108PE between them), so the devices behind one hear each other. Two access points with one port each
  get no LLDP link, unless one is on another's Wi-Fi: cabled together they'd have no network. Other devices behind such a switch need a cable by hand.
- Switch↔switch FDB with a third switch in between: not linked (`TestFDBSwitchToSwitch`).

## Routes (M11, decision 0025)
`Snapshot.Routes` pass through with `DeviceID` = the correlate ID of the record their `DeviceKey` names (a proxy's
observed own record, merged with the guest that holds its address by the management-IP rule); routes without a
device (Cloudflare Tunnel) keep an empty `DeviceID`. Nothing is merged or guessed from route data.

## Routers and DNS servers (M13, M15)
`Snapshot.Routers` and `Snapshot.DNS` pass through like routes, `DeviceID` set from their `DeviceKey`.
