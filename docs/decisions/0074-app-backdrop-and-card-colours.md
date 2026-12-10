# 0074 — Home's background behind the whole app, card colours, full addresses
Status: accepted
Date: 2026-12-10
Amends: 0072 (Home's background image), 0073 (Home's live editing)

## Context
Decision 0072 drew Home's background image in a fixed layer inside Home's page. That layer was positioned and
the sidebar was not, so the image was painted over the sidebar. At full opacity the sidebar disappeared. The owner
asked for:
- the image to sit behind the whole app, with every page still readable;
- a sidebar the image shows through, which they liked when the opacity was low;
- a card's address shown in full whatever the card's size;
- a background for every card, to make the page more customizable.

## Decision
- **The app frame draws the image.** `Shell.tsx` puts `.app-bg` first inside `.shell`, which isolates its stacking
  context with `z-index: -1`. The image is therefore behind the sidebar and every page and never above them. On load,
  the frame reads `GET /api/home/backdrop`, which returns only the image's address and Home's look. Home then reports
  what it shows, drafts included (`backdrop.tsx`, `useReportBackdrop`). An unsaved change, such as a dropped image
  or a slider being dragged, shows on the sidebar at once.
- **New page settings** (`Look`; older settings read as the defaults):
  - `bg_scope`: `""`, every page (the default), or `home`, Home only.
  - `side_opacity` (0–100 %, default 55): how much of the sidebar's own colour covers the image.
  - `card_color`: `""`, the theme's, or `#rrggbb`. It applies to cards, bookmarks and the info strip's boxes.
  - `card_opacity` (10–100 %, default 100).

  With a card colour, the text on cards turns black or white, whichever has more contrast (`inkOn`).
- **Readability over the image:**
  - Text placed straight on it gets a soft halo in the page's own background colour. Text on cards, panels and
    controls does not.
  - The sidebar's muted text is lighter, with a small shadow.
  - On a phone the sidebar slides over the page, not over the image, so there it stays nearly solid and blurs the page
    under it.
  - The map's canvas lets some of the image through (62 % of the page colour) and keeps its drawing.
- **A card's own colour** (migration `00047`: `home_tile.color` `""` or `#rrggbb`, and `color_style`):
  - a tint, `""`;
  - a gradient that fades into the card;
  - solid, where the text turns black or white.

  It is set in the card's drawer with preset swatches or any colour from the picker, and shows as it is picked.
  `PUT /api/home/tiles/{key}` and `POST /api/home/links` take `color` and `color_style`; when absent they are kept.
  With no colour, there is no style.
- **The address is never cut short.** The card's name shares its row with the latency and status. The lines below the
  name use the card's full width:
  - the description, or else the device's name when it differs from the card's;
  - the address on a line of its own, in monospace, wrapping instead of ending in "…";
  - the guest line, which wraps too.

  A description no longer hides the address.

## Consequences
- The background is still Home's setting, stored in Home's look and set from Home's page settings. Other pages only
  draw it.
- A second browser picks up a new image or look when it next loads a page. Home itself updates live, as before.
- Very bright images on the dark theme rely on the halo and the Brightness slider. The settings say so through the
  sliders' live preview rather than refusing a choice.
- Frosted cards (`card_blur`) keep their 72 % panel only when no card colour or opacity is set. Otherwise the card
  opacity decides.
