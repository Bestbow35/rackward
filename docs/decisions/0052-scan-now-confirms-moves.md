# 0052 — Scan now confirms a move; devices on an access point stand in a column; pick several devices
Status: accepted
Date: 2026-12-04

## Context
Suggestions from a user (2026-12-04):
- *Scan now* doesn't pick up a change the UniFi app already shows, such as a device that moved to another access point.
- Auto layout should put the devices on an access point in one column or row.
- Several devices should be movable at once.

**Why *Scan now* seemed to miss a move.** A device or cable that is missing from a cycle only goes down after it's been
missing for `schedule.gone_after_cycles` cycles in a row (default 2, so a collector that returns partial data
doesn't make things flap). A Wi-Fi client's access point is current state and follows at once, but its old
wired link stays *up* for the first missing cycle. One *Scan now* is one cycle, so the map showed the device in both
places until the next scheduled scan, minutes later.

## Decision
**Scan now repeats the cycle `gone_after_cycles` times in a row** (at most 5), through `Scheduler.Scan`, which only
`POST /api/scan` uses (`api.Deps.Scan`). The debounce is unchanged: it still needs that many cycles without the thing,
so a flaky read can't make a device vanish, and the cycles are now one click apart instead of one interval. Every other
trigger (a source saved, an action, the power watch) is still one cycle. The button stays on *Scanning…* until a few
seconds after the last cycle's update (at most 90 s), not for a fixed 8 s.

**Auto layout.** An access point's leaf devices are laid out down one column under it, a second column only past 8,
as the Wi-Fi-only devices already were (`placeOnAir`); other devices keep the grid of up to 4. A device added later
that belongs to an access point is placed at the next free spot straight down its column. Fresh layouts sort names
naturally (`c2` before `c10`). Positions already saved never move.

**Several devices at once.** Shift-drag on the map draws a box, Ctrl/Cmd-click adds or removes one; dragging any picked
device (or the box around them) moves them all, with the lead device snapping to the others as before, and every
position is saved. A bar names how many are picked and has *Clear*. Picking several closes the device panel.

## Consequences
- A *Scan now* takes up to `gone_after_cycles` times as long and asks each source that many times. A source that
  rate-limits logins sees them close together.
- Only the wait for the debounce is removed. A source that is failing is still never taken as saying a device is gone.
- Wi-Fi roaming is now an event of its own (decision 0053); the map follows it at once as before.
- Touch screens have no Shift key: decision 0053 gives them a pick mode.
