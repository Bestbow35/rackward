# 0054 — Wi-Fi devices follow their access point
Status: accepted
Date: 2026-12-04
Amends: 0038 (a dragged Wi-Fi device "stays where it was put")
*(Amended by 0062: Line up and Wi-Fi groups work as one.)*

## Context
The map shows a Wi-Fi device under its access point, placed automatically (`placeOnAir`) and never saved, so it follows the
access point and a roaming device moves to the new one. A Wi-Fi device that is dragged by hand is *pinned*: its place is
saved and it stays there. Two gaps:
- Dragging an access point left its devices behind until the next reload.
- A pinned device stayed at its old place when it joined another access point, which then looked wrong; and a pin could
  never be taken back, since the layout had no way to forget a position.

## Decision
**Locked to the access point in Select mode.** While *Select* is on, dragging an access point (alone, or picked with
others) carries the Wi-Fi devices on it, keeping each one's place relative to it, live, with the same snapping. When it is
dropped, only the access point is saved. The devices that were not pinned are placed under it again (a reload of the map),
which keeps them tidy and lets them follow it when they roam. A pinned device that went along is saved at its new place.
Outside Select mode an access point drag leaves its devices alone, as before, but they are placed under it again on drop.

**A pin remembers its access point.** `layout.anchor_id` (migration `00039`) holds the access point a Wi-Fi device was on when
it was saved; the browser sends it with every save of a Wi-Fi device (`PUT /api/layout`, `positions[].anchor`) and the map
serves it back (`nodes[].anchor`). When the map loads and a pinned device is on a different access point, the pin is dropped
(`PUT /api/layout`, `clear: [ids]`, backed by `store.ClearLayout`) and the device is placed under the new access point. A pin
that was saved before this had no anchor: it keeps its place and gets the current access point recorded.

## Consequences
- A hand-placed Wi-Fi device stays where it was put until it roams; then it is organised again, not kept where it was.
- A save of a Wi-Fi device without an anchor (an older browser tab) clears the anchor; the next load records it again.
- Followers in Select mode are the Wi-Fi-only devices the map shows (the *Wi-Fi* button); a cabled device that also has a Wi-Fi
  association is not carried.
