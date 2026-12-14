# 0082 — Home: group widths, sections, and Home as YAML
Status: accepted
Date: 2026-12-13
Amends: 0072 (Home's layout and import), 0073 (Home's live editing)

## Context
Home's groups could be laid out in only two ways. A group with stacked cards (Homepage's `column` style) sat beside
the stacked groups next to it, up to the page's *most group columns*. Every other group took a whole row. That can't
express a page like a typical Homepage dashboard: a *Services* heading over *Media*, *Apps*, *Network* and *DNS* side
by side, a wide group next to a narrow one, or a calendar between two columns. Homepage's own nested groups were
flattened on import.

The owner asked to be able to stack things however they like in edit mode, and for a YAML config for those who want
fine-grained control. The owner chose two things:
- **Layout:** sections plus a width per group, over a free dashboard grid.
- **YAML:** an editor inside the app, over a `home.yaml` file next to `config.yaml`.

## Decision
- **A width per group** (`home_group.width`, migration `00048`): in twelfths of its row, 3, 4, 6, 8, 9 or 12 (¼ ⅓ ½ ⅔ ¾
  and all of it), or 0 for automatic.
  - Groups go left to right and a row ends when the next one doesn't fit (`web/src/homeFlow.ts`, pure, with tests).
  - Automatic keeps M36's rule. A stacked group shares what its row has left with the other automatic ones, at most
    *most group columns* to a row, and the last row of such a run keeps the width of the row above. Any other group
    takes the whole row. Pages laid out before this change look the same.
  - A row is a CSS grid whose columns are the groups' shares, plus an empty column for what's left. Under 900 px every
    group takes the whole width.
  - In edit mode a group's right edge drags to a width, rounded to the nearest one. The group's settings have the same
    choice.
- **Sections** (`home_group.parent`): a group may sit inside another, which is then drawn as a section. Its heading
  comes first, then its own cards and bookmarks, then the groups inside it in their own rows, measured against the
  section.
  - **One level only.** The store refuses a parent that sits inside another group, and refuses to put a group that
    holds groups inside another.
  - The store keeps the parent's row, so a section with no cards of its own stays a place on the page.
  - Removing a group puts the groups inside it back on the page.
  - A group inside a section follows the section's tab. A section is drawn whenever a group inside it is, and its
    count is everything inside it.
  - Sections apply when cards are grouped by category. Grouped by device, the page stays flat.
- **Dragging:** each section's groups are a drag list (`sec:<name>`) beside the page's (`groups`).
  - Dropping a group in a section's list puts it inside. Dropping it on the page's list takes it out.
  - A group that holds groups can't be dropped into a section.
  - Each move has an *Undo* note, as before.
- **Homepage:**
  - **Import:** a nested group becomes a group inside its top group. A group nested deeper goes inside the top group,
    with a note. An import never takes a group out of the section it's in.
  - **Export:** nested groups are written inside their section in `services.yaml` and in `settings.yaml`'s layout. A
    section with no cards of its own is still written.
- **Home as YAML** (`internal/homeyaml`): Home's own format, beside the Homepage files.
  - **Contents:** `page` (the `home.Look`), `groups` and `info`. Groups are in page order, each with its `width`,
    `layout`, `columns`, `icon`, `tab`, `hide_header`, `folded`, `cards`, `bookmarks` and the `groups` inside it.
  - **Cards:** each carries its `key` (a comment says what Rackward found there), name, description, icon, span,
    colour, hidden, pinned, and its `widgets`. A widget carries its kind, address, settings, fields, custom fields,
    interval, list length and what it borrows.
  - **Keys:** no key is ever written. A comment lists which keys a widget holds, and `keys: {name: value}` replaces
    them.
  - **What a document means:**
    - A section left out stays as it is. Inside an entry, a setting left out takes its default.
    - A card found by Rackward stays even when left out (hide it instead). A link left out is removed.
    - Bookmarks, info items and widgets left out are removed. An entry with no id or key is new.
    - The order in the document is the order on the page.
  - **Checking:** `Read` parses strictly, refusing unknown settings with the setting's line, and stops at the first
    problem. `Check` then plans the document against Home as it is now (`homeimport.Existing`, the same snapshot the
    import uses). It finds every problem it can, by line, and lists each change in words. A document with a problem
    changes nothing. `Apply` makes the changes in an order the store accepts: groups left out, groups taken out of a
    section, groups on the page, groups inside one, then the order, cards, links, widgets, bookmarks and the info
    strip. Every write goes through the same store methods and widget manager as the UI's. A failure there doesn't
    stop the rest; it is listed.
  - **Routes:** `GET /api/home/yaml`, `POST /api/home/yaml/check` and `PUT /api/home/yaml` are for signed-in sessions
    only. No token can reach them.
  - **UI:** *Edit → More → Edit as YAML* (`web/src/HomeYAML.tsx`). It's a text box with line numbers, checked 0.6 s
    after each change. Problems link to their line, and the changes are listed, with removals marked. It offers
    *Apply*, *Undo my edits*, *Download* and *Open a file*.
- The demo seeds a section (*Arr stack* over *Media* and *Downloads*, half the row each). Its groups get a fixed
  order, where before they followed a map's random order.

## Consequences
- `home_group` gains two columns, and the group's DTO and `PUT /api/home/groups/{name}` gain `parent` and `width`
  (left out = kept).
- There's no `home.yaml` file read at start-up: the UI and the YAML are two views of the same stored data, and neither
  locks the other. A file could be added later on top of `homeyaml.Check`/`Apply`.
- Applying YAML isn't one transaction: the widget manager seals keys outside the store's. It is checked in full first,
  so a failure while applying is rare, and it is reported.
- Sections are one level deep, where Homepage allows more. A deeper Homepage group lands in its top group.
- Group widths on real screens, dragging a group's edge on a touch screen, and dragging groups in and out of sections
  wait for the final test pass (`lab/pending-live-checks.md`).
