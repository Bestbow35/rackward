# 0106 — "Arrange Home for me"

Status: accepted
Date: 2026-12-20
Builds on: 0105 (Home's versions), 0082 (Home as YAML), 0079 (widgets that borrow a login)

## Context
After the first scan, Home lists every app Rackward found, in one column of groups as wide as their cards make them.
Making it look good takes many clicks: group widths, which cards first, which ones are noise, which widgets to add.

## Decision
- **Edit → More → Arrange Home for me** proposes a layout. It is shown as the list of what it changes, with a reason for
  each card it hides and each widget it adds. Nothing changes until *Apply*.
- **Offered once**, after a new install's first scan finds a service or source: a note at the top of Home, *Show me a
  layout* or *No thanks*. Either answer, or applying a proposal, ends the offer (`ui_setting home_arrange_offered`).
  Migration `00054` marks installs that have scanned already as answered: an upgraded Home looks as it did.
- **The layout logic is pure Go** (`internal/homearrange`), deterministic, with table tests. It builds a Home as YAML
  document from Home as it is; `homeyaml.Check` lists its changes and `homeyaml.Apply` applies them, the same path as a
  YAML document. `Check` now counts cards and groups as listed by their presence, so a document built in code (no
  line numbers) checks like one read from a file.
- **The rules** (details in `internal/homearrange/README.md`): groups get widths that fill rows of twelfths, with up to
  four small groups side by side; full-width groups keep *as many columns as fit*, since a fixed count suits one screen
  only, except a group with a wide card, which gets 4: an odd count (5 at 1920 px, seen on a real Home) leaves a hole
  after two wide cards, an even one never does. Cards with widgets come first, wide ones before the rest, so a row doesn't end in a hole. A widget with four
  figures or more gets a card two columns wide (a card one column wide holds three in a row). A port Rackward found
  without recognising its app, on a device with a recognised app, is hidden as a likely duplicate.
- **Never**: a recognised app, a link or a card made for widgets hidden; a name, icon, colour, description, address or a
  card's group changed; the groups' order, bookmarks, the info strip or the page settings touched. A width the user set
  on a card stays.
- **Widgets** come from the page's existing `allSuggested()`, and only those that borrow a source's or media app's
  login: nothing to type, no key in the request.
- **Undo:** Home is saved as a version (cause `arrange`) before applying; the toast's *Undo* restores it, as does
  *Versions*. If Home changed between the proposal and *Apply*, the server's new proposal differs from the list the
  user accepted, and nothing is applied (409); the drawer shows the new proposal.
- `POST /api/home/arrange/check`, `POST /api/home/arrange`, `POST /api/home/arrange/offered`: signed-in sessions only.

## Consequences
- A proposal applied twice changes nothing the second time.
- Group widths the user set are replaced; the list says so, and Undo puts them back.
- On the demo at 1920×1080, Home is about 10 % shorter after arranging (2443 → 2199 px), with no row ending in a hole.
