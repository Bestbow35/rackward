# 0007 — SwitchOS stays the lab OS; RouterOS is optional
Status: accepted
Date: 2026-11-21
Amends: 0004 (point 2, "Lab target = RouterOS"), plan §12 M1 Done-when

## Context
Decision 0004 made RouterOS the lab target for the CRS317 because it gives the most data
(LLDP, HTTPS, a read-only user, SNMPv3). The M1 gate was defined against RouterOS, with a
weaker SwitchOS check. The owner has run the CRS317 on RouterOS before, and it caused
problems in the home network. They do not want to move it back.

## Decision
- **The CRS317 stays on SwitchOS.** RouterOS is an **option** for users whose hardware and
  network suit it, not a requirement. Both collectors stay fully supported. The config
  enables whichever matches the running OS.
- **M1 gate for this lab = the SwitchOS variant** from plan §12: every link correct on both
  ends, the switch's links as `fdb`/`lacp`, the bonded pairs resolved at bond level, zero
  duplicates. It passed live on 2026-11-21, so M1 is done.
- The RouterOS gate is optional. Run `make gate` again if the switch is ever on RouterOS. The
  answer key keeps the RouterOS port names and sources for that case.
- The `mikrotik` (RouterOS) collector keeps its synthetic fixtures and tests. Replace them
  with a real recording when someone has a RouterOS device. Recording one does not have to
  be the lab switch.

## Consequences
- In this lab, links on the CRS317 are inferred, never confirmed by LLDP. Member-level
  mapping of the bonded pairs (which cable goes to which NIC) is not available. Rackward
  shows them at bond level, which the gate accepts.
- RouterOS code paths are tested only against synthetic fixtures until a real recording
  exists (setup guide §4 stays marked unverified).
- **M8** Done-when says "the MikroTik switch works through SNMP alone (REST disabled)". On
  SwitchOS that means SNMP **v1**: IF-MIB and BRIDGE-MIB, but no LLDP-MIB and no v3. Revisit
  that check's wording when M8 starts. It can run against SwOS SNMP v1, or against another
  SNMP device.
- (2026-11-22) M8 settled in decision 0017: SwOS 2.18 answers SNMP v1 **and v2c**. The M8 check reads the
  CRS317 over v2c alone (swos collector off). A UniFi SNMP v3 check was dropped: the UniFi API covers that switch.
