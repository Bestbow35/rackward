# 0053 — Wi-Fi roam event, align row / column, picking on a touch screen, web tests
Status: accepted
Date: 2026-12-04
Amends: 0038 (Wi-Fi was "no events"), 0052 (what it left open)
*(Amended by 0062: Line up and Wi-Fi groups work as one.)*

## Context
Decision 0052 left five things open. The first four are small changes; the fifth is a gap in how the web app is checked.

## Decision
**`wifi_roamed` event.** A wireless device that is on another access point than at the last fresh read, with both
reads known, is one event (`diff/wifi.go`, subject `wifi:<device id>`): "phone-01 moved from ap-1 to ap-2", with both
access points and the signal in `before` / `after`. Nothing on the first read of a source, for a new device, for one that
left Wi-Fi, or when a source failed (it keeps its last read, so it can't roam). Severity info, class *device* in the
log. It is an alertable notice kind, but **in no preset**: phones roam all day, so a rule must be made on purpose
(narrow it with `match.device`). It is not drawn on the map and doesn't flash a card.

**Select button, and Line up.** Picking several devices was only possible with Shift-drag or Ctrl-click, which nothing on screen
mentions, and it did not work at first: the map rewrote React Flow's selection on every draw. The map now keeps who is
picked itself, from React Flow's own select changes. The toolbar has a **Select** button (everyone, not just touch). While it
is on, a click or tap picks or drops a device, a drag on the empty map draws a box (a finger still pans), the right and
middle mouse buttons pan, and dragging a picked device moves them all. A bar at the bottom says how many are picked and has
*Clear* and *Done*; the same bar appears for a Shift-drag or Ctrl-click without the button.

In Select mode a click adds a device to the picked ones or drops it (React Flow is told so for that one click, as for Ctrl-click);
grabbing a device that isn't picked starts a new pick of that device and moves only it, never the others; a click on the empty map
clears the picks. **Esc** drops the picks, and again leaves Select mode. The bar says how to pan (right-drag, middle-drag or
Space-drag) and finish. A device that is picked is never hidden by *Hide clients*. After an ordinary drag, the device is not left
looking picked. A refresh of the map (a scan) waits for a drag or a save in flight, so it can't put the old places back.

With two or more picked, the bar sets them out in a grid (`gridPositions` in `layout.ts`):
- **Rows or Columns, and how many.** *N rows* fills down a column at a time and grows to the right without limit; *N columns*
  fills across a row at a time and grows downward. One row and one column are the extremes. Order follows where the devices
  stand (left to right for rows, top to bottom for columns). Never more rows or columns than devices.
- **Spacing** by two sliders, *across* and *down*, 0 to 200 px, each on its own (default 24 and 16). A column is as wide as its
  widest card and a row as tall as its tallest, so a tall server card never overlaps the one under it. The grid starts at the
  top-left of where the devices stood.
- **Live.** *Line up* applies the settings; after that, changing rows / columns, the count or a slider sets the devices out again
  from where they stood before, so nothing drifts, and the places are saved a moment after the last change. *Undo* restores the
  old places. Picking other devices, or dragging, ends it. The choice is remembered in the browser (`rackward.grid`).
- On a phone the settings are folded behind **Line up…**, since they would cover the devices still to be tapped.
One picked device is the one whose panel is open; closing the panel drops it.

**ESXi guests behind switch ports.** Checked with the two recorded ESXi agents and a switch whose MAC table lists the
host's uplink and every VM NIC on one port (`correlate/esxi_test.go`): one cable, switch port to the host; the VMs are
guests of the host and get no cable of their own, no duplicates. That is the same path Proxmox guests take. What is
still unknown is a real host's switch, and it stays a live check.

**Web tests.** `vitest` 5.1.1 (dev only; `make web-test`, run in CI after the Go tests) covers the layout maths: AP columns,
natural order, placing a new device, and alignment. Components are not tested; the map's drag and selection code is
still checked by hand.

**The demo roams.** `phone-01` walks to `ap-office-01` for six minutes of each 15-minute demo cycle and back: two `wifi_roamed`
events, to see the feature without a UniFi (`demo.Script.PhoneRoams`, asserted in `TestScriptThroughPipeline`).

## Consequences
- The changes list gets a `wifi_roamed` line each time a device roams, which on a busy network is many. Filter or
  ignore the kind in the log's filters; it never alerts unless a rule asks.
- A new dev dependency, pinned exact and older than 14 days (`docs/dependencies.md`); npm 9.2 needs
  `--legacy-peer-deps` to install it.
