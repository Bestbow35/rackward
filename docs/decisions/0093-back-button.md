# 0093 — The browser's back button returns to what was open before

Status: accepted
Date: 2026-12-20

## Context
Tabs and opened rows replaced the current history entry, or had no address at all. "Back" from Media's
*Library & storage* left Media altogether.

## Decision
One rule for the whole UI, in `web/src/route.ts`:

- **Opening adds a step**: a page, a tab, a row, a port, a form, a side panel. `navigate(route)`.
- **Filters and typing don't**: `navigate(route, true)` replaces the step. So do addresses that correct themselves.
- **Closing goes back** when the step before is what closing shows (`closeTo(route)`); otherwise it replaces the step.
  Closing never adds a step, so "back" doesn't reopen what was just closed.
- A view without an address (the map's device panel, the rack mode, Home's tabs, an app's details on Media) keeps its
  value in the history entry: `useViewState(name, first)`.

Small choices inside a page (All / Problems, a time range, a form's fields) stay ordinary state: they are filters.

## Consequences
- A new page uses these three and nothing else; no direct `history` or `location.hash` writes for views.
- Labels, Showcase and Media's setup now keep their tab in the address, so a reload or a shared link keeps it too.
