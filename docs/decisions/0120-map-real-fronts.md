# 0120 — Map: routers and switches are drawn as their hardware

Status: accepted
Date: 2026-12-22
Amends: 0112 (the map), 0113 (cable routes), 0116 (ports on it)

## Context
A switch on the map was a card with a name, like any other device. Its real front was only in the side panel, on its page and in the rack
(owner: an actual faceplate would look better). A first version put small colored blocks into the old card; it didn't look like hardware.

## Decision
- **A router, switch or unmanaged switch is drawn as its front**, with its name above (`front.ts`, `FrontView.tsx`): the side panel's port
  layout and the front's own color, rack ears, screen, sockets with contacts and lights, and port numbers. Rack gear gets up to 520 px and a small
  switch as much width as its ports need. A card with a catalogue drawing fits the drawing at that scale, with at least an ordinary
  card's width for the name.
- **Cables go into their own ports.** A cable leaves from below its socket and enters a lower device from above, past the name. Both cables of
  a bond are plugged in. With straight lines the cables end at the edge as before; the sockets still light up.
- **Nothing that was placed moves.** A device keeps an ordinary card's place, and its front reaches past it on both sides. Where something
  stands beside it, the front moves aside, gets narrower, or is as wide as a card (`frontRooms`), so it never lies over another card. This
  is worked out again when a drag ends.
- **Tidy up and a first layout give wide fronts two columns.** The first draw waits up to 1.5 s for the fronts.
- **Under one device, a further row of devices stands where its cables pass between those above**, not behind them.
- **A cable that is down goes its own way** beside others to the same column, so what is said on it is about it alone. Where the word
  doesn't fit between close cables, a small red mark stands on it instead.
- **Showing the whole map counts the fronts' real width** (`fitMap`); React Flow's own fit only knows the place.
- What the plain card's bottom row said about alerts and health stands under the name instead of the model.
- **A device whose ports nobody knows keeps the plain card**, and so does one whose row says something only it does (guests, Wi-Fi, a
  management controller).
- `GET /api/devices/{id}/ports` is read for each of them whenever the map is. A front that can't be read stays as it was last seen.
- All sockets of a front are a few SVG paths, one to a color, and numbers aren't drawn below zoom 0.55: a large map stays smooth.
- *View → Real fronts* turns it off, kept in the browser.

## Not done, and why
- **Servers and access points:** their cards say what runs on them, and an access point has one port.
- **Drive bays and other parts of a front:** the port layout doesn't know them, and the map doesn't invent them.
