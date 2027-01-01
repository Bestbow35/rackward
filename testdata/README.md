# testdata — recorded API responses (FAKE data only)

Layout: `testdata/<collector>/<variant>/<raw file>`. The raw file names are a
collector's `Raw` keys (`stat/device.json`, `nodes/<node>/network.json`, `sys.b`), so a
directory can be replayed with `rackward probe <kind> -replay <dir>`.

| Directory | What |
|---|---|
| `unifi/unifi-os/` | UniFi OS console (UDM-SE), Network app: self, stat/device, stat/sta, v2 device list |
| `swos/2.18/` | SwitchOS 2.18, CRS317-1G-16S+: sys, link, dhost, lacp, sfp |
| `easysmart/sg108e-v3/` | A TP-Link TL-SG108E V3, firmware `20171214`, scrubbed (decision 0188, recorded 2026-12-28 or 29): 802.1Q on with five VLANs, no LAG. Same scrub map as `sg108pe-v3` |
| `easysmart/sg108pe-v3/` | A TP-Link TL-SG108PE V3, firmware `20200415`, scrubbed (decision 0188, 2026-12-28): 802.1Q on with five VLANs, no LAG. Its own scrub map: its MAC matches no other set |
| `easysmart/synthetic-sg108e-v3/` | **SYNTHETIC** TP-Link TL-SG108E (decision 0188), from the page layout in the V3 firmware; see its README. Kept for its LAG, which neither recording has |
| `proxmox/9.2/` | PVE 9.2.21, one node, 24 guests. M5 added each running container's `interfaces.json` and the notes' port hints (`agent`/`description`) from a later recording of the same lab, merged into the existing files so the set stays consistent with the gate key. M7 added the health files (`cluster/backup.json`, `cluster/not-backed-up.json`, `nodes/<n>/disks/…`, `storage.json`, `tasks-vzdump.json`, `time.json`) the same way: scrubbed from a 2026-11-22 recording, only those files copied in. `time.json`'s timezone was replaced by the same-offset `Etc/GMT+8` by hand (the real zone name says where the lab is) |
| `truenas/25.10/` | TrueNAS 25.10.3 (JSON-RPC API v25.10.2), the lab NAS (M7): system, NICs/bond/VLAN, 4 pools incl. boot, 26 disks, temperatures, disk alerts (none). Recorded 2026-11-22; same scrub map, so its MACs match the other sets |
| `media/stack/` | Media stack (M6b): Seerr 3.3, Sonarr 4.0, Radarr 6.3, Prowlarr 2.4, FlareSolverr 3.3, Byparr, qBittorrent 4.5, FileFlows 26.07, Plex 1.43, read with `rackward media -record`. Already pruned at fetch time (no keys); titles and paths scrubbed with `scrub:"path"` |
| `media/synthetic-holyarrs/` | **SYNTHETIC** HolyArrs with SABnzbd (decision 0153), hand-written after its source; see its README |
| `snmp/swos-2.18/` | The lab CRS317 on SwitchOS 2.18 read over **SNMP v2c** (M8, 2026-11-22, cabling unchanged): `walk.txt` + `target.txt`. Same scrub map, so `TestFixtureGateSNMP` grades it with the unifi/proxmox/truenas sets |
| `snmp/ex2200c-12.3-01/`, `-02/` | Two Juniper EX2200-C on Junos 12.3R12-S21, v2c, scrubbed recordings (2026-12-07), cabled to each other: a 2-link `ae0`, and each `me0` to the other's `ge-0/0/11`. Junos interface names kept |
| `snmp/fortigate-120g-8.0.3/`, `snmp/fortiswitch-124g-8.0.0/`, `snmp/fortiswitch-124g-fpoe-8.0.0/` | A FortiGate 120G (FortiOS 8.0.3) and two of the FortiSwitches it manages over FortiLink (FortiSwitchOS 8.0.0), read over **SNMPv3** (decision 0185, 2026-12-29), attached to issue 59 by a contributor and scrubbed again here with one map: `x4` to `port30`, and a 2-link aggregate between the switches (`port25`, `port26` on both). Only the system group, IF-MIB, LLDP and the switches' trunks were recorded. The switches' byte counters are the real ones: they tell which cable of the aggregate is in which port |
| `snmp/centec-v530-24t8x-6.0.1/` | A Centec V530-24T8X on CentecOS 6.0.1.r1, read over **SNMP v2c** (decision 0193, 2026-12-29), from a contributor. Its own scrub map: its MACs match no other set. The two link-local networks between its own parts (169.254.0.0/16) became `10.0.2.0/24` and `10.0.3.0/24`, because a fixture may not have such addresses |
| `snmp/synthetic-lldp/` | **SYNTHETIC** SNMP walk (LLDP-MIB, Q-BRIDGE, ENTITY, LAG MIB), hand-written from the MIBs |
| `snmp/synthetic-cisco-catalyst/`, `-controller/`, `-aironet/` | **SYNTHETIC** Cisco (decision 0174): a lone stackable Catalyst with `vlan-20.txt`, what it answers for VLAN 20; a Catalyst 9800 with two access points; an access point without a controller. Hand-written from the MIBs |
| `snmp/esxi-6.7u3/` | A standalone ESXi 6.7 U3 host read over **SNMPv3** (decision 0051, 2026-12-02), health included: VMWARE-SYSTEM-MIB, VMWARE-VMINFO-MIB (4 VMs), ENTITY-MIB, hrStorageTable. Not part of the dev lab, so its own scrub map: its MACs match no other set |
| `snmp/esxi-8.0u3/` | ESXi 8.0 U3 nested under VMware Workstation, read over **SNMPv3** (decision 0051, 2026-12-02), health included: one never-run VM without VMware Tools, a datastore and OSDATA. Same scrub map as `esxi-6.7u3` |
| `edgeos/3.0.1/` | An EdgeRouter X on EdgeOS 3.0.1 (decision 0180, 2026-12-29), read as an Operator: DHCP WAN, VLANs on switch0, no port forwards. The answers' form is the router's; the VLANs, address ranges, hosts and lease times are made up. Its MACs match no other set |
| `snmp/edgeos-3.0.1/` | The same EdgeRouter X over **SNMP v2c** (decision 0181, 2026-12-29): its ARP table, with the same made-up hosts as `edgeos/3.0.1` and the provider's router, so `TestEdgeRouterTwoSources` merges the two |
| `cups/synthetic-2.4/` | **SYNTHETIC** CUPS printers, USB and network, hand-written; see its README. Replace with a recording |
| `mikrotik/synthetic-7/` | **SYNTHETIC** RouterOS v7 (hand-written, see its README). Replace with a recording |
| `<kind>/synthetic-logs/` | **SYNTHETIC** log reads for proxmox, truenas, unifi, mikrotik (decision 0021), hand-written in the shapes seen on the lab; each has a README |
| `headscale/synthetic-0.29/` | a real Headscale 0.29.9's answers about throwaway clients with made-up names (decision 0178); see its README |
| `netbird/synthetic-0.86/` | a real NetBird 0.86.1's answers about throwaway clients with made-up names (decision 0179); see its README |
| `crowdsec/synthetic-1.8/` | a real CrowdSec 1.8.3's answers about made-up attackers (decision 0211); see its README |
| `omada/synthetic-6.4/` | **SYNTHETIC** TP-Link Omada site (decision 0175), hand-written from the Open API's description; see its README. Replace with a recording |
| `gate/expected-topology.yaml` | scrubbed answer key for the recordings above (`TestFixtureGate`) |
| `config/` | sample configs |

The unifi / swos / proxmox sets were recorded **at the same moment** from the dev lab, so
together they are a consistent lab: same fake MAC = same device everywhere, and the CI gate
(`internal/gate` `TestFixtureGate`) grades them against `gate/expected-topology.yaml`. The truenas set
(M7) joined later from the same, unchanged cabling. The committed key still lists guest LXC 108
(removed from the lab since, decision 0012) because the proxmox recording has it: when re-scrubbing the
key, keep it in sync with the recordings, not with today's lab.

## Recording
1. Capture: `rackward probe <collector> -record testdata/<kind>/raw/<name>` (writes the
   exact responses; `raw/` is **gitignored**).
2. Scrub: `make fixtures` (or `go run ./tools/scrub -kind <kind> -in <raw dir> -out <dir>`).
   The scrubber:
   - prunes every file to the fields the parser reads (re-encoded through the collector's
     wire types). Files the parser doesn't read are dropped, never copied.
   - replaces identifiers through the persistent map `lab/scrub-map.json` (gitignored), so
     the same real MAC maps to the same fake MAC in every collector's fixtures.
   - **refuses to write** if any real value survives in any encoding.
   - **refuses to write** anything not approved (below).
3. Re-check everything: `make check-fixtures`. Then review the diff by eye before committing.

## Approval: refused unless somebody has read it (decision 0043)
A leak check only finds values it already knows. So every file name, field and piece of text in a recorded fixture
is listed in `internal/scrub/approved/<kind>.txt`, with fake identifiers shown as `<name>`, `<ip>`, … and digits as
`#`. A new field, key or word stops the scrubber and fails `go test ./internal/scrub`.
- See what isn't approved: `go run ./tools/scrub -kind <kind> -review testdata/<kind>/<variant>`
- Read each line. If it names a person, a place or something particular to one network, replace it (a `scrub:` tag
  on the wire type, then scrub again). Add only the rest to the list.
- A new fixture directory is either listed as recorded in `internal/scrub/approve_test.go` or named `synthetic-…`.

## Scrubbing rules (plan §14): deterministic, so cross-references still line up
| Real value | Replaced with |
|---|---|
| MAC (any case, `:`/`-`/no separator, `enx…` names, SwOS hex) | `02:00:00:xx:xx:xx` |
| Private IPv4 | `10.x.y.z`: one fake /24 per real /24, with an unrelated last number (`.1` and `.254` stay) (also SwOS little-endian ints) |
| Public IPv4 | `10.250.x.y` |
| IPv6 | `fd00::n` (link-local: `fe80::n`; EUI-64 addresses embed MACs) |
| Device / host names (`scrub:"name"`/`"host"`, SwOS `id`) | `dev-NN` (also in file paths) |
| Port labels (`scrub:"label"`, SwOS `nm`) | `label-NN`. Factory names (`Port 1`, `SFP+ 1`, `MGMT`) are kept |
| Serials | `SN-FAKE-NNNN` |
| Record IDs (UUIDs, 24- and 40-digit hex IDs, the media collector's key fingerprints) | `f4000000-…` of the same shape |
| SNMP walks | the same rules by OID, in values and in table indices (MAC-table rows, ipAddrTable, LLDP addresses); OIDs the parser doesn't read are dropped |
| Tokens, cookies, CSRF headers | never recorded (not in response bodies) |

A real name that collides with a harmless vendor/product string (a client called "Samsung",
OUI "Samsung Electronics") goes in the map's `allow` list after review. Only generic and product names belong there.

`qnap/5.2/` is **SYNTHETIC** (decision 0187): see its README.
