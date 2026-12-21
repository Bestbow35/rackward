# 0108 — Built-in wallpapers

Status: accepted
Date: 2026-12-20
Builds on: 0072 (Home's page settings, an uploaded background), 0074 (the background behind the whole app)

## Context
A background behind frosted cards makes Home look finished, but today it needs an image of one's own, uploaded by
hand. Home as YAML can't choose one, since a document never carries image data.

## Decision
- **Six original wallpapers**, all CSS gradients (no image files, nothing added to the binary but a few lines of CSS):
  aurora, dusk, slate, meadow, ember and tide. Each has a light and a dark variant that follows the theme, kept low in
  contrast so frosted cards and their text stay readable.
- **A page setting**, `home.Look.Wallpaper` (`wallpaper` in the API, **`background` in YAML**): one of
  `home.Wallpapers`, or `""`. `""` is today's behaviour: the uploaded image, if any. An existing Home has `""` and looks
  the same. A wallpaper is drawn in place of an uploaded image, which stays stored: *Page settings → Background*
  offers None (or *Your image* when one is uploaded) and the six swatches. The filters (opacity, blur, brightness,
  saturation), where it shows (every page or Home only) and the sidebar's opacity apply to wallpapers too.
- **Names only.** `Clean` refuses any other value, so a document can't carry an image, a URL or CSS:
  `background: data:…` or `background: https://…` is a problem that lists the names. The browser draws only a known
  name (`var(--wp-<name>)`).
- **Homepage export** leaves the wallpaper out: Homepage takes an image. Import is unchanged.
- The wallpaper is a page setting, so Home's versions (decision 0105) keep it.

## Consequences
- A good-looking Home in one click, and from YAML, without uploading anything.
- A seventh wallpaper is one name in `home.Wallpapers`, its light and dark gradients in `styles.css`, and the same name
  in `WALLPAPERS` (web/src/api.ts).
