# 0057 — M29: linked notes, backlinks, review dates, export
Status: accepted
Date: 2026-12-05
Builds on: 0037 (notes, runbooks, the DR document), 0050 (the rules for M27–M31)
Amends: the M29 checklist in three places (below): a note link by ID, the "changed since" clock, links in the DR document

## Context
M22 gave Rackward notes: Markdown about a device, a service or the lab, versioned, searchable. They are islands. Nothing
says which runbook mentions a device, which note a runbook belongs to, whether a note is still true, and getting them out
means one DR document. M29 makes them a documentation space that stays current. 0050's rules hold: nothing a token reads
may hold a secret (notes stay out of every token scope, as in 0055), no new dependency, notes outlive devices (0037).

## Decision
**Links** are `[[Note title]]`, `[[device:<id>|label]]` and `[[service:<number>|label]]`, plus **`[[note:<id>|label]]`**
(added: the picker "writes the ID form", and a note, unlike a device, has a title people change; a link by ID follows a
rename, a link by title is the one people type by hand). A title matches case-insensitively with spaces collapsed; with
two notes of one title the **oldest** gets the link. Inside `` `code` `` and fenced code, or after a backslash, `[[…]]` is
text. `internal/notes/links.go` (the server) and `web/src/markdown.tsx` (the page) read links by the same rules; both have
tests with the same cases. A note holds at most 500 links.
- The page shows a link as what it is: a note (link), a note that isn't written yet (dashed, and clicking opens a new note
  with that title), a deleted note (missing), a device or service no longer in the inventory (struck through, says so).
  Resolution is on the page, from `GET /api/notes/targets` (notes by title, devices, services, named: one small answer that
  also feeds the picker), so a preview of unsaved text resolves too.
- Typing `[[` (or *Link a note, device or service…*) opens the picker: matches start-first, at most 8, written in the ID form
  with the name as label. A name that has `[`, `]` or `|` in it is written with `(`, `)` and `-`. Removed devices aren't offered.

**`note_link`** (migration `00041`): `(note_id, kind, target)`, kind `note` (ID), `title` (lower-cased, resolved when read, so
it follows renames and notes written later), `device`, `service`. **Rewritten in the same transaction as each note version**
(`AddNote`, `UpdateNote`); deleting a note cascades. No foreign key to what's linked: notes outlive devices. Notes written
before M29 are indexed once by `Open` (only when the table is empty and some note has a `[[`).
- *Linked from*: `GET /api/notes/{id}` adds `linked_from` (the notes that link here by ID or, when it's the oldest of its title,
  by title; no text, no self-links). `GET /api/notes?device=<id>` adds `mentioned`: notes about something else that link to the
  device or to one of its services. The device page's card lists them under *Mentioned in*.

**Review dates** (same migration): `note.review_every` (0, 3, 6 or 12 months) and `reviewed_at`. A note is *due* once
`reviewed_at + review_every` has passed. **Saving a change** (a new version) and **Mark reviewed** (`POST
/api/notes/{id}/reviewed`, no version) set `reviewed_at`. The schedule isn't part of a version: changing only the interval
saves it without a version and without counting as a review; `PUT` without `review_every` keeps it (restoring an old version
doesn't turn the schedule off). Existing notes start with no schedule and `reviewed_at` = their last save. `GET /api/notes?due=1`
lists the due ones; every list answers `due_count`; each note has `review_every`, `reviewed_at`, `due_at`, `due`. Notes has a
*Due for review* filter with the count, a badge on each note, and Home says "N notes are due for review".

**Changed since written** (`GET /api/notes/{id}/changes`, for a note about a device or a service's device): events since the
note was last **edited or reviewed**, for that device: config changes, version changes (updates), cable changes (`link_added`,
`link_removed`, `link_moved`: recorded against one end of the cable, as on the device page), address changes; and for its
guests: `device_new`, `device_gone`, `device_added`, `device_removed` (a guest's own settings, power state and flapping links
are not a change to the host's document). A total, a count per kind, the eight newest, and a link to the Logs page filtered to
the device from that moment.
- **Deviation:** the checklist said "since its last edit". The clock starts at the *later* of the last edit and *Mark reviewed*:
  someone who read the note and called it right shouldn't be shown the same changes again.

**Templates** for a new note: runbook, incident, decision, service. Client-side only (`noteTemplates.ts`): they prefill the
title, text and kind, never replace written text without asking, and a note stays a note or a runbook.

**Export** (`GET /api/notes/export.zip`, `internal/noteexport`): a zip with `README.md` (the index by device), one
`notes/<slug>-<id>.md` per note (title, kind, what it's about, version and date, review schedule, the text, *Files*, *Linked
from*) and each attachment under `files/<note id>/`. `[[links]]` become ordinary relative links between the files; a device or
service becomes its name in bold; a missing note keeps its text, marked. Slugs are ASCII; attachment names have separators,
control characters and leading dots removed and repeats numbered, so nothing leaves the folder when unzipped. Attachments are
read one at a time. Needs a login: **notes are not in any token scope** (0055).

**The DR document** is read without Rackward, where a link goes nowhere: `drdoc` writes each `[[…]]` as its label, or the name
it stands for (a device's name, a note's title). *Amends* 0037's "notes in full" only in that.

**Demo:** the demo notes link each other and `pve-01` / `nas-01`; one link names a note that doesn't exist (the missing-note
case); *Internet and DNS* was "written" 130 days ago on a 3-month schedule, so one note is due.

## Consequences
- A rename breaks title links, not ID links; the page shows the broken one as missing and offers to write it.
- Backlinks cost nothing at read time (an indexed lookup); a save costs a parse of the note's text.
- A title link between two notes of the same title goes to the oldest, which can surprise: the ID form is what the picker writes.
- "Changed since" reads events, so it only knows what Rackward saw; it says nothing of edits made on a device Rackward doesn't read.
- Services' and devices' *mentions* use the IDs as stored: a device Rackward forgets and finds again under a new ID loses its links
  (its name stays as the label).
- The export is a snapshot; nothing syncs back. Importing is not built.
