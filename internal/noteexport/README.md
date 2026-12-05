# internal/noteexport — M29 (decision 0057)
Writes every note as Markdown files in a zip, readable without Rackward (the lab that runs it may be the thing that's down).

`Write(ctx, w, src, names, now)` reads the notes and their attachments (one at a time) and writes `rackward-notes/README.md`
(index by device), `notes/<slug>-<id>.md` per note (title, kind, what it's about, version, review schedule, the text, *Files*,
*Linked from*) and `files/<note id>/<name>`. `[[links]]` become relative links between the files; a device or service becomes
its name in bold; a note that isn't found keeps its text and says so. A title link goes to the oldest note of that title, as in
the app. File names are ASCII slugs and attachment names lose separators, control characters and leading dots, repeats are
numbered: nothing leaves the folder when unzipped. `names` says what a subject is called (the API passes the inventory).
