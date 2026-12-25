# 0129 — Remove a card Rackward found

Status: accepted
Date: 2026-12-24
Amends: 0024 (the start page), 0073 (live editing)

## Context
On Home only cards added by hand had *Remove*. A card Rackward found offered *Hidden* and *Reset card*, also when its app
was long gone. Getting rid of that one meant finding its service on the Services page.

## Decision
The card editor of every card has *Remove card*. What it does depends on the card, and the question before it says so:
- **Added by hand:** it goes, as before.
- **Found, and its app doesn't answer** (status down): the services folded into the card are removed with their checks and
  history, as on the Services page, and the card's widgets with them. If the app answers again, discovery finds it again.
- **Found, and it answers** (or is a source, paused or not known): removing the service would only bring it back at the next
  scan, so the card is hidden, on the layout being edited. The app stays checked, *Undo* and *Hidden* bring the card back.

*Reset card* stays beside it. `DELETE /api/services/{id}` also clears the service's card, its place on every layout, what its page
answered, its widgets and its icons, from wherever it is called: SQLite may give the number to another service.

## Consequences
- An app that is only off for a while can be removed by mistake: its history is lost and its card comes back plain. The question
  names what goes; *Hidden* is there for that case.
- A service from the config file can't be removed here: the message says to do it there.
- In Home as YAML a found card can still only be hidden.
