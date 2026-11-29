# collector/swos — MikroTik SwitchOS (M1, decision 0004)

SwitchOS has no API, no HTTPS and no LLDP. This collector reads the web UI's data
files with HTTP **digest auth**, **GET only**. It never sends a POST, because a POST
changes the switch's config. See ../README.md for the collector contract and
docs/setup-guide.md §5 for setting up access.

## Endpoints read (verified on SwOS 2.18, CRS317-1G-16S+)
| File (raw/fixture name) | Gives |
|---|---|
| `/sys.b` | `brd` model, `sid` serial, `ver` version, `id` identity, `mac`, `cip` current IPv4 (`ip` = configured static), `temp`, PSU/fan fields, `rmac` RSTP root |
| `/link.b` | per port: `en`, `lnk`, `dpx`, `an` … (bitmasks), `spd`, `nm` labels (arrays); `prt` port count, `sfp` SFP cage count, `sfpo` first SFP index, `qsfp` bitmask |
| `/!dhost.b` (`dhost.b`) | **MAC table**: `{adr, vid, prt}`. `prt` is the 0-based port, or `0x80 + LAG group` |
| `/lacp.b` | per port: `grp` LAG group (0 = none), `mac` **LACP partner system MAC** (zero = none), `mode`, `sgrp` |
| `/fwd.b` | M16: per port `vlan` mode (0 disabled, 1 optional, 2 enabled, 3 strict), `vlni` receive filter (0 any, 1 only tagged, 2 only untagged), `dvid` default VLAN ID (arrays) |
| `/vlan.b` | M16: the VLAN table: `[{vid, mbr, …}]` (`mbr` = member bitmask). Empty in the lab; format from MikroTik's docs |
| `/sfp.b` | per SFP cage (index from `sfpo`): `vnd`, `pnr`, `rev`, `ser`, `dat`, `typ` module strings; `tmp` (−128 = no reading), `vcc`, `tbs`, `tpw`, `rpw` (units unconfirmed: not parsed) |

Seen but not parsed yet: `/rstp.b` (`role`, `edge`,
`lrn`, `fwd`), `/snmp.b`
(`com` community!), `/acl.b`, `/host.b` (static MACs, empty in the lab).
Names that 303: `/!sys.b`, `/dhost.b`, `/!host.b`, `/!lacp.b`, `/!sfp.b`, `/!stats.b`, `/aggr.b`, `/poe.b`.

## Format (`bformat.go`, a small dedicated parser; Parse+Encode round-trip byte for byte)
- Keys are **unquoted**: `{en:0x0001ffff,spd:[0x07,0x03]}`
- Integers are `0x…` hex (the digit count is kept for round-tripping).
- Strings are `'…'` holding **hex-encoded bytes**: `'53465031'` = `SFP1`; MACs are 6 raw bytes.
- IPv4 addresses are **little-endian uint32**: `0x0200000a` = 10.0.0.2.
- Per-port booleans are **bitmasks**: bit *i* = port *i+1*. Port count = `len(spd)`.
- `spd`: only `0x03` = 10G is mapped (seen on 10G links); `0x07` on ports without link.
  Any other code means the speed is unknown. It is never guessed.

## Normalised output
- Ports `Port1`…`PortN` (position = faceplate order); `nm` → `Label` (display only, never
  evidence); kind `sfp` inside the SFP range, `qsfp` per bitmask, else `rj45`.
- LAGs: `LAG<grp>` bond interfaces; members carry `BondParent` + `LACPPartner`.
- VLANs (`vlan.go`): untagged = `dvid`, tagged = `vlan.b` entries with the port in `mbr`, `VLANAll` in modes
  disabled / optional; a LAG gets its first member's.
- No neighbours (no LLDP). Links come from MAC tables and LACP in `correlate`.

## Rules
- Every parse error names the file and the SwOS version from `sys.b`.
- Fixtures: `testdata/swos/<version>/<file>.b`, scrubbed by `tools/scrub` (it decodes the
  hex and little-endian values, replaces them, and re-encodes).

## Config history (M20, decision 0035)
`config.go`: `GET /backup.swb` (System › Backup's file: every data file in one document, `vlan.b:[…],.pwd.b:{…},…`)
every cycle. **It holds the admin password (`.pwd.b` `pwd`) and the SNMP community (`snmp.b` `com`)**: `MaskBackup`
masks them in Fetch, before the raw file exists (a recording included), and re-encodes the same format.
`RenderBackup` turns it into text for `model.ConfigFile` *SwitchOS backup*: a `[file.b]` header per data file, one
line per setting, per-port arrays one line per port (`nm Port5 = 'nas'`), port bitmasks as port lists
(`en = ports 1-16`, `portMasks`), IPv4 fields dotted. `ParseBackup` / `EncodeBackup` round-trip byte for byte (the
scrubber uses them). Keys may contain `.` and `!` (`.pwd.b`).
