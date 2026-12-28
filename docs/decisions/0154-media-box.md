# 0154: A media box is a rack of numbered holes

**Status:** proposed, 2026-12-27

## Context
Much home gear is not in a rack but in a structured media enclosure in a closet wall: a shallow metal box whose backboard has columns of holes.
Gear is strapped or screwed to the backboard, or put on a shelf clipped into it. A 28″ box is 14.25″ wide and 4″ deep with 52 holes to a column.
Racks (0019, 0111) counts U, has 19″ and 10″ widths, two faces and one thing per unit.

## Decision
- **A box is a rack with `form = "box"`.** Its units are holes, hole 1 lowest; an item's `position` is its lowest hole and `height` how many it covers.
  Cables, undo, power, assets, the floor plan and the export work as before and say "holes 1–9" instead of "U1".
- **Gear lies flat or stands upright** (`mount`), **at the left, middle or right** (`across`), and takes one, two or three thirds of the width
  (`cols`). Things that take different thirds share holes: three upright side by side, or a wide flat switch with something upright beside it.
- **The width is filled in from the model's size** (else two thirds flat, one upright) and can be changed. Two thirds in the middle reach into all
  three, so they share with nothing.
- **Ports face an edge** (`edge`): up or down for flat gear, left or right for upright. Unset is up, or toward the middle.
- **A shelf spans the box** and its holes are the shelf and the room above it. Nothing stands on upright gear.
- **A box has one face and no depth.** The rear view leaves boxes as they are.
- **Drawn to scale**, about 13 px to a hole. When the exact model is known, the holes it covers are filled in from its size; both ends can be typed over.
- **Cables run down the sides of the box and leave by the top or the bottom**, whichever is nearer.
- The form is fixed once the box is made, and gear can't swap places between a box and a rack.

## Consequences
The migration clears the undo history of the racks, which held rows without the new columns. A box holds up to 60 holes, the limit racks already have; a
taller enclosure needs a new migration. Mounting on the side walls of a box is not drawn.
