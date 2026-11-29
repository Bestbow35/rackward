# 0017 — M8: generic SNMP, manual devices and links, unmanaged-switch suggestions
Status: accepted
Date: 2026-11-22
Amends: plan §12 M8 Done-when (how it is checked in this lab), decision 0007 (its M8 note)

## Context
M8 adds the `snmp` collector, devices and cables added by hand, and suggestions for unmanaged switches.
Its Done-when says "the MikroTik switch works through SNMP alone (REST disabled)". The lab's CRS317 stays on
SwitchOS (decision 0007). Probed on 2026-11-22, SwOS 2.18's agent:
- answers **v1 and v2c** (community `public`), not v3;
- serves SNMPv2-MIB, IF-MIB (+ ifXTable), BRIDGE-MIB and MikroTik's serial/version/optical OIDs;
- has **no** LLDP-MIB, Q-BRIDGE-MIB, ENTITY-MIB or IEEE8023-LAG-MIB;
- names its ports in IF-MIB with the **user labels** typed in its web UI (two LAG members share one label);
- puts the MACs learned on a LAG on **bridge ports 130/131**, which have no ifIndex.

## Decision

### How the Done-when is checked (owner's choice, 2026-11-22)
1. **The CRS317 over SNMP v2c alone:** the swos collector is off and the snmp one is on (`lab/config-snmp.yaml`,
   `make gate-snmp`). It passes when the answer key's SNMP variant passes: 0 duplicates, all 17 ports, the uplink
   and the PC from MAC tables, and both LAGs linked at bond level to the Proxmox host's and the NAS's `bond0`.
   Over SNMP nobody can say which member port carries which cable.
2. ~~The UniFi Pro Max 24 over SNMP v3~~ **dropped (owner, 2026-11-22):** the UniFi collector already reads
   everything SNMP would from that switch, so SNMP stays off on UniFi. v3, LLDP-MIB, Q-BRIDGE, ENTITY-MIB and the
   LAG MIB are tested only on the synthetic walk (`testdata/snmp/synthetic-lldp`) until someone records a device
   that serves them, the same as the RouterOS collector (decision 0007).
3. **"A dumb switch can be added by hand or accepted from a suggestion":** checked against the live lab. A port
   on the Pro Max already qualified: two access-control devices share it with no cable or LLDP to either.

### Answer key and gate (test tooling)
- New key fields, read only by `internal/gate`: `port_snmp` (a port's name when a SwitchOS switch is read over
  SNMP alone, default `port_swos`) and `expect_source_snmp` (default `expect_source_swos`). The switch's
  `sources` lists `snmp`.
- A bond-level link whose member ports nobody reports stands for every member cable. Key links that match it
  the same way on both ends may share it. The bond check accepts the key's `port_snmp` as the LAG on that side.
- `make gate-snmp` runs `links` with `SNMP_CONFIG` and grades `lab/links-snmp.json`. `TestFixtureGateSNMP` does
  the same in CI, on a scrubbed v2c recording that replaces the swos one. `ports-check` uses `port_snmp` when
  only snmp ran.

### SNMP collector
- **Read-only:** only GET, GETNEXT and GETBULK requests. gosnmp v1.47.0 (`docs/dependencies.md`).
- **Bounded:** 3 s per request, 1 retry, all under the cycle's ctx. The system group must answer. A timeout
  later fails the read, and any other error on one subtree is only a warning.
- **What it reads:** only the columns it parses, about 50 small walks (~0.4 s on SwOS); v1 uses GETNEXT.
  The raw form is `walk.txt` (one varbind per line) plus `target.txt` (the address it was read from, which is the
  management IP when that address is an IP).
- **Port names:**
  - ifName if unique on the device, else ifDescr, else `if<ifIndex>`; the other one becomes an alias, and
    ifAlias becomes the label.
  - **SwitchOS quirk**, keyed on what the agent says (sysObjectID `…14988.2` / "SwOS" in sysDescr): its IF-MIB
    names are labels, so ports are `Port<ifIndex>`, exactly like the swos collector (decision 0006), and the
    text goes to `Label`. Switching collectors therefore keeps port names.
  - A MikroTik agent's optical table marks SFP cages.
- **MAC table:** Q-BRIDGE when present (with the VLAN), else BRIDGE-MIB. Entries the agent marks as its own
  (status self) or invalid are dropped. MACs on a bridge port with no ifIndex go on a virtual interface
  `BridgePort<n>`, labelled "no ifIndex: a LAG?". They are kept, not guessed into a LAG.
- **LAGs:** IEEE8023-LAG-MIB gives members (`BondParent`) and the LACP partner (system MAC + port), which feed the
  existing `lacp` rule. It is synthetic-tested only; no lab agent serves it.
- **Identity:** ENTITY-MIB chassis (model, vendor, serial, software), else vendor OIDs (MikroTik serial), else the
  enterprise number for the vendor. The LLDP local chassis ID and the bridge MAC go into the device's MACs.
- **Kind:** switch when it bridges (more than one bridge port, or a MAC table), router when sysServices has
  layer 3, else other.
- **Config:** v3 passwords under 8 characters are refused at load (USM rejects them; the lab's old placeholder
  was one). The Sources page gains the SNMP kind (decision 0015).

### Manual devices and links
- They are ordinary `device` / `interface` / `link` rows with `source = manual`. A manual device has every field
  locked (`manual_fields`) and correlate ID `manual/<id>`. Optional ports `Port1…PortN` (rj45) give it a
  faceplate.
- **Written only by the API** (`store/manual.go`), each change with an event (`device_added`,
  `device_removed`, `link_added`, `link_removed`; never alerting). `SaveCycle` neither upserts nor deletes
  manual rows, so an edit made while a cycle runs is never lost or brought back.
- **Correlate input** (`CorrelateWith`): manual devices join as a snapshot of their own and are never merged
  with discovered records (veto). Manual links take their ports first (confidence 100), so discovery puts no
  other link there. A discovered link that loses its port to a manual one is dropped quietly, not reported as
  `link_down`.
- **Behind a hand-added unmanaged switch:** a switch port cabled by hand to an unmanaged device puts every known
  device in that port's MAC table behind it (`fdb`, 50, its port unknown). This doesn't happen when a switch,
  router or AP is among them (an uplink). Removing the cable removes those links with it.
- Only manual devices and links can be edited or removed (409 otherwise). A named port carries at most one
  manual cable.
- **API:** `POST /api/devices`, `PUT /api/devices/{id}` `{"manual": {…}}`, `DELETE /api/devices/{id}`,
  `POST /api/links`, `DELETE /api/links/{id}`. Each write queues a cycle.

### Unmanaged-switch suggestions (plan §6 rule 5)
- **When:** a switch port with no link, no manual/LLDP/LACP evidence and no LLDP neighbour, whose MAC table
  holds MACs of **two or more devices**, known or unknown, none of them a switch, router, AP or another MAC
  table. This extends the plan's "several unknown MACs": UniFi reports every wired MAC as a known client, so
  unknown MACs alone would never appear there.
- **Storage:** one `suggestion` row per port (migration 00011), written by `SaveCycle`. Open ones follow
  discovery. Dismissed and accepted ones are kept, so a dismissed port doesn't come back.
- **Accept:** one transaction creates a manual unmanaged switch (named by the user, or "Unmanaged switch
  (<switch> <port>)") cabled to the port.
- **Dismiss / restore** are kept per port.
- **API:** `GET /api/suggestions[?all=1]`, `POST /api/suggestions/{id}/accept|dismiss|restore`.
- **UI:** a card on the map, "Add device" / "Add cable" forms, and edit/remove for manual things in the side panel.

## Consequences
- With the CRS317 on SwitchOS over SNMP, a LAG shows as `BridgePort<n> ↔ <host> bond0` (fdb). The faceplate's
  member ports show no cable, and the port table lists the bridge port. Use the swos collector for member
  ports and LACP partners, which is why it stays the lab's default (config.yaml).
- Suggestions can be wrong in both directions. A device with two MACs on one port (a PC with a bridged VM, a
  BMC sharing a NIC) is suggested and should be dismissed. A dumb switch with only one device behind it is
  never suggested. It can always be added by hand.
- SNMP v3 and the LLDP / Q-BRIDGE / ENTITY / LAG MIB code paths are untested on a real agent (synthetic fixture
  only). RouterOS over SNMP (ifName = real names, LLDP-MIB) is untested on a real agent, like the RouterOS REST
  collector (decision 0007).
