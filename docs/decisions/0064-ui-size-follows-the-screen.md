# 0064 — The UI size follows the screen
Status: accepted
Date: 2026-12-06

## Context
Every length in `styles.css` is in px, and pages were capped at 1440 px wide. That suits a phone and a 1080p screen.
On a 1440p screen the page sat in a narrow middle column. On a 4K screen without OS display scaling the browser gets
3840 CSS px, so 14 px text is tiny and the page fills a third of the width. (A 4K screen at 150 % OS scaling gives the
browser 2560 px, the same as 1440p, and needs no more than that.)

Neither of the usual fixes works here:
- **CSS `zoom` on the page** breaks every piece of code that turns pointer coordinates into positions. Tried at 1.5×: a
  map node dragged 300 px moved 402 px, and a menu opened about 1000 px away from its button.
- **Converting the stylesheet to `rem`** would scale the map nodes, rack faces and floor plans too. Their positions
  come from JS constants (`NODE_W`, `U_PX`, the floor plan's px per metre), so they would no longer line up.

## Decision
- **One factor, `--px`.** At build time a small PostCSS step (`web/src/pxscale.ts`, run by Vite, no new dependency)
  rewrites every length over 1 px as `calc(N * var(--px))`. The source stays in plain px. `--px` is `1px` by
  default, which gives exactly the old sizes, so phones and 1080p look exactly as before.
- **Auto draws any screen about as a 1440p one** (`src/uiSize.ts`): factor = the smaller of `screen width ÷ 2560`
  and `screen height ÷ 1440` (long and short side, so a screen on its side counts the same), never below 1, rounded to
  eighths. It's set on the root as an inline `--px`. It reads the **screen** in CSS px, so the OS's display scaling is
  already counted, and not the window: a first try with viewport media queries changed size whenever the developer
  tools opened or the window was made shorter. Examples: phone, 1080p, 1440p, 3440 × 1440 ultrawide → 1;
  4K at 125 % OS scaling (3072 × 1728) → 1.25; 4K unscaled → 1.5; 5K unscaled → 2. A window moved to another screen
  gets a resize event, and Auto follows it.
- **Settings → Appearance → UI size**: Auto, 100–200 %. Kept in this browser (`rackward.size`), like the theme,
  because each screen is different.
- **Drawings keep their own units.** `.react-flow__viewport`, `.rk`, `.rk-racks`, `.rk-canvas` and `.fl-canvas`
  set `--px: 1px`. The map and floor plans already fit themselves to the space. Arrange-mode racks are scaled as a
  whole with a transform by the same factor (`useFitWidth`, which already shrank them on phones, and the cable
  overlay already reads that transform). The JS that reserves room for scaled panels uses `uiScale()`: the map's fit
  padding, and the cabling dock beside the racks.
- **Wider pages on 1440p and up:** `.page-body` is up to 1800 px (× the factor) from a 2200 px viewport.

## Consequences
- Lengths in inline `style={{…}}` and SVG coordinates don't scale. That's right for drawings. A new non-drawing
  element that needs a size should get it from CSS.
- Media query breakpoints stay in CSS px (custom properties can't be used there).
- 1 px borders stay 1 px at every size.
