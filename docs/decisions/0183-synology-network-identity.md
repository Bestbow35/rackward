# 0183 — Synology LAN identity and switch evidence
Status: proposed
Date: 2026-12-29
Amends: 0006, 0017, 0026

## Context
A DSM source using a certificate name can report the NAS and its storage without a usable Ethernet
address. A controller sees a client on a switch port. Without a common identity these remain two devices.
The HTTPS name might lead to a proxy. The management IP alone cannot identify a physical jack.

## Decision
- Ask DSM for its network information through the existing session. When the main answer gives no usable
  physical port MAC, try the optional system view if advertised. Preserve the rest of the inventory if
  this read is unavailable. Use only a unique physical Ethernet address from that view.
- When both network views identify the same unique `ovseth` adapter as `ovs_ethN`, represent
  its LAN port once as `ethN` with the DSM name as an alias. Reject ambiguous identities, other
  interface types, unknown link states and any competing physical record. A disconnected adapter
  does not supply an active address or a negotiated speed.
- Let an editor confirm a missing address, optionally with its one-based LAN number. Store this choice
  separately from scans, bound to the NAS and its serial. Apply it in correlation before the normal
  identity rules. Conflicting discovery wins and the saved choice stays editable.
- Use the existing sources of link evidence. If learned addresses lead to several interfaces of one
  host, keep the host end unnamed unless those interfaces resolve to the same bond.

## Temporary failures
A DSM read can return 119 immediately after a successful login. Discard its partial results and
retry once in a new session under the original deadline. Do not retry an authentication failure.
If collection still fails, report it. A previously merged client may keep its NAS endpoint only
when the same unique NIC and switch port still match the active forwarding-table link. The
NAS retains its previous sample time. New evidence from a successful scan supersedes old data.

## Consequences
The remote switch and port can change without a new confirmation. A MAC observation cannot establish
a physical carrier transition. Losing a learned address on a confirmed NIC alone raises no port event.
The optional DSM response needs checking on more hardware. A switch that supplies no evidence still
needs manual cabling.

On a complete scan, a less specific MAC-table link can replace a previously named MAC-table endpoint.
A failed source still preserves the previous detail. If an inferred cable to a confirmed port ages
out while the NAS answers and the switch still reports carrier, drop the stale inference quietly.
A reported switch port outage keeps the normal alert path.
