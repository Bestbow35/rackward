# 0075 — Changes save by themselves across the app; drafts for what isn't saved yet
Status: accepted
Date: 2026-12-10
Amends: 0073 (Home's live editing)

## Context
Decision 0073 made Home's editor save existing things by itself. Anything new still needed its button: Add widget,
Add the link, Add the bookmark. While setting up their Home, the owner found that a widget or link typed in and then
clicked away from was lost and had to be set up again. They asked for autosave across the whole app, so that a change
is kept without clicking Done or Add widget.

## Decision
- **Shared tools** in `web/src/autosave.tsx`:
  - `useAutosave` (moved from `HomeDrawer.tsx`, which re-exports it): saves a moment after the last change; saves never
    overlap. It now also saves when the tab is hidden or the page unloads, not only when the editor closes. A negative
    delay saves only at those moments.
  - `useSavedValue(value, save, {delay, valid, enabled})`: saves a form's value whenever it changes and passes `valid`.
    The value the form opens with counts as saved.
  - `useDraft(key, value, restore)`: keeps a form's contents in this browser's localStorage
    (`rackward.draft.<key>`, removed after 14 days). It puts them back, with a "Start over" note, the next time the
    form opens. Passwords, keys and other secrets are never part of a draft.
- **Home: new things add themselves.**
  - A new widget is added once it can be read, when a typed field is finished, or when the drawer closes.
  - A new link or bookmark is added once it has a name and a valid address.
  - From then on, each is edited like any existing one.
  - Until it can be added, what was typed stays as a draft.
  - Cancel became **Discard**, which also forgets the draft.
  - A typed new group or tab name is kept on click-away.
  - Changes still waiting are saved when Home is left or the tab is hidden.
- **Other pages: editing something that exists saves by itself**, and Save became Done:
  - a service's check;
  - a device's faceplate layout;
  - a manual device;
  - an asset (a new one is added once it has a name), and the asset settings;
  - a floor's settings, a room's name, a placed item's label;
  - a rack and a mounted item;
  - Power's price, rated power and the outlets a meter feeds;
  - Media's library settings;
  - where a device's credentials are kept;
  - an alert rule being edited.
- **Saved when left, not after each pause, where each save is a separate record:**
  - A note saves when Done is clicked, when another page opens, or when the tab is hidden. Every note save is a version,
    and a version every few seconds would bury the history. Meanwhile, what was written is kept as a draft.
  - A rack cable is saved when its panel is left: moving one end is one change.
  - A wall jack's wiring is saved when focus leaves its form, never while a port name is half typed.
- **Still made with a button, with drafts:**
  - A new rack, manual device, manual cable, floor or alert rule. The draft keeps what was typed until it is added
    or discarded. Making these by accident would be worse than one click.
  - A source. Its form holds credentials and is tested before it's saved. Its draft keeps only the fields that aren't
    secret.
- **Stay explicit on purpose:**
  - sign-in, the first account, password and recovery codes, API tokens;
  - action confirmations, alert-target credentials, and the media apps' keys.

## Consequences
- An unfinished form never loses what was typed, and finished edits never need a Save.
- Each form shows "Saving…", "Saved" or the error from the server, and says what it waits for when it can't save yet.
- A new widget, link, bookmark or asset can be made just by closing its form. **Discard** is how not to keep one: for
  an asset already added, it removes it.
- Drafts live only in the browser where they were typed. They are not shared between devices or users.
- No server or API change. Tests: `web/src/autosave.test.ts` covers the draft store (storing, expiry, unreadable
  entries, a full storage). The flows were checked in headless Chromium on the demo:
  - a link added by Escape, and after a pause, then renamed;
  - a draft put back, then discarded;
  - a widget added when its drawer closed;
  - a note saved by opening another page;
  - a check's interval saved after a pause;
  - an asset added by clicking outside it.
