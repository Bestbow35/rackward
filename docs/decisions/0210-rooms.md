# 0210 — Rooms

Status: accepted
Date: 2027-01-01
Amends: 0019 (the rack view), 0038 (floor plans: a jack's cable can end in a room), 0111 (shelves, sides and undo)

## Context
The Racks page could say where something sits in a rack, but not that a TV stands in the living room. Gear outside a rack had no place, and a cable that left
the rack only had a text such as "Kitchen", which nothing could follow or rename. Agreed in issue #150.

## Decision
- **A room has a name and, if you like, a group** ("Upstairs", "Outside"). A name is used once in a group, ignoring case. A terrace is a room like any other.
- **Gear is in a rack or in a room, never both**, and a device has one place. In a room it has no units, side or shelf, only a note such as "TV stand". A rack,
  media box or wall with DIN rails can *stand in* a room.
- **Rooms are tiles to the right of the racks, on the same page** (`#/racks?room=<id>`), since a cable from a rack to a room is one thing to look at. A tile says what
  is in the room. Its details, under its group, say how each thing in it is wired, step by step. In Arrange a tile takes what you drop on it, in Cabling it is the end
  of a cable. A home without a rack has the same page with only the tiles.
- **A cable to a room is drawn only when one of its ends is picked**, behind the tiles. With many rooms, all of them at once hide the racks. On a phone the rooms
  are below the racks and no cable is drawn to them: the details say the same in words.
- **A cable can end at something in a room, or at the room alone** and be narrowed down later. Gear in rooms can be cabled to each other. Where a cable goes can
  still be a text; if one room has that name, the page offers to end it there. Rackward never does that by itself.
- **`exit` holds the room's name** when a cable ends at a room, and follows when the room is renamed, as it does for jacks. What only reads `exit` stays right.
  A text that merely looks the same isn't touched.
- **Removing a room asks first** and says what goes: its gear, and the cables between things in it. A cable from elsewhere stays and leaves to the room's old name; racks
  that stood there stay. Linked devices stay in the inventory. One *Undo* brings everything back.
- **`Racks` still returns only what is in racks**, because its readers count units and print positions. `Rooms` returns the rest. Labels, the port map, jack traces, assets,
  power, controllers and the recovery document read both.
- **The migration rebuilds `rack_item` and `rack_cable` once.** `rack_id` can now be empty. The same rebuild makes room for cables whose end is loose or unknown and for other
  cable types, so those need no second one: `a_item` and the ports can be empty, and the lists of kinds and cable types moved from the database's checks to Go. Until
  they are built, Go refuses what the database refused.

## Consequences
Foreign keys can't be turned off in a migration's transaction, and dropping `rack_item` empties every table that cascades from it. So the migration puts cables, power feeds, panels on floor
plans and controllers aside and puts them back. `TestUpgradeFromEveryRelease` only counts rows, so `00098` has a test of its own that compares every row before and after.
The undo steps of the racks from before the upgrade are gone. Going back a version removes rooms and the gear in them. Rooms aren't tied to the rooms drawn on a floor plan yet.
