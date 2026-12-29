# internal/homeyaml — Home as one YAML document (decision 0082)
A document is one layout's (decision 0109): a layout other than the main one starts with `layout: <name>`, Check refuses
it for another layout, its `page`, groups and each card's group, order, `span`, `hidden` and `pinned` are that
layout's, and a link it leaves out is hidden there (a warning says so) instead of removed.
All of Home in one file, for people who'd rather type than drag: `page` (the `home.Look`; its `background` names a
built-in wallpaper, never image data: decision 0108), `groups` in page order
(each with `width`, `layout`, `columns`, `icon`, `tab`, `hide_header`, `folded`, its `cards` with their `widgets` and
their own `show: {address, device, guest, description}` (decision 0104: a line left out follows the page's `show_*`), its
`bookmarks`, and the `groups` inside it, one level), and `info` (the info strip). It's Home's own format, next to
Homepage's (`internal/homeimport`). **No store access of its own:** the API passes what Home holds now
(`homeimport.Existing`, the import's snapshot) and a `Target` to write through (the store's Home methods, the widget
manager, `RemoveLink`, `CheckInfo` for the info strip's settings, and `CheckWidget` for a new or changed widget's).

- `Write(Existing) ([]byte, error)`: the document with comments that explain it. Each card's key carries what Rackward
  found there as a comment. A widget never carries a key's value, only a comment listing the keys it holds. Each
  section is encoded on its own: going through a `yaml.Node` would drop the cards' and widgets' own comments.
  `Current(Existing) *Doc` is the same as data.
- `Read([]byte) (*Doc, error)`: at most 1 MiB. Strict: an unknown section or setting is a `Problem` with its line.
  It stops at the first problem. A page left out is nil (*left as it is*). Settings an entry leaves out take their
  defaults, and a page's left-out settings take `home.DefaultLook`'s.
- `Check(Doc, Existing, Target) *Plan` (changes nothing): every problem it can find, by line (widths, layouts,
  nesting, duplicate names/keys/ids, unknown card keys, icons, URLs, colours, widget kinds, a widget's or info item's
  kind changing, a new or changed widget's settings as the save checks them (issue 53), the info strip's size and settings), and each change in words. A plan with a problem has no
  changes. **Warnings** (by line) are what Apply skips and don't stop it (decision 0103): a `service:` or `source:` key
  no card has any more (a scan dropped it) skips that card and its widgets. An unknown `link:` key, a key listed twice
  and YAML that doesn't read stay problems. A document built in code (no lines, such as `Current` or Arrange Home's,
  decision 0106) checks the same: cards and groups count as listed by their presence, not their line. Meaning:
  - A section left out stays as it is.
  - A discovered card stays when left out. A link, or a card made for widgets (no address, kind `card`), left out
    is removed with its widgets (decision 0103); both are saved as the user's own (Manual). Bookmarks, info items
    and widgets left out are removed. An entry with no key or id is new.
  - A card's name and group are kept as stored when they equal what's shown now.
  - `keys:` replace a widget's keys. Keys left out are kept.
- `Apply(ctx, Plan, Target) Result`: the plan's steps in an order the store accepts: groups left out, groups taken out
  of a section, groups on the page, groups inside one, then the groups' order, cards, links, widgets, the cards'
  order, bookmarks and the info strip. One failure doesn't stop the rest; it is listed. `Result` repeats the plan's
  warnings: what was skipped.

Tests: `homeyaml_test.go` covers a round trip that changes nothing, problems by line, apply with a fake target (a
section, widths, a renamed card, a new link with a widget and a key, removals, the order), and a card that's gone
being skipped while the rest applies, and a card made for widgets (round trip, renamed, removed when left out).
