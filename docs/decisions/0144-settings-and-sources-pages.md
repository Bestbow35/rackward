# 0144: Settings and Sources use the screen

**Status:** accepted, 2026-12-26 (owner)

## Context
Settings was one narrow column, about 3,600 px tall on a large screen, with the look at the bottom. In the API section the list of tokens was
drawn over the text below it: since the Media page's tracks (0102) both used the class names `.tk-list` and `.tk-more`. Sources was a table
and 31 paragraphs.

## Decision
- **Appearance is in Settings' top corner**: light or dark, and the size. Still kept per browser.
- Pages on the left with a switch each; account, Home and the exports on the right; API tokens below at full width. One column on narrow screens.
- **The API section's classes start with `tok-`.** Making a token comes first and always shows; without a login it is greyed out and says why.
  How to use a token is one tab per program, closed until one is picked.
- **Sources are cards**: logo, name, state, address, what the last read found. Those that don't answer come first, the ones turned off last.
- The picker shows a kind's `Short` line (`guides.go`, up to 60 characters, required by `TestEveryKindHasAGuide`); `Adds` says it in full beside the form.
  While a form is open the picker is hidden.
- Logos are bundled icons (`sourceLogos` in `internal/api/sources.go`, `icons.Sources`). A kind that is no single product gets a drawn icon.

## Consequences
A new source kind needs a `Short` line, and a logo or a place on the list in `TestSourceLogos`.
