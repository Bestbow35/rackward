# 0184 — A Redfish system serial can confirm a match
Status: proposed
Date: 2026-12-29
Amends: 0036

## Context
In [issue 63](https://github.com/Bestbow35/rackward/issues/63), Unraid reports an address on a bridge and
iLO reads the physical NICs. When UniFi misses a cycle, no record connects the address to those MACs.
Both sources know the same serial. On the Dell in decision 0036, iDRAC reports a board serial and TrueNAS
reports a service tag. Treating both as device serials would prevent their MAC match.

## Decision
Keep `ComputerSystem.SerialNumber` as a hint keyed by system in the snapshot. After network matching,
use it only when one controller record and one self-reported server or NAS agree. Skip placeholders,
ambiguous matches and systems already paired. Apply the usual merge vetoes. Only the host supplies
the inventory serial.

## Consequences
The host and its containers keep their IDs through a missing UniFi cycle when both sources agree.
A Redfish source alone still supplies no inventory serial. No extra request or database change is needed.
