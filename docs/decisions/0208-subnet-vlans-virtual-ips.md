# 0208 — Subnet VLANs by hand, and virtual IP addresses

Status: accepted
Date: 2026-12-31
Amends: 0031 (VLANs and IP conflicts), 0199 (a scan now reads one thing of a record)

## Context
Not every network has a source that knows which VLAN a subnet is on. And an address that is meant to move between
devices (keepalived, VRRP, a cluster) was reported as an IP conflict, and as a changed management IP when it moved.

## Decision
- **A VLAN can be assigned to a subnet** (table `subnet_vlan`, by masked CIDR, migration `00096`). It goes over what the
  sources report, which is still shown beside it, and counts in the VLAN list and the map's VLAN view. Taking it back
  shows the discovered one again.
- **An address record can be marked virtual** (`ip_record.virtual`). No `ip_conflict` for it, no `ip_changed` when it
  comes or goes as a device's management IP, and no "written down with another MAC". An open conflict is closed with
  `ip_conflict_cleared` in the next cycle, so its alert ends.
- A scan reads both and changes neither.

## Added: picking a discovered VLAN (2027-01-01)
- The subnet offers the VLANs a source reports (`VLAN.found`) and takes any other number. A number a source reports links
  the subnet to that VLAN, whether it was picked, typed, or found by a later scan. A VLAN only someone's assignment lists
  shows as "by hand".
