# 0113 — Racks: cables in full, the route of the one you point at, and the drag list back in View

Status: accepted
Date: 2026-12-21
Amends: 0111 (faint cables; View without the hardware list)

## Context
0111 drew every cable at 18 % outside Cabling until its hardware was selected, to keep names readable. In use the cables were
too hard to see (owner, after v1.16.0). A cable's tooltip also existed only in Cabling, and named the two ends of that one
cable, not the run it is part of. 0111 also moved the list to drag hardware from into Arrange, so in View, the first mode,
*Add hardware* only opened a form. The owner preferred the drag and drop that was there before.

## Decision
- **Cables are drawn in full in every mode.** With hardware selected, or a cable pointed at, the others go to 30 %.
- **The cable channels start on the rails** (`CHANNEL`), 9 px further out than before. That is what keeps names and status
  lights clear, instead of fading.
- **Pointing at a cable tells its run** (`RackRoute.tsx`): every stop with its rack and unit, each cable's color, medium and
  label, and patch panel ports front to back. It starts at hardware when one end is hardware and ends outside the rack when
  it leaves it (`runOf`). The whole run lights up. On a port, it is the run of the cable plugged in there.
- **The far end of a cable that leaves the rack** is named from discovery (`linkOfRun`, `farEnd`): the link the cable is tied
  to, else the only link seen at the port it starts at. With several links at that port nothing is named.
- **A discovered link nobody routed says so**: both ends are known, how the cable runs isn't filled in. A drawn path is a
  drawing, so the box never describes it as the real one.
- **Cables are found by geometry** (`isPointInStroke`), not by pointer events, so hardware and ports under a cable keep their
  clicks and drags. A port's own tooltip moves into the box while the pointer is on it, so the two don't overlap.
- **Touch:** in View, a tap on a cable shows its run. A tap on a live port still opens that port. In Cabling a tap edits.
- Off while a cable is in hand or a port is being picked.
- **The hardware list is beside the racks in View too**, above *At a glance*, and empty slots open the mount form again.
  Selecting hardware shows its details in that place. *Add hardware* closes them and points at the *Hardware library*. Moving
  what is already mounted stays in Arrange, so a click in View can't shift anything.

`runOf`, `linkOfRun` and `farEnd` are pure (`web/src/rackView.ts`, `rackView.test.ts`).

## Consequences
- Cables that share a lane lie on top of each other; the box says how many more there are and that a port picks one.
- The run follows typed-in cables and discovered links as drawn; with *Discovered links* off, those aren't followed.
