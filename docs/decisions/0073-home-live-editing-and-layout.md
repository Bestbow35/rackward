# 0073 — Home edits live: drag and drop, a drawer that saves by itself, card widths and sizes
Status: accepted
Date: 2026-12-09
Amends: 0024 (the start page's edit mode), 0065 and 0072 (Home's editors)

## Context
Home's edit mode (M10, M32–M36) put an editor form inside each card, group and info item. Each form had a Save,
Cancel or Done button, and a change only showed on the page after that click. Page settings and the background
image worked the same way: Save, then look. Cards moved with arrow buttons, so arranging a page took many clicks.
No card could be wider than one column. The owner asked for every change to show as it is made, without Save
buttons, and for apps to be dragged and the layout to be arranged freely, without losing anything that was
possible before.

## Decision
- **Edit mode shows the page as it is.** Cards, groups, bookmarks and the info strip are drawn as in view mode. A
  small toolbar on each card (move, pin, hide, edit) appears on hover or focus, and always on a touch screen. Clicking
  anything opens its editor.
- **One drawer edits everything** (`HomeDrawer.tsx`). It is fixed on the right and becomes a sheet from the bottom on
  a phone. Every field shows on the page while it is typed. It saves by itself after a short pause (`useAutosave`):
  - saves never overlap;
  - what is left unsaved is saved when the drawer closes;
  - its header says *Saving…*, *Saved* or the error.

  Page settings keep *Undo my changes*, back to the look as it was when the drawer opened. Removing something still
  asks first.
- **Widgets show on the card while they are set up.** The editor reads the app when it opens and again on *Read
  again*. The value it reads is drawn on the card itself (`previewOf`) as well as in the drawer. Choices that change only
  how the widget looks save after a pause. Addresses and keys are saved and read again only on blur or Enter, so a
  half-typed key never reaches the app. A new widget still needs *Add widget*, because until then there is nothing to
  keep.
- **Background image:** dropping or choosing a file shows it at once, as a `data:` URL. The page's CSP allows
  `data:` images and not `blob:`, and the CSP is not widened for this. The filters apply live while their sliders move;
  a double-click resets one.
- **Drag and drop** (`homeDrag.ts`, pointer events, no dependency). It drags:
  - cards within and between groups, into Favorites (pins) and into Hidden (hides);
  - groups;
  - bookmarks, within and between groups;
  - info strip items.

  It works the same way for every input:
  - A mouse drags after a few pixels.
  - A touch drags after a 320 ms hold, so scrolling is not taken over; the grip on each item drags at once.
  - The page scrolls by itself near the edges of the pane that scrolls.
  - Escape cancels.
  - The arrow keys on a grip move an item one place.

  Every move saves at once and shows a note with *Undo*. Changes made while a save is under way are applied again
  when the page reloads (`withPending`), so a live update from the stream never throws a move away.
- **Card width:** a card can span 1–4 columns. Its bottom-right corner drags to the width, and the drawer has the same
  choice. It is stored in the new `home_tile.span` column (migration `00046`; 0 or 1 = one column, refused above 4),
  `PUT /api/home/tiles/{key}` `span` (omitted = kept), `POST /api/home/links` `span`, and the tile DTO's `span`. A
  narrow grid clamps it to the columns there are. A widget's own `span` (M33) still wins when it sets one.
- **Card size:** `Look.card_size` is `""` (normal), `sm` or `lg`, for the whole page.
- **Groups** are renamed, laid out and put on a tab from a settings panel that opens under their heading. *Add → A
  group* makes an empty group that you drag cards into.

## Consequences
- The forms inside cards and the arrow-button moves are gone; everything they did is in the drawer or done by drag.
- A typo that makes a value invalid (an empty name, a bad URL) is not saved. The field says why, and the last valid
  value stays.
- The drawer saves as you go, so there is no Cancel. Undo notes, *Undo my changes* for page settings, and *Reset card*
  take its place.
- Dragging on real touch devices (iOS Safari and Android Chrome) can only be checked by hand:
  `lab/pending-live-checks.md`.
