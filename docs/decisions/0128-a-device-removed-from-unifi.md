# 0128 — A device removed from UniFi leaves the inventory
Status: accepted (owner's request, 2026-12-24)
Date: 2026-12-24
Amends: 0008 and 0048 (which devices leave the inventory)
Amended by: 0207 (its gear stays in the rack)

## Context
An access point taken off the network and removed in UniFi stayed on the map as "gone" for weeks, with no way to take it away.
A UniFi controller keeps listing its devices while they are off (state "offline"), so one missing from the list was removed there.

## Decision
- **A UniFi switch, access point or gateway that its controller no longer lists is removed** (`device_removed`, "deleted from
  UniFi"), with its ports, cables and place in the rack. Ones that were already "gone" go on the first such scan.
- **After 15 minutes at the earliest**, besides `gone_after_cycles`. Removing a device and adopting it again is a usual repair, and
  it must not cost the device its place in the rack. Until then it shows as gone.
- **Quietly:** no `device_gone` and no `link_down` for it. Unplugged before it was removed, it still alerts as offline; that alert
  closes when the device leaves.
- **Only a sure answer counts:** its own controller answered with at least one other switch, access point or gateway; no other source sees
  the device (adopted by another controller, still in a router's ARP table); and no source that knows it failed.
- Its MAC isn't remembered like a deleted guest's (0048): plugged in again, it is a device like any other.

## Consequences
- Adopted again later it has the same ID, so its notes are back; its place in the rack has to be set again.
- Cameras, doorbells, door hubs and the like stay as "gone": they come from the lists of Protect, Access and so on, which can
  be empty while that app is down.
- The only device of a controller stays as "gone" when it is removed: an empty list isn't proof.
- A device also set up as a source of its own (SNMP) stays while that source fails; remove the source too.
- Another site set for the same source removes the first site's devices.
