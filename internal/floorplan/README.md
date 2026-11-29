# internal/floorplan — M23 (decision 0038)
What the floor plans mean. Pure: no I/O, no clock; the API passes the floors, racks, rack cables, controllers (BMCs)
and the stored state in (`Input`).

- `Traces(in)`: every wall jack port, hop by hop: the jack, its in-wall cable (a rack cable with `jack_id`, or a
  device port straight), through each patch panel (back `rN` ↔ front `N`, along the cords) to the first port that
  isn't a patch panel's. That end is a device's live interface (a drawn `p7` → the port at index 7; `bmc` → the
  server's controller; `nic` → the device) with its state, speed, PoE and what discovery sees on it (links on the port,
  or on its bond). `Problem` names what's missing: not wired, nothing on the panel's other side, the cable leaves the
  rack again, an item not linked to a device, a loop.
- `JacksAt(in, traces)`: "device/interface" → the jacks wired to it (a switch port's page).
- `Coverages(in)`: per floor, the placed APs with their radios (`ref` = power + gain − free-space loss at 1 m; defaults
  when not reported, marked `assumed`), every client each AP hears (weakest first), the placed wireless clients with
  their distance and wall loss to their AP, and per band the path-loss exponent n: the median over placed clients
  (≥ 1.5 m away) of the measured path loss (assuming a 15 dBm client), else the floor's other bands, else a typical
  value (2.2 with walls drawn, 3.0 without), clamped to 1.6–6, with its mean error on the samples.
- The field itself (`Signal`, `WallsDB`, the wall losses, `Levels`) is drawn in the browser by `web/src/coverage.ts`
  with the same formula: change both together.
