# 0006 — M1: port naming, link rules, gate tooling and fixtures
Status: accepted
Date: 2026-11-21

## Context
M1 built the four collectors, correlation and `rackward links` against the dev lab, with
the CRS317 still on **SwitchOS 2.18** (decision 0004). Several details were not settled by
the plan, and a few needed small additions to it. Each is listed here.

## Decision

### Port and LAG names
- **SwitchOS ports are `Port1` … `PortN`**, by position (= faceplate order). SwOS has no
  port names apart from free-text labels (`nm`), which go stale (a lab port labelled as
  the gateway uplink is cabled to a different switch), so labels go in `Interface.Label` and are display only.
  LAGs are `LAG<g>`, where `g` is `lacp.b` `grp`. `!dhost.b` `prt` ≥ `0x80` means LAG
  `prt-0x80`. Confirmed on 2.18: the MACs learned on `0x81`/`0x82` are the LACP partners
  of groups 1/2.
- **UniFi ports are `Port <port_idx>`**, and the UniFi port name ("SFP+ 1") is the label.
  `port_idx` is stable, and UniFi's own LLDP reports ("Port 26", "local Port 18") use it.
  The table prints `Port 25 (SFP+ 1)`.
- RouterOS and Proxmox keep the device's own interface names.

### Link rules beyond plan §6
- **MAC tables, switch to switch** (confidence 50): port P on S learned T's MAC, port Q on T
  learned S's MAC, and no other known device appears behind both P and Q. This is how a
  SwitchOS switch's uplink is found (no LLDP). It extends plan rule 4, which only covers a
  port holding a single known MAC.
- **MAC tables, end host** (50): the port's MACs resolve to exactly one known device and no
  unknown MACs. A guest's MAC counts as its host's ("attach the guest to its host's
  uplink"). Ports with LLDP or LACP evidence are never inferred from MAC tables. If unknown
  MACs share the port, no link is made (an unmanaged switch candidate, M8).
- **LACP** (60) links each member port to the partner's bond. On the far end that is the bond
  interface (`bond0`) when the partner MAC is a known bond member, otherwise the device with
  the port unknown.
- One link per physical port. Weaker evidence that agrees with a stronger link is merged
  into that link's `evidence`. Evidence that disagrees is reported in `notes`, never silently
  dropped.

### Identity
- A UniFi client entry is an `observed` device. Observed records merge into self-reported
  ones and never win field conflicts.
- Never merged: two records from the same snapshot, records with different serials, or a
  guest with a physical device. A refused merge is reported in `notes`.
- Proxmox's network API has no MAC field. MACs come from systemd's `enx<mac>` altnames
  (listed on PVE 9.2). A NIC without one has no MAC (not guessed), and identity then falls
  back to IP addresses.

### RouterOS (optional, decision 0007)
- The `mikrotik` collector is built from MikroTik's documentation and tested against
  **synthetic** fixtures (`testdata/mikrotik/synthetic-7/`, labelled as such). They will be
  replaced by a scrubbed recording of any RouterOS device.
- It sends one non-GET request: `POST /rest/interface/bonding/monitor-slaves` with
  `once=""`, which reads LACP partner data and changes nothing. The shared HTTP client
  refuses every other non-GET request before it leaves the process.

### Gate tooling and fixtures (repo layout additions)
- `internal/gate`: answer-key types and grading. Only tests and `tools/scrub` import it. The
  app never reads an answer key.
  - `TestLabGate` grades `lab/links.json` (`rackward links -json`) against
    `lab/expected-topology.yaml`. Both files are gitignored. Run with `make gate`.
  - `TestFixtureGate` runs the same grading in CI on scrubbed recordings of the lab, with a
    scrubbed answer key (`testdata/gate/`).
- Answer-key additions: `port_swos` (the port's SwitchOS name), `aliases` (other names
  sources use for the device). A device none of whose `sources` ran (the NAS without the
  M7 TrueNAS collector, a PC) is matched by name/alias/IP, but its port names are not
  graded, because nothing could report them.
- `tools/scrub` (dev tool, not shipped) prunes captures to the fields the parsers read. It
  re-encodes them through the collectors' wire types and drops unknown files, maps every
  identifier through a persistent `lab/scrub-map.json`, and refuses to write output if any
  real value survives in any encoding.

## Consequences
- The M1 gate **passed for SwitchOS** (live, 2026-11-21), which is the lab's gate (decision 0007).
  If a switch is ever moved to RouterOS, expect `link_moved`-style changes in M2, because port
  names change from `PortN` to `sfp-sfpplusN`.
- (Optional RouterOS run) the NAS links can only be `lldp` if the NAS sends LLDP (TrueNAS has an LLDP
  service, off in the lab). Otherwise they will be `lacp`. The answer key's
  `expect_source: lldp` for those links needs checking before that gate run.
- MAC-table inference can't see a dumb switch that has no MAC of its own between two
  managed switches. M8's unmanaged-switch suggestions cover that.
