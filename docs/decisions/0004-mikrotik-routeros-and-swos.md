# 0004 — MikroTik: support both RouterOS and SwitchOS
Status: accepted — point 2 (lab target) amended by 0007: the lab stays on SwitchOS
Date: 2026-11-21

## Context
The lab's MikroTik CRS317-1G-16S+ was running **SwitchOS (SwOS)**, not RouterOS.
CRS3xx hardware can dual-boot either OS. The plan assumed RouterOS v7 REST.

What SwOS offers (MikroTik CRS3xx SwOS manual + CRS317 wiki, checked 2026-11-21):
- "Managed exclusively through a web browser (HTTP)… API… not supported." No HTTPS.
- **No LLDP** (CRS317 wiki: "Currently LLDP is not supported"; current manual silent).
- SNMP: older docs say **v1**, IF-MIB / SNMPv2-MIB / BRIDGE-MIB. No LLDP-MIB, no v3.
- Web UI tabs expose: system (identity, model, serial, version), link state/speed,
  hosts (FDB), VLANs, LAG/LACP, SFP diagnostics (temperature, TX/RX power).
- Single admin account; no read-only user.

The owner wants **both options supported**, and the lab set up for **maximum data**.

## Decision
1. **Two collectors**, one folder each (plan §5 contribution model):
   - `mikrotik` — RouterOS v7 REST over HTTPS (unchanged).
   - `swos` — SwitchOS: HTTP digest auth, reads the web UI's data files (GET only).
     Endpoint names and formats are **unofficial** (community reverse-engineering,
     e.g. `lanrat/python-mikrotik-swos`; check licenses before copying code). They are
     confirmed from recordings of the lab switch in M1, not assumed.
2. ~~**Lab target = RouterOS** on the CRS317~~ (amended by 0007: SwitchOS stays; RouterOS optional) — the only option with LLDP (confidence
   100/80 links), HTTPS, a read-only user, SNMPv3 and DOM via a documented API.
   The SwOS collector is built and fixture-tested in M1 too, by dual-booting the same
   switch to record both, so the fallback is real, not theoretical.
3. **New link source `lacp`** (confidence 60): a LAG port whose LACP partner system ID
   matches a known device's bond links to that bond. Bond-level only — which member
   cable goes to which NIC needs LLDP from one end. This helps every vendor, and is
   SwOS's best link signal.
4. SNMP collector supports **v1** as well as v2c/v3 (M8).
5. Principle exception: SwOS has no read-only accounts. The collector only issues GETs;
   documented in the setup guide (§5). Config validation warns that SwOS is plain HTTP.

## Confirmed on the lab switch (2026-11-21, SwOS 2.18, CRS317-1G-16S+)
- `GET /link.b` and `GET /sys.b` with HTTP **digest** auth work; `/!sys.b` → 303.
- Format: JSON-like with **unquoted keys**, ints as `0x…` hex, strings as `'…'` **hex-encoded
  bytes** (MACs are 6 raw bytes). Per-port flags are **bitmasks**, bit *i* = port *i+1*
  (`en`, `lnk`, `dpx`, `an`, …); per-port values are arrays (`spd`, `nm`).
- 17 ports: SFP1–16 + MGMT (ether1). `spd` 3 on 10G links, 7 on ports with no link
  (inferred, confirm the full enum from more samples).
- `sys.b`: `brd` model, `sid` serial, `ver` version, `id` identity, `mac`, `temp`;
  `cip` = current IPv4 as little-endian uint32 (`ip` = configured static address).
- Port names (`nm`) are user labels — display only, never used for correlation.
- **SwOS 2.18 sends no LLDP** (confirmed): the UniFi switch port on which the CRS317's MAC
  is learned has no LLDP neighbor, and no UniFi device lists the CRS317. So on SwOS, links
  are visible only from the *other* side's MAC table (`fdb`) or LACP (`lacp`).
- SwOS runs **LACP**; its LACP port numbers equal physical port numbers, and its LACP system
  MAC equals the switch MAC from `sys.b` — so `lacp` links can be matched to the switch by MAC.
- SwOS does **not flood** other devices' LLDP frames (a server on a SwOS LAG saw no neighbors).
- Real example of why port labels are never evidence: the lab port labelled as the uplink
  to the gateway was actually cabled to a different switch (per that switch's MAC table).

## Consequences
- With SwOS, every link on that switch is `fdb`/`lacp`-inferred; the M1 gate is
  defined against RouterOS, with a separate, weaker SwOS check.
- SwOS firmware updates may break the `swos` collector; its fixtures pin the
  version they were recorded from, and parse errors must name the endpoint + version.
- Switching the CRS317 between OSes resets its config: plan an outage window.
