# 0111 — Racks: a View mode, shelves, the rear side and undo

Status: accepted
Date: 2026-12-21
Amends: 0019 (the rack view)
Amended by: 0113 (cables are drawn in full; pointing at one tells its route; the hardware list is in View too)

## Context
The Racks page was built for drawing racks. Clicking hardware opened its edit form, so there was no way to just look at
it, and every cable was drawn at full strength over names and port numbers. A review on the demo also found:
- removing an item deleted its cables without a word (`rack_cable` cascades), and removing a rack said everything went
  back to the lists, which is true only of linked devices;
- a cable from a patch panel into a live switch port was refused, because the port had a *discovered* link;
- a UPS's screen said "ON LINE" (running on mains) whenever its network card answered, a health warning didn't show, and
  a front was labelled with its drawing's name ("Switch, 24 ports") instead of the model the device reports;
- names on shelves were near-white on a near-white bay in the light theme.

## Decision
- **Three modes: View, Arrange hardware, Cabling.** View is the first one; the last used is remembered under a new key, so
  everyone starts in View once. In View a click selects, nothing can be moved, and a panel shows what the page already
  knows: status and health, watts, outlet and UPS (`/api/power`), cables, guests, the management controller. Back and Esc close
  it. With nothing selected the panel lists each rack's
  free units and watts, and linked devices that are down or have a warning. Creating a rack switches to Arrange.
- **Cables are faint outside Cabling** until their hardware is selected. The selected item's wires light up and are followed
  through patch panels (front *n* to back *n*). A link that is down stays visible.
- **The bay is dark in both themes.** Hardware is drawn in its own colors, which need a dark ground.
- **Removals ask when something goes along**, and name it: cables, what stands on a shelf, and for a rack the items that
  aren't linked to a device. Removing an item with nothing on it still doesn't ask.
- **Undo** (`rack_undo`). Every rack write runs in `rackChange`, which keeps the rack tables as they were, and the power
  feeds, floor plan places and controllers that point at racks and items. Undoing writes that back with the same IDs in one
  transaction. A hash of the racks after the change guards it: if they changed another way since (a wall jack wired, a
  device removed), undo isn't offered and is refused. Form edits to the same thing within 30 s are one step; 20 are kept.
- **Shelves.** An item can stand on a shelf (`shelf_id`, `slot`): a shelf, a mini PC shelf or a Raspberry Pi mount, at most
  12 things, one level. It stores the shelf's rack, position, height and side, so everything that asks where a device is
  (inventory, recovery document, assets, power) needed no change; whoever counts units skips it.
- **Two sides.** An item is on the front or rear rails. Full-depth gear blocks both; shallow gear leaves the other side free.
  The usual depth follows from the kind (servers, storage, UPSes and shelves are full depth) and can be set per item.
  From the rear, patch panels show their backs mirrored (the existing `r<N>` ports) and servers their network ports; only
  cables with an end there are drawn. This replaces 0019's "no front/rear depth". 0U and half-width gear are still left out.
- **Swap** is one transaction. Neighbours of different heights change order; otherwise each must fit where the other was.
- **Color by** uses what is already read: watts, live ports (or cables, for gear with none), warranty dates from Assets.
- **Addresses:** `#/racks?item=`, `?device=`, `?rack=`, and `?mount=<device>`, which opens the mount form. The selection is
  the address, so Back works as in 0093.
- **Touch** dragging is our own (`useTouchDrag.ts`, hold 350 ms): browsers differ on HTML drag and drop with a finger.
- **Plugging into a port with a discovered link** (`plugIntoLink`): from a free patch panel front, the route form opens with the
  panel and port filled in. If that panel port's back is already wired, or from a panel's back, one cable is saved and
  tied to the link. From other hardware it is tied only when the link runs between the two; otherwise the cable the
  user typed is drawn in place of the discovered link. Discovery and the map are untouched, as in 0019.
- **Fronts:** the model is what the user typed, else what the device reports, else the drawing's name with the item's own port
  count. The light is amber for a health warning or a UPS on battery. "ON LINE" needs the UPS to say so; one that only
  answers on the network reads "REACHABLE".

The rules are pure functions in `web/src/rackView.ts` (`rackView.test.ts`); the panel is `web/src/RackInspector.tsx`. Storage is in
`internal/store/rack.go` and `rack_undo.go` (migration `00057`); the browser has the same placement rules to preview a drop,
and the store has the last word.

## Consequences
- The page also reads `/api/power` with each topology refresh. It works without it.
- Each rack write also stores a copy of the racks (tens of kB at most for a large lab, 20 kept).
- A downgrade past `00057` drops what stands on shelves or on the rear rails.
- The Showcase picture shows the front, with rear gear only where nothing covers it.
