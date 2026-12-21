# 0103 — Home as YAML: a card that's gone is skipped; cards made for widgets follow the link rules

Status: accepted
Date: 2026-12-20
Amends: 0082 (Home as YAML)

## Context
Home as YAML (decision 0082) reads the whole document first and changes nothing while it has a problem. A card's `key:` that
no card has was such a problem. But a scan can stop finding a service or a source between downloading the document and
applying it (a container restarted, a source was removed), so a document that was right when it was written could no longer
be applied at all, and the reason was a card the user can't bring back by editing the file.

## Decision
- A plan has **warnings** next to its problems, each with its line. A warning says what Apply skips; it doesn't stop Apply.
  `Result` carries the plan's warnings, so the editor can list what was skipped after Apply.
- An unknown `service:` or `source:` key (a card Rackward found) is a warning: that card and its widgets are skipped, and
  everything else applies. A card Rackward found that the document leaves out stays anyway, so skipping it loses nothing.
- These stay problems: an unknown `link:` key (a link is the user's own: one that's gone is a typo or a stale file), any
  other unknown key, a key listed twice, and YAML that doesn't read.
- The editor shows warnings under the problems, each linking to its line. They don't disable *Apply*.

### Cards made for widgets are the user's own, like links
A card with widgets and no address (a clock, a note, a calendar; kind `card`, decision 0101) is stored as a link
(`link:<n>`, Manual). The planner only treated kind `link` as the user's own, so:
- such a card left out of the document stayed, while a link left out was removed;
- any change to one (a new name, a group) was saved as a card Rackward found, which the store refuses for a `link:` key, so
  Apply listed it as failed.

Now both kinds are the user's own (`userMade`): saved as Manual, removed when left out (through the same `RemoveLink`,
which also removes its widgets and their info items), listed as "Card *name*: removed (left out)", and checked for a
name. Cards Rackward found still stay when left out. The YAML header says so.

### The "same height" setting, said as it is
`equal_heights` sets `grid-auto-rows: 1fr`, which makes **every row of a group** as tall as its tallest card; cards in one
row already line up without it. Its behavior stays (existing pages look the same); its label becomes *All rows in a group
match its tallest card*, with a line saying cards in a row line up anyway and that it can leave empty space. The YAML
key keeps its name, so existing documents still read; the page help in the YAML header says what it does.

## Consequences
- A document downloaded a while ago still applies after a scan changes what Rackward finds.
- A typo in a `service:` key no longer stops Apply; it is listed as skipped instead, with its line.
- A document that leaves out a clock or note card now removes it, with its widget. Since the widget's settings
  are in the document, a user who removes one by mistake can add it back from there.
- The Homepage import's *Hide the others* still skips links but hides cards made for widgets; left as it is.
