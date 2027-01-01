# 0195: Industrial switches and DIN rails

**Status:** proposed, 2026-12-30

## Context
Industrial switches (Allen-Bradley Stratix, FortiSwitch Rugged) stand upright on a DIN rail, on a wall or in a control panel. Rackward drew them as a 1U front with
generic ports, and the Racks page had no place for them but a rack unit. Their fronts differ from rack switches too: columns of ports, with a console,
cages and jacks under one another, sometimes counted from the bottom, and modules beside the switch.

## Decision
- **DIN rails are a rack with `form = "din"`.** Its units are the rails, 1 to 12, rail 1 lowest. Each rail is an item of the kind `shelf` with the look
  `din-rail`, there from the start; what is clipped on it stands on that shelf (0111). Cables, undo, the floor plan and the exports work as before and say
  "rail 2" instead of "U2". Fewer rails is refused while something is on one that would go; a rail can't be moved, swapped or removed by itself.
- **Gear is drawn upright and to scale**, about 1.8 px to a millimetre, in order from the left. A model we know has its size, with its modules beside it;
  anything else a size by its ports. The drawing is as wide as a rack, or as its fullest rail needs. There is one face and no depth.
- **A gear file can have a `panel`: the front as it really looks**, in millimetres. It says where each socket's frame is and draws the rest: terminals, covers, lamps, print. `front` stays the
  source of what the sockets are and what their keys are; the panel only places them, and the loader refuses one that misses a socket, has one twice or lies outside the plate. The same drawing is on
  the rail and on the switch's page (`web/src/GearPanel.tsx`), and a plainer one of it on the map. A module has its own panel beside the switch's; one that nobody measured gets a plain plate with its sockets.
  The positions were measured in photos straightened to the size in the data sheet. Shapes are our own: no photos and no logos, the maker's name is plain text.
- **Only the lamps of ports are ever lit,** by their live state. What the other lamps say isn't read, so they stay dark.
- **Cables leave downward**, toward the wire duct.
- **A faceplate block can be `below` the one before it**, and count `bottom-up`. The map lays such a tall panel on its side, when it has no measured front.
- **A gear group can say how the device names its ports** (`names: "Gi1/{n}"`), because on a Stratix the numbers alone aren't unique (`Fa1/1` and `Gi1/1`).
- **`1783-…` is Rockwell Automation**, though it runs Cisco's IOS and answers as Cisco.
- **IOS XE's `Ap1/1`** is a virtual port, not a socket. A port that is "not present" stays when another one of its module is there: an empty cage reports that.
- **An expansion module is chosen by the user**: the switch doesn't say over the MIBs we read which one it has. Until then its ports are listed beside the drawing.

## Consequences
The migration widens the check on `rack.form` and clears the undo history of the racks. The width of a rail isn't asked for. Sockets under a screwed cover are left
out unless their place is printed. Which half of the fronts was read from a figure and which from a photo is in `gear/specs.yaml`.
The photo of an MMX8SA shows a plate of 66 mm where the data sheet's drawing for all 8-port modules says 40.6 mm; the photo is followed.

**On the map** a switch with a panel has a plainer drawing of that same front, upright, as large as the room down to the next card allows (0.4 to 1.1 px a mm). Without that room it is an ordinary card.
The frame of a zone it isn't in (0191) ends that room as a card does. Frames are worked out from cards of the usual size, so a front never changes the frame that limits it.
A cabinet is for matching the hardware, a map for finding a port and following its cable. So the map keeps the enclosure, its color and name, and every socket and terminal in its place, and leaves out screws, small print, the rail and lamps we don't read.
Port numbers have a size of their own there (up to 8 px, as on other fronts), on the side the cables don't take; where the cables need both sides, the number is in the empty socket, or in a tag on the plug. A number is never nearer to another socket than to its own.
The banks are named after the interfaces (`Gi1`, `Gi2`), because a switch and its module both count from 1, and a management port has a purple surround. The smallest fronts may only have the numbers of the ports in use. `web/src/panelLabels.ts` decides all of this from the one panel; gear files have nothing for it.
Its cables run in lanes beside the sockets, on the side of the latch where they fit: the lowest socket has the nearest lane, so they don't cross each other or cover a jack. New cards and *Tidy up* leave room for the tall one. The side panel of the map has the full front, on its rail, and says when the ports left over are on a module nobody chose.
The map asks for the gear library only when `/api/devices/{id}/ports` says `drawn`.
