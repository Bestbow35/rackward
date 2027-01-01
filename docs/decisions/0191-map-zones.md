# 0191 — Optional zones on the network map

Status: proposed
Date: 2026-12-30
Amends: 0050 (zones), 0112 (map layout and Undo)

## Context

Two racks in the same room can share a switch. Discovery can tell which
port a server uses, but the port alone says little about where the server
stands. Decision 0050 ruled out drawing the network by hand. The approach
agreed in [discussion #62](https://github.com/Bestbow35/rackward/discussions/62#discussioncomment-20893973)
lets people name areas of the existing map and fold them to see how
they connect. Cables still end at the devices.

## Decision

Keep automatic placement as the default. An editor can choose
**Add → Create zone** or start from selected cards. Give a zone a name
and a color, and optionally put it inside another zone, for example a
rack in a room. Viewers see the same layout.

Choose members in the editor, or set one device's zone in its panel, which
names the whole path (**Equipment room › Rack 01**). Each device can belong
directly to one zone.

A card assigned from its panel moves to a free place in the zone, without
asking: one **Undo** takes back both. It stays where it is if it already
stands in the frame, outside the zones nested in it. The frame grows only
when it has no room left, and then over as little as it can. Choosing
**No zone** leaves the card in place.

The place is free of every card, also of those this browser doesn't
show: hidden clients and Wi-Fi devices, and what is in a collapsed zone,
at the size it will be drawn. A device that was drawn in another card,
such as a client in a folded group, only gets its earlier place back if
that is still free. A real front (decision 0195) that is small now, for
want of room below it, gets a place with room for all of it. If there is
none, it goes where it fits as it is. Placement reserves the same space
for a Wi-Fi client whether it is visible or hidden. If clients have yet
to load and can't be read even on a second try, nothing changes and
the map says so.

Zone edits and **Undo** take turns. Dragging gives an immediate preview.
On release the move or resize waits for earlier edits to finish, and the
zone stays where it was put. Each edit applies the requested change to
the latest layout. For example, renaming a zone leaves its membership
alone. If what was changed in the editor doesn't fit any more, such as a
device from a zone that is still locked, nothing of it is saved and the
map says so.

If a change can't be saved, the map goes back to what the server has,
without a step to undo. **Undo** queued behind a refused change leaves
earlier edits alone, but takes back a card that was dragged after it. If
saving the undo itself fails, the same zone edit is still available to
undo.

A new zone's frame goes round its devices where they stand. Whatever else is
in it makes way, to the nearest free place outside, and the same goes when
an empty zone gets its first devices in the editor. Another zone moves as a
whole, and an access point takes its Wi-Fi devices along. A device of the
surrounding zone stays in that one if there is room. If the surrounding zone
grows with the new one, what it newly covers makes way too. Locked zones and
the devices directly in them stay. A real front that gets more room by this
counts at its full size (0195). The same **Undo** takes back the zone and
these moves. Later edits, moves and resizing leave other cards alone. If it
can't be saved, its editor opens again with what was filled in, and says why.

The automatic place of an access point's Wi-Fi devices is clear of the zones
the access point isn't in.

A card can still end up on a zone without belonging to it. **View → Devices
not in a zone** points out every device that has none and fades the rest.
Cards that stand on a zone's frame say so and come first when stepping
through them, and each step opens the device's panel to set its zone.
Wi-Fi-only devices aren't listed, because they follow their access point.

The same bar adds all devices that stand on a zone to it with one button, or
with a menu when they stand on several zones. **Add to zone** does this for
the cards selected on the map. While the bar is open, a box drawn round
cards selects only the devices without a zone. Each card follows the rules
for one assigned from its panel, folded clients count as their devices, and
all of it is one save and one **Undo**. Devices in a locked zone stay there.

A zone can also take in the clients plugged into its switches (0205).

Moving a card across a border leaves its membership alone. The assignment
follows the device ID through port changes and temporary absences.
Wi-Fi-only devices follow their current access point (0054). Roaming
doesn't write a new assignment.

Moving a room carries its racks and their devices. A lock keeps a zone in
place relative to its parent and prevents moving its direct members
separately. A frame can grow to fit its contents. Resizing it leaves the
cards in place. Removing it brings its devices and nested zones up one
level, at the same coordinates. **Tidy up** leaves assigned cards in place.

Anyone looking at the map can collapse a zone. The browser remembers which
zones are closed, like the other map display choices. A closed zone counts
its devices, including nested zones, and flags those needing attention.
Internal links disappear. Each external connection gets its own line, even
when the far end is a folded client card.

A bond stays one line. Show a pair of physical ports only when the evidence
identifies that pair (0185). If the switch reports a whole trunk, name
the trunk and show the possible ports without pairing them by order.
When Rackward identifies a port on a later scan, show the confirmed pair.
Selecting an external cable reveals both ends and opens only the necessary
zones. **Previous view** or Escape restores the folds, pan and zoom.

## Consequences

Migration `00089` stores the frames and direct membership by view. Only
`main` is in use. `GET /api/topology` returns the tree in `zones`. For
members missing from the list of nodes, `zone_positions` gives their
saved coordinates so they move with their zone too. The public showcase
omits both fields.

`PUT /api/layout` saves the whole zone tree and the positions moved with it
in one transaction. Older clients omit `zones`, which keeps the tree.
Sending `[]` removes it. If two editors change the tree, the last save
wins. **Undo** restores only the positions affected by a zone edit and
skips the edit if a refresh has brought in a different tree.
Folding and tracing never save layout changes. The map projects the existing
links onto the outermost closed zones and keeps their real endpoint IDs.
