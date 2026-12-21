# 0109 — Layouts per screen

Status: accepted (owner, 2026-12-20: with the three answers proposed below)
Date: 2026-12-20
Builds on: 0072 / 0073 / 0082 (Home's layout, edit mode, Home as YAML), 0105 (versions), 0106 (Arrange Home)

## Context
One Home serves a desktop, a wall tablet and a phone, which want different things: a wall tablet wants a few large
cards and no addresses, and a phone wants one column of what matters. Today the only ways to get that are a second
install or one compromise layout. A user should be able to save named layouts, choose one per browser, and open one
by URL. Cards, widgets and keys stay shared; only the look, groups, order, spans and hidden state differ.

## Decision

### What a layout holds, and what stays shared
| Per layout | Shared by all layouts |
|---|---|
| The page settings (`home.Look`: title, tabs, card size, the lines under a card, wallpaper, filters, …) | Cards' names, icons, colours, descriptions, addresses, and each card's own line choices (`show`) |
| Groups: order, width, layout, columns, icon, tab, header, folded, which section a group sits in | Links and cards made for widgets: adding or removing one adds or removes it everywhere |
| Each card's group, order, span, hidden and pinned | Widgets and their keys |
| What a card found later does in it (`new_cards`, below) | Bookmarks (in their group, by name), the info strip, the uploaded image |

A card's group counts as layout: a wall tablet may gather its cards into one "Now" group without moving them on the
desktop. A group exists in a layout when a card or bookmark of that layout is in it, or the layout has it as its own.

### Schema (migration `00055`; no old migration edited)
The **main layout is today's tables**, unchanged: `home_tile`, `home_group` and the `home_look` setting. An upgraded
Home is the main layout and looks the same, and every existing path (Homepage import and export, the API without a
layout, MCP, tokens) keeps reading it. Other layouts:

- `home_layout (id, slug UNIQUE, name UNIQUE, position, new_cards 'show'|'hide', look)`: `look` is the layout's
  `home.Look` as JSON. The slug is made from the name when the layout is made (`Wall tablet!` → `wall-tablet`, `main`
  is reserved) and **stays when it is renamed**, so a bookmarked URL keeps working.
- `home_layout_group (layout_id, name, …)`: `home_group`'s columns, per layout.
- `home_layout_tile (layout_id, tile_key, category, position, span, hidden, pinned)`: `hidden` NULL is the card's
  default, as in `home_tile`.
- Both cascade from `home_layout`. A link removed anywhere loses its rows in every layout, in the same transaction;
  so does a removed device's cards.
- `home_version` is made again with the cause `layout` (removing a layout saves a version first).

The main layout's name is the setting `home_main_layout` (default "Main"): it can be renamed, never removed. At most 10
layouts, the main one included. Names are unique, case aside.

**In code**, the layout rides in the request's context (`store.WithHomeLayout`): `HomeTiles`, `SetHomeTile`,
`AddHomeLink`, `DeleteHomeTile`, `SetHomeOrder`, the group functions and the `home_look` setting follow it, so the
API's handlers, Home as YAML and Arrange Home work on the layout being viewed without knowing about layouts. In a
layout, `HomeTiles` is the main rows with the layout's fields laid over them; `SetHomeTile` writes the shared fields to
the main row (no row is made when there is nothing shared to keep) and the rest to the layout's.

### Making, choosing and opening one
- *Edit → More → Layouts*: **New layout from this one** (copies the layout being viewed: its look, groups and a row for
  every card), rename, reorder, delete, and *new cards: show / hide*.
- **Per browser:** the layout picker on Home stores the choice in the browser (`rackward.home.layout`, like *Hide
  IPs*); nothing about a browser is stored on the server. An unknown or deleted slug falls back to Main.
- **By URL:** `#/home?layout=wall-tablet` opens that layout in this tab, without changing the browser's choice, for a
  kiosk or a bookmark; plain `#/home` is the browser's choice again. Every `/api/home` route takes the same
  `?layout=` (default: main). An unknown layout reads as the main one (a browser's choice may be gone; the browser then
  forgets it) and refuses a change with 404, so a change never lands on another layout.
- **Edit mode edits the layout being viewed.** The edit bar names it ("Editing Wall tablet"); per-layout changes stay
  in it. A shared change (a name, an icon, a widget) says *on every layout* in its editor.

### Cards found later
A card found after a layout was made has no row in it. In the main layout it appears as today. In another layout it
follows that layout's `new_cards`: **show** (the default) puts it at the end of its discovered group, one column wide;
**hide** keeps it hidden there until shown (a wall tablet stays as curated). A link added on another layout is new
here too and follows the same rule; a link added on this layout shows here, last. A metrics endpoint that starts hidden
(`App.Hidden`) stays hidden either way. Its row is written the first time the card is changed in that layout. A card
Rackward no longer finds drops out of every layout, as it does now; its rows stay, so it comes back in place.

### Home as YAML
A document is **one layout's view** of Home: `GET /api/home/yaml?layout=wall-tablet`. A non-main document starts
with `layout: Wall tablet`, and Check refuses it for any other layout, so a Wall tablet document can't be applied to
Main by mistake.
- `page` is that layout's page settings; `groups`, and each card's group, order, `span`, `hidden` and `pinned`, are
  that layout's.
- Shared fields (names, icons, colours, descriptions, URLs, `show`, widgets, bookmarks, `info`) apply to every layout,
  from any layout's document, and the header comment says so.
- **Leaving a link out**: in the main document it is removed, as today. In another layout's document it is **hidden
  in that layout** instead, with a warning that says so. A link added in any layout's document is new everywhere;
  other layouts place it by their `new_cards`.
- A document without `layout:` is the main layout's. The section list accepts `layout`.
- The list of layouts isn't in YAML: they are made and named in the UI. (A `layouts:` section that held all of them
  would make one document huge and every change ambiguous.)

### With the rest
- **Versions (0105)** cover every layout: the three new tables join `homeTables`, so one restore puts all of them back;
  the list says which layouts come back, go or change. Removing a layout saves one first.
- **Arrange Home (0106)** arranges the layout being viewed; its version covers all of them.
- **Homepage import and export** read and write the main layout only: Homepage has one layout. Other layouts place
  imported links by `new_cards`.
- **Shareable layouts (4.4)** export the layout being viewed.

## Consequences
- The main layout and every existing path stay as they are; only Home's reads and edits learn a layout.
- Each new layout copies one row per card, which is at most a few hundred rows.
- Two ways to change a card exist: shared fields change everywhere, and layout fields change here. The editors label
  which is which.
- Not covered: choosing a layout by screen size automatically. A browser's choice and the URL cover the three named
  cases. Breakpoint rules could come later on top of the same tables.

## The owner's answers (2026-12-20)
1. A card's group is per layout.
2. A card's own line choices (`show`) are shared.
3. A new layout shows new cards; each layout can be switched to keep them hidden.
