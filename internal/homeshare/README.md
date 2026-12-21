# homeshare

A Home layout that is safe to post (decision 0110). Pure: no store, no I/O.

- `Export(ex homeimport.Existing)`: the layout being viewed as a `rackward: layout/1` YAML file, built from an
  **allow-list** of fields: page settings except the title, groups (name, section, width, layout, columns, bundled
  icon, tab, header hidden, folded), and each card Rackward found and recognised as `app:` with its span, hidden and
  pinned. Never: addresses, domains, hostnames, device, guest or source names, card keys, names or descriptions, links,
  cards made for widgets, unrecognised services, widgets and their settings or keys, bookmarks, the info strip, notes,
  the title or an uploaded image. A new field reaches the file only by being added to `File`, `Page`, `Group` or `Card`.
- `Read(data)`: strict, as for untrusted input: at most `MaxSize` (Home as YAML's 1 MiB), one document, known fields
  only, `rackward: layout/1`, bounded groups and cards, app names checked.
- `Propose(f, ex)`: lays a file over Home as it is and returns a `homeyaml.Doc` (checked by `homeyaml.Check`, applied
  by the API after saving a version) and a `Report`: **matched** (each app to a card of that app here, in page order),
  **missing** (apps this Home lacks), **staying** (shown cards the file doesn't name: they keep their places). The
  title, widgets, names, links, bookmarks and the info strip are untouched; groups the file doesn't name stay.

The test that fills Home with fake addresses, names and keys and finds none of them in the export is
`internal/api/homeshare_test.go` (`TestHomeShareIsSafe`); `share_test.go` does the same on `Existing`.
