# 0104 — The lines on a card, Hide IPs with the page, layout presets

Status: accepted
Date: 2026-12-20
Amends: 0072 (Home's page settings), 0073 (live editing), 0082 (Home as YAML)

## Context
A Home card shows up to four lines under its name: its description (or, without one, the name of the device it runs on),
its address, and for a container or VM a guest line ("LXC running on pve-01"). None of them could be turned off, except the
addresses, and those only per browser with *Hide IPs*. A wall tablet or a screenshot wants fewer lines; a busy page wants
smaller cards.

## Decision
### The lines, per page and per card
- Four page settings in `home.Look`: `show_address`, `show_device`, `show_guest`, `show_description`. All on by default. The look is
  stored as JSON and read over `DefaultLook`, so a page saved before them gets them on and looks the same; no migration.
- A card can choose for itself: four nullable columns on `home_tile` (migration `00052`), `store.HomeTile.Show`. NULL follows
  the page. The API's card carries `show` (only the lines the card chose) and a card edit takes `show` (the whole choice;
  left out keeps it). In Home as YAML a card has `show: {address: false}`; a line left out follows the page. Unknown lines
  are problems, as everywhere in the document.
- When the description is hidden, the device's name takes its place only when the device line is on.
- The card editor offers, under *On the page*, each line the card has: *As the page*, *Show* or *Hide*.
- Homepage's files have nothing like these lines, so the Homepage import and export don't carry them.

### Hide IPs: one browser's choice over the page's
- `show_address` is the default for every browser. *Hide IPs* / *Show IPs* stays, as this browser's choice over it, kept under
  the same key (`rackward.home.addresses`, `hidden` or `shown`).
- The choice lasts only while it differs from the page: a click that brings it back to the page's setting drops it, and so
  does loading Home when the page already makes it. A browser that saved `hidden` before keeps hiding addresses; one that
  saved `shown` had the old default and now follows the page, which also shows them, so nothing changes on screen.
- *Hide IPs* hides every address, also on a card that shows its own: it's for screenshots. *Show IPs* reads the page as
  showing addresses; a card that hides its own still does.

### Layout presets
- *Page settings* opens with three presets (`web/src/homePresets.ts`). Each sets only existing settings, all at once:

  | | card size | address, device, guest | description | live figures | latency and uptime |
  |---|---|---|---|---|---|
  | Compact | small | off | off | off | off |
  | Comfortable (the defaults) | normal | on | on | on | on |
  | Wall display | large | off | on | on | off |

- A preset isn't a mode: nothing stores which one was picked. The drawer shows the one the settings match, or none
  ("your own mix"). It previews through the drawer's live look, so *Undo my changes* puts back the look the drawer opened
  with. It never moves, hides or removes cards or groups, and a card's own line choices stay. Home as YAML holds only the
  settings it set.
- On the demo at 1920×1080 the page is 2443 px tall with Comfortable and 1828 px with Compact. The rest of Compact's height
  is the widgets, which a preset doesn't change.

## Consequences
- Existing pages and cards look the same after an upgrade.
- A YAML document written before this has no `show:`; applying it puts cards that chose their lines back on the page's.
