# 0062 — One Line up for Wi-Fi devices: Wi-Fi groups and placing by hand work as one
Status: accepted
Date: 2026-12-06
Amends: 0053 (Line up), 0054 (Wi-Fi devices follow their access point), 0059 (Wi-Fi groups)

## Context
Two ways of setting out Wi-Fi devices grew side by side. Line up (0053) sets any picked devices out in a grid and
saves each one's place, which pins a Wi-Fi device (0054). Wi-Fi groups (0059, a contribution) reused Line up's bar
from the access point's panel and added a checkbox, *Save as …'s Wi-Fi group layout*: ticked, the grid was kept for
the access point; unticked, it was Line up again, by name. Where they met they disagreed:
- Line up of some of a Wi-Fi group's devices saved their places, and a device with a place is left out of the grid,
  so they quietly fell out of the group. A drag of the same devices asks first; Line up didn't, didn't list them as
  taken out, and their panel still said *Part of …'s Wi-Fi group*, with no Add back.
- The same arrangement was reached two ways, with different results, depending on where it was started.

## Decision
**One Line up, and what it does depends on what is picked.**
- Picked devices that are **exactly one access point's Wi-Fi devices** (those shown for their Wi-Fi alone, not taken
  out of its group) are that access point's Wi-Fi group, however they were picked: *Arrange Wi-Fi devices* on its
  panel, a box, or clicks in Select mode (`wholeWiFiOf` in `layout.ts`; two at least, so opening the panel of an
  access point's only Wi-Fi device isn't taken for it). The bar is headed *\<access point\>'s Wi-Fi group*, and
  **Line up makes the Wi-Fi group**: there is no checkbox. Once it is kept, the bar says so and offers **Remove Wi-Fi
  group**, which puts its devices under the access point as before. The panel's button reads *Edit Wi-Fi group* once
  there is one.
- **Any other picks** are lined up as before, each place saved, and **Undo** puts them back; Wi-Fi devices that had
  no place of their own lose the one Line up gave them, so they follow their access point again.

**Select is for the map's main devices and never changes a Wi-Fi group.** Only its editor does: *Edit Wi-Fi group* on
the access point's panel, or picking exactly that group in Select mode.
- **A group is picked whole.** In Select mode picking one of its devices (a click or a box over part of it) picks all
  of them, and un-picking one un-picks them all (`wholeGroups`). One group picked on its own is its editor; the group
  with other devices is a mass selection. Picking several without Select mode follows the same rule: Shift-click
  (which adds a device as Ctrl/Cmd-click does), Ctrl/Cmd-click and a Shift-drag box; a group picked that way on its own
  opens its editor and turns Select mode on. Only a plain click picks a single device, for its panel.
- **A mass selection leaves groups alone.** Line up skips their devices, and the bar says so (*N in Wi-Fi groups: they
  stay in their groups and go where their access point goes*). A group's devices can't be dragged unless it is being
  arranged; moving the access point carries the group, as before.
- **Taking one device out** is on its panel: *Take out of …'s Wi-Fi group* (it is placed apart from the group and can
  then be moved on its own), next to the existing *Add back*. Dropping some of a group's devices away while editing
  it still asks first (0059).
- How arranging started decides what a click does: from the panel's button, a click elsewhere finishes it (as *Done*);
  from picks in Select mode, Select goes on as usual.

**Arranging a Wi-Fi group, from the bar or the map.**
- **A side of the access point:** *Above · Below · Left · Right* in the bar puts the group centred on that side
  (`sideCorner`), one not kept yet is made there, and the button of the side it's on is lit (`sideOf`). Changing rows
  or columns, the count or a gap keeps it on its side: the middle of the edge facing the access point stays put
  (`keepSide`), so one centred under it stays centred, and one on the left grows away to the left.
- **Anywhere:** its frame is grabbed by its edges or its name (marked with a move icon) and dragged; its devices go
  along and the place is saved relative to the access point. Inside the frame the map and its devices work as usual.
- **Dragging the access point** while arranging carries the group along and arranging goes on: the drag makes the
  access point the only pick while it moves (React Flow's rule), and the group's devices are picked again on drop.
- **A click elsewhere finishes it**, as *Done* does, when it was opened from the panel: on the empty map, or on a
  device, whose panel then opens.

**One rule for a Wi-Fi device's place.** On an access point with a Wi-Fi group, a Wi-Fi device is either set out in the
grid or taken out of it; a place of its own means taken out. A device left with a place but not listed (by a Line
up before this) is recorded as taken out when the map loads (`strayMembers`), once.

**One account of it on a Wi-Fi device's panel**, with the way back where there is one:
*Part of …'s Wi-Fi group.* · *Taken out of …'s Wi-Fi group* (**Add back**) · *Placed by hand* (**Put back under
\<access point\>**: its place is forgotten and it follows the access point again, the pin 0054 couldn't take back
by hand) · *Placed under \<access point\>*.

**Escape leaves Select mode.** React Flow picks a focused device that isn't picked when Escape is pressed on it, and a
device stays focused after it is clicked, so Escape could never leave Select mode after a device had been clicked
(before this change too). A pick made during an Escape key press is ignored; Enter and Space still pick.

## Consequences
- Picking every Wi-Fi device of an access point and pressing Line up now always makes its Wi-Fi group; there is no
  way to pin each of them by name in one go. Pinning stays for some of them, or a drag.
- A Wi-Fi group can't be split by accident: not by a box, a Line up or a drag. Splitting it is *Take out* on a device's
  panel, or dropping some of its devices away while editing it.
- No server, API or database change: the store and `/api/wifi-groups` are as 0059 made them.
- The rules are pure functions in `layout.ts` with tests; the map's whole flow was checked in a browser against the demo.
