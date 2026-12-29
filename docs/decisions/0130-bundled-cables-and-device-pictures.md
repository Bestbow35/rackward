# 0130 — Map: cables that run together, and pictures of the devices

Date: 2026-12-24
Status: accepted
Amends: 0112 (how a map cable runs, dashes by evidence), 0120 (sockets on a device's front)

## Context

Cables to a column of cameras were hard to follow. A cable always left the lower side of the upper device, so one to a camera
above its switch ran behind the camera below it and seemed to end there. A device about level with the switch got a slanted
line. Most were dashed, which only meant "found in the MAC table". And every camera had the same empty square as its icon.

## Decision

- **Devices on one switch that stand lined up share a bundle by default**. A column, row or grid needs
  at least two devices, within 14 px of a line, neighbours at most 210 px apart. Cables between routers and
  switches never go into one. With square cables on, **View → Bundle cables** lets a browser opt out.
- **Overlapping row bundles on the same side of one switch can share a trunk**. Keep the two branches
  and count each physical link once. A shared path must still clear all cards after routing around obstacles.
  Where there is space between the bundles, keep them separate.
- **A cable leaves its switch on the side the device is on**, and goes into a device at its top or its side.
- **Never slanted, never behind a device.** A cable that would be goes around (the cheapest way with square corners, clear of
  every device, where corners and running along or across other cables cost extra). A bundle goes around as one; when no way
  suits all of it, it splits. It follows live while a device is dragged. Laying out more than 30 ms: only what moves, the rest at the drop.
- **Every cable is solid.** How it was found is said when it is pointed at, and in the panel. Only one that is down is dashed.
- **In a bundle a cable is labelled where it is on its own**; one that is down is red there, with its mark.
- **Pointing at a device lights its cables from port to device**, over the bundle, and the rest steps back. Not while a device
  is open, something is searched, or several are selected. Pointing at a bundle lists its ports.
- **A picture instead of the icon** when the model, the maker or the name says plainly what a device is
  (`web/src/devicePicture.ts`). Own drawings; nothing is downloaded and nobody is asked. Not sure: the icon of its kind, as before.
  Routers, switches, servers and NASs keep theirs: they have a front.

## Consequences

- *Square cables* off still gives straight lines, without bundles.
- `squareCables.ts` finds the ways, `cableRoutes.ts` puts the labels on them; both are pure. The tests lay out random maps and
  check that nothing is slanted or hidden.
- UniFi also knows a type for most clients (`dev_cat`), as numbers whose list it doesn't document. Not read; names do for now.
