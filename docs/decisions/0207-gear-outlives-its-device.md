# 0207 — Gear outlives its device
Status: accepted (owner, 2027-01-01)
Date: 2026-12-31
Amends: 0128 (what a device takes with it when it leaves)

## Context
When a device left the inventory, its place in the rack and every cable on it were deleted. That happens when a source no longer
lists it, when a guest is deleted, and when the user removes it. The hardware is often still there, or its wiring still matters,
and drawing the cables again is a lot of work.

## Decision
- **Its gear stays where it is, unlinked,** whatever the reason the device left.
- **It keeps what was known through the device:** its own label, else the device's name; its own model text, else the vendor and model;
  the exact model and parts chosen for the device, else its own; what powers it; and its management controller.
- **Its cables stay as they are,** ports included. A route that carried a discovered link through this gear loses the tie to that link,
  as the link goes with the device: these are now cables like any other, also on printed labels.
- **Cables drawn by hand on the map go,** as before: they connect devices, not gear.
- **Linking it again is up to the user,** in the item's form. A device that has become a guest or a management controller is refused
  there, as always.

## Consequences
- Hardware that is really gone has to be taken out of the rack by hand. The questions before removing a device say that it stays.
- A port layout drawn by hand for the device is lost: gear has no place for one.
- Undo in Racks isn't offered for changes made before the device left, as before.
- The 15 minutes of 0128 stay: they avoid unlinking for nothing.
- No database change: `rack_item.device_id` still cascades, so the store unlinks the item before it deletes the device.
