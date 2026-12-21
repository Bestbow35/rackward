# internal/homearrange — "Arrange Home for me" (decision 0106)

Pure and deterministic: `Arrange(Existing, []Suggestion) Proposal` turns Home as it is into a Home as YAML document
(`homeyaml.Doc`) with a better layout, and says why it hides and adds what it does (`Proposal.Reasons`). The API checks
the document with `homeyaml.Check`, so the user sees the same list of changes as for any YAML document, and applies it
with `homeyaml.Apply` after saving a version (`internal/store`, decision 0105): Undo, or Versions, puts Home back.

What it changes:
- **Group widths, layouts and columns.** A group of four card columns or more, or a section, takes the whole row with
  as many columns as fit (a fixed number suits one screen width only), or 4 when it has a wide card: an odd number of
  columns (5 at 1920 px on a real Home) leaves a hole after two wide cards, an even one never does. Up to four smaller groups share a row of twelfths
  by their size (the split from 1/4 1/3 1/2 2/3 3/4 closest to each one's share of the cards); a group whose cards each
  get a quarter of the row lays them side by side, else stacked. A tab starts a new row.
- **Card order.** Cards with widgets first, wide ones before the others, so a row never ends in a hole; the rest keep
  their order.
- **Wide cards.** A widget with four figures or more (its chosen fields, else its kind's defaults) makes its card two
  columns wide, unless the user set a width. A card one column wide holds three figures in a row.
- **Likely duplicates hidden**, each with its reason: a port Rackward found without recognising its app, on a device
  with a recognised app. Never a recognised app, a link, a card made for widgets, a pinned card, a card with widgets,
  or one the user chose to show.
- **Suggested widgets**: the page's `allSuggested()` (web/src/HomeWidgets.tsx), only those that borrow a source's or
  media app's login (`Suggestion.Borrow`), on shown cards without a widget.

What it never changes: names, icons, colours, descriptions, addresses, which group a card is in, the groups' order,
bookmarks, the info strip and the page settings (the document leaves `page` and `info` out).

Tests: `arrange_test.go` (a table of Homes and the layouts and reasons they give, each checked by `homeyaml.Check`, and
what the user set staying as it is).
