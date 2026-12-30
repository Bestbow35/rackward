# internal/showcase — M25 (decisions 0041, 0132)
The lab with made-up names: what the showcase's frame reads instead of the real answers, the stats card, and the public share page.
Pure: no store, no network.

- `Names` (`NewNames(vocab)`, one per process) gives every identifier a made-up one and keeps to it. `Learn(Lab)` takes in what the store
  knows; names given before stay. Devices are numbered by kind and place on the map (`switch-02`, `camera-01`), never by a name
  somebody has; racks `Rack 1`; IPv4 a made-up `10.x.y` per real /24 with the host part kept; MACs, serials, domains likewise.
- `Names.Clean(route, body, Options)` rewrites one JSON answer. Each text goes through its field's rule (`rules.go`, looked up as
  `route:parent.key`, `parent.key`, `route:key`, `key`), then through one more search; what still identifies the lab becomes `•••`.
  **A field without a rule is left out** and listed in `Cleaned.Undecided`; the API logs those at debug and `TestShowcaseOnTheDemo` fails on them.
- **Adding a field to an answer the pages read:** give it a rule. `rKeep` only for Rackward's own words, times and products; `rText` for a sentence
  Rackward writes; `rSaid` for another program's words; `named("…")` for what people name; `rDrop` if a picture doesn't need it.
- `Clean` omits `zones` and `zone_positions` from `topology` to avoid exposing names, locations or groups of devices.
- `Names.Find(text)` lists what in a text identifies the lab; empty = safe. Ordinary words, products and the UI's own words don't count
  (`words.go`, `vocab`).
- `PNG` checks an uploaded picture and keeps only what draws it. `CardSVG` draws the stats card, `Summary` says it in a line.
- `Page` + `PageCSP`: the share page (pictures with a download link each, no script; its one style allowed by hash).
