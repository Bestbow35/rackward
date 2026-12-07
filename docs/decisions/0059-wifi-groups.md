# 0059 — An access point keeps the layout of its Wi-Fi devices (Wi-Fi groups)
Status: accepted
Date: 2026-12-05
Amends: 0045 (Wi-Fi devices under their access point), 0053 (Line up), 0054 (Wi-Fi devices follow their access point)
*(Amended by 0062: Line up and Wi-Fi groups work as one.)*

## Context
Line up (0053) sets picked devices out in a grid, and saves each device's place, which pins it. That suits cabled
devices. Wi-Fi devices come and go: a phone roams, a laptop leaves, a guest's tablet joins. 0054 lets a pinned
Wi-Fi device go when it roams, and places it under the new access point in the usual block, so the grid the reader
made under an access point falls apart as soon as its devices change. What the reader wants to keep is the
*arrangement* under the access point, not each device's spot.

## Decision
**An access point can have a Wi-Fi group** (`wifi_group`, migration `00042`): the Line up settings (`by` rows or
columns, `count`, the two gaps) and where the grid's top-left corner sits relative to the access point (`dx`, `dy`).
It is saved for the access point, on the server, so every browser draws the same. It is called a Wi-Fi group
everywhere: on screen, in the API (`/api/wifi-groups`) and in the code (`wifi_group`, `WiFiGroup`); while one is being
made or changed, the screen calls what is being set its *Wi-Fi group layout*.

**Its Wi-Fi devices fill it, by name.** On every load, each device shown for its Wi-Fi alone (`wifi_only`) that is on
an access point with a Wi-Fi group, isn't taken out of it and isn't pinned is set out in that grid in natural name
order (`groupPositions` in `layout.ts`, the same grid code as Line up). A device that joins or roams in slots in
by name; one that leaves closes the gap. Their places aren't saved, which is what lets them follow. The other Wi-Fi
devices are placed in the usual block (0054), clear of the Wi-Fi groups. An access point without a Wi-Fi group is
unchanged.

**Every cell is the widest pill** (200 × 35 px). A Wi-Fi pill is 35 px tall and 120–200 px wide by its name;
sized by the widest pill in each column, as Line up does, the columns would shift whenever a long name joins or leaves.
With one cell size they never do, and the pills of a column line up on their left edge.

**It starts from the access point.** The grid's corner is the saved offset from the access point, or, for a new one,
centred just under the access point, as its Wi-Fi block is. Changing a saved group's settings keeps its centre, so
one centred under its access point stays centred. It is never taken from where the devices happen to stand
(Line up's rule), so one device dropped far away can't drag the whole grid with it.

**Made from the access point.** Its panel on the map has **Arrange Wi-Fi devices** (**Edit Wi-Fi group layout** once it
has one): Select mode turns on, every Wi-Fi device on it that isn't taken out is picked (the Wi-Fi devices are shown
first if they were hidden), and Line up's own bar opens, headed *\<access point\>'s Wi-Fi group layout*, saying
*sorted by name · devices that connect later fill in automatically*, with one more box:
**Save as \<access point\>'s Wi-Fi group layout**.
- While arranging, *Line up* sets them out by name in the Wi-Fi group's cells, so what is saved is what was seen.
- Ticked: the grid is saved for the access point (`PUT /api/wifi-groups/{id}`), and in the same write the server
  forgets the places of the access point's Wi-Fi devices that aren't taken out (it picks them with the map's own rule,
  `index.mapDevices`). The bar says *Saved: changes apply as you make them.*, and rows / columns, the count or a gap
  follow live and are saved a moment later.
- Unticked: the Wi-Fi group is removed (`DELETE`) and the devices are placed as before.
- An access point with no Wi-Fi devices can have one: it fills as they come.

**The frame.** While a Wi-Fi group is being arranged, and while its access point is dragged, a dashed outline named
*\<access point\>'s Wi-Fi group · N devices* is drawn around its devices as the grid sets them out. It follows the
access point, so while dragging it shows where the group will land. It isn't shown otherwise.

**The drop rules** are `dropRules` in `layout.ts`, apart from the map's drag code so they are tested:
- **Carry:** moving the access point never asks; its Wi-Fi group goes with it, and so do its other Wi-Fi devices
  (only pinned ones are saved where they landed, as before).
- **Move the group:** every device of a Wi-Fi group dragged together (Select mode) moves the group: its corner is
  saved again, nothing is pinned.
- **Remove some:** some of its devices dragged on their own ask, with the browser's own confirm dialog like
  *Re-arrange every device*: *Remove … from …'s Wi-Fi group?* OK: they stay where they were dropped (pinned, with the
  access point recorded, 0054) and are listed in `wifi_group_out`; they stay out, also after roaming away and back,
  until added back. Cancel: they go back to their cells.

A device taken out says so on its panel, which offers **Add back to \<access point\>'s Wi-Fi group**
(`PUT /api/wifi-groups/{id}/out`, `out: false`): it leaves the list and, in the same write, its place is forgotten.
A device in a group says *Part of \<access point\>'s Wi-Fi group.* The audit log, like its other entries, names the
access point by id: *Changed the Wi-Fi group of {id}*, *Removed the Wi-Fi group of {id}*, *Changed who is in the Wi-Fi
group of {id}*.

**Re-arrange** keeps each Wi-Fi group's grid and puts it at the nearest free spot under its own access point, the
busiest first, with the search the Wi-Fi block already used (`nearestFree`, lifted out of `placeOnAir`).

**A refresh while arranging** (a scan) keeps the bar and the map together: the map's copy of a Wi-Fi group is updated
the moment it is saved, and the picks follow the access point's devices as they join and leave, which the bar says for
10 s. Only the reader's own picks, or leaving Select mode, end arranging. On a phone the bar opens folded, as Select's.

## Consequences
- A busy access point stays tidy: phones that roam all day land in its grid by name, wherever they come from.
- Names decide the order, so a newcomer can shift the devices after it by one cell. That was chosen over keeping the
  order of arrival.
- A Wi-Fi group can be wider than the space Re-arrange leaves between access points (a 2-column group is ~420 px), so
  neighbouring groups can run together, and nothing says when a group covers other devices. Left for later, together:
  Re-arrange spacing access points by their groups, a frame that turns amber on overlap, and a map toolbar toggle to
  show every frame (kept per browser, like the other view buttons).
- The map's drag code is still checked by hand (0053); the drop rules are tested on their own (`layout.test.ts`), as
  are the layout maths, the store and the API (`wifi_group_test.go`).
