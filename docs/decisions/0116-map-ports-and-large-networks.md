# 0116 — Map: ports at a glance, and large networks that fit

Status: accepted
Date: 2026-12-22
Amends: 0112 (the map)

## Context
The map's first question is what is plugged in where. Port names stood along the cables, too small to read when the whole map is
in view, and left out where cables are close. With many clients on each switch the map became one very wide row, and opened too
small to read.

## Decision
- **Each card says the port it is plugged into**: that of the neighbour on its way to the router, "12" for "Port 12", "11+1" for a bond.
  A small client's port takes the place of its icon. *View → Port labels* hides these too.
- **Without a router the way leads to the device with the most cables.**
- **More than 8 clients on one device are one card**, "12 clients" (`fold.ts`). It opens a list with each client's port. A client with a
  problem of its own, a second cable, Wi-Fi or a management role stays on the map. *View → Fold clients* turns it off; the choice is kept
  in the browser. The card stands at the saved place of one of its clients, so nothing new is stored.
- **A row wider than 8 columns goes on below** (`treeLayout`), in the shape of a screen. Only *Tidy up* and a first layout use it: places
  that are saved stay as they are.
- **A port name never covers another cable** (`cableRoutes.ts`): it slides along its own until it is clear. Lanes are 13 px apart, enough for a
  name on each, and only a device a lane passes over brings them closer. The shortest cable chooses first, and the speed goes where the
  names leave room. What has no clear spot shows when the cable is pointed at. A client's card already says its port, so the cable doesn't
  repeat it, except while following a VLAN.
- **While something is dragged, only its own cables are routed again**; the rest when it is dropped.

## Not done, and why
- **Folding servers or access points:** those are what the map is for.
- **Remembering which cards are unfolded:** the list shows the same, and the switch in *View* covers the rest.

## Consequences
- With several rows, a cable to a lower row can pass behind a card of the row above. Moving either card clears it.
- *Tidy up* also clears the old places of the clients in a card, so unfolding later sets each out beside its device. Undo brings them back.
