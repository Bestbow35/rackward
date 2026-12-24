# 0123 — Map cards: any size, whole lists, and a NAS's own numbers

Date: 2026-12-23
Status: accepted
Amends: 0112 (what a card lists), 0016 (TrueNAS pool sizes)

## Context

On the map, a server's card listed 12 running things and "+21 more" with no way to see them. Addresses were cut off. A NAS's
pools had other sizes than TrueNAS shows: Rackward took the pool's raw numbers, which count parity as space and leave out
what is reserved for volumes. A pool that TrueNAS calls 49% used was 0.3% used here.

## Decision

- **A pool's size is what its NAS says can be used.** For TrueNAS that is its root dataset: used, and used + available. The
  map, Health, Home, metrics and MCP all get it (`UsedPct`; `usable`, `used`, `available` in the detail), in TiB as TrueNAS
  writes it. The raw numbers stay for the boot pool and for when the datasets can't be read. Drives keep the size printed on them.
- **The "full" warnings use the same number**, so an alert says what the NAS says. A pool with a lot reserved for volumes can
  now warn where it didn't.
- **Every list on a card folds away**, a NAS's drives on their own too. The running list has *Show all* / *Show fewer*; 12 stays
  the start, so no card on anyone's map grows by itself.
- **A card's corner makes it any size** from the usual width up: more columns when wider, the lists scroll when shorter. A height
  that would hold everything isn't kept, so the card goes on growing with its lists. Arrow keys work on the corner; a
  double-click gives the usual size back.
- **What a card grows over moves aside** (right or down, `makeRoom`), in the same step of *Undo*. *Tidy up* keeps the sizes.
- **Saved for every browser**, in `map_card` beside `layout`, through `PUT /api/layout` (`cards`).
- **An address is never cut**: the model's name gives way, and zoomed out the address has the card's whole width.

## Consequences

- A card can't be narrower than usual: the map's columns, and the address, count on that width.
- While a card is shorter than its lists, the mouse wheel over them scrolls the list instead of zooming the map.
- Proxmox's own ZFS pools (Health page) still have ZFS's raw numbers, as Proxmox shows them.
