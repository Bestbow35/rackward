# 0105 — Home's version history

Status: accepted
Date: 2026-12-20
Amends: 0082 (Home as YAML), 0072 (the Homepage import), 0104 (layout presets)

## Context
Home as YAML, the Homepage import, a layout preset and (decision 0106) "Arrange Home" each change much of Home at once.
Undoing one by hand is hard, and a YAML document can't do it: it has no widget keys, and a link, widget or bookmark it
removed loses its ID, so a document written before can't bring them back.

## Decision
- **A version is a copy of Home's own rows**, not a document: every row of `home_tile`, `home_widget`, `home_group`,
  `home_bookmark`, `home_info` and `home_icon`, and the page settings (`home_look`), in `home_version` (migration `00053`).
  Rows are copied column by column, so a version from before a later migration still restores; a column it lacks takes
  its default.
- **Keys stay sealed, and widgets keep their IDs.** A widget's key is sealed with `widget:<id>:<input>` as its context
  (`internal/widgets`), so it opens only under that ID. A restore writes each row back with its own ID. SQLite's
  `AUTOINCREMENT` never hands an ID out twice, so the old ID is free; a widget added later gets a higher one. A link's
  key can be reused (`max + 1`), which is why a restore replaces Home as a whole, never part of it.
- **Uploaded icons** are kept once in `home_version_blob`, by SHA-256, shared between versions, and removed when no
  version names them. **The background image isn't part of a version**: none of the four changes it, and it can be
  10 MB. A restore leaves the background as it is.
- **When:** before a YAML apply that changes something, before a Homepage import, before the first layout preset each
  time *Page settings* is open (the page asks for it: `POST /api/home/versions {cause: preset}`), and before
  "Arrange Home". Nothing is saved when Home is the same as in the last version. The last 20 are kept.
  A YAML apply or an import whose version can't be saved changes nothing.
- **Restore** saves Home as it is first (cause `restore`), then replaces the tables in one transaction. The widget
  manager forgets its clients (`Manager.Reset`) and the home loop reads the links' pages again.
- **A version never leaves the server.** `GET /api/home/versions` gives each one's time, cause and what restoring it
  would change, in words (`internal/homeversion`, names only: no address, setting or key). API tokens can't read it.
- *Edit → More → Versions* lists them; a row opens to its changes and *Restore this version*, which asks once.

## Consequences
- One click undoes a YAML apply, an import, presets or Arrange Home, including widgets and their keys.
- Removing a card by hand saves no version; a restore of an earlier one brings it back with the rest of that Home.
- A restore also undoes any change made by hand since that version; the version saved before it brings those back.
