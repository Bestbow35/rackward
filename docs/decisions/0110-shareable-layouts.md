# 0110 — Shareable layouts

Status: accepted
Date: 2026-12-20
Builds on: 0082 (Home as YAML), 0105 (versions), 0106 (Arrange Home), 0109 (layouts per screen)

## Context
People like to copy a good-looking Home. A Home as YAML document can't be posted: it holds addresses, names, notes,
links and widget settings, and its cards are keyed by this install's numbers (`service:68`), which mean nothing on
another one.

## Decision
**A shared layout is its own small file**, `rackward: layout/1`, built from an **allow-list** of fields
(`internal/homeshare`, pure). Nothing reaches it unless it is named here:

| In the file | Never in the file |
|---|---|
| Page settings, except the title: tabs, card size, status style, the lines shown under cards (on/off), widths, header style, the built-in wallpaper's name and the background filters, card colour and opacity | The title, an uploaded image |
| Groups: name, width, layout, columns, bundled icon, tab, header hidden, folded, the section a group sits in | Bookmarks, the info strip |
| Cards Rackward found and recognised, as their **app** (`plex`, `radarr`): group, order, span, hidden, pinned | Addresses, domains, hostnames, device and guest names, source names, card keys, custom card names, descriptions, colours, icons chosen by hand |
| | Links and cards made for widgets, unrecognised services, widgets, their settings and keys, notes |

A group's name and a tab's name are the user's words, and the only free text in the file: the exact file is shown
before it is downloaded, so it can be read (and a group renamed) first.

**Export** (`GET /api/home/share`) writes the layout being viewed (decision 0109) and returns the text; the UI shows it
and downloads exactly that text.

**Import** treats the file as untrusted: the same strict parsing and size limit as Home as YAML (one document, known
fields only, at most 1 MiB, bounded lists, app names checked), then builds a Home as YAML document from Home as it is
with the file's arrangement laid over it, and checks it with `homeyaml.Check`, as Arrange Home does. So it shows:
- **matched**: each of the file's apps that this Home has, and the group it goes to (a second Sonarr in the file
  matches a second Sonarr here, in page order);
- **missing**: apps in the file this Home doesn't have (left out);
- **staying**: shown cards the file doesn't mention (links, other apps): they stay in their groups;
- and the list of changes. Nothing changes until it is accepted as shown (`409` otherwise); a version is saved first
  (cause `share`, migration `00056`), so it can be undone. The page settings from the file replace those it names;
  the title stays. Groups the file doesn't name stay, with their bookmarks. Widgets, names and links are untouched.

## Consequences
- Layouts can be posted and copied without leaking anything about the lab; a test fills Home with fake addresses,
  names and keys and checks that none of them reach the export.
- A shared layout carries no widgets: whoever imports it keeps their own (Arrange Home can suggest them).
- A file names apps by Rackward's app slugs; an app Rackward later renames would show as missing.
