# internal/icons

The app icons bundled into the binary (M32, decision 0065).

- Source: [homarr-labs/dashboard-icons](https://github.com/homarr-labs/dashboard-icons), Apache-2.0,
  pinned at `ICONS_REF` (Makefile, `docs/dependencies.md`). Its licence is in `THIRD_PARTY.md`.
- `make icons` (tools/icons) writes `bundled/`: one icon per app that `internal/home` recognises, the
  name mapped by `Names` where the two differ, and the few in `Extra` for custom media apps (decision 0138) and in `Cluster` for what runs in a Kubernetes cluster (0143). Only those: never the whole set. The output is committed.
- Each app has `<app>.svg|png` (for light backgrounds) and, when the set has one, `<app>.ondark.svg|png`
  (its `-light` variant, for dark backgrounds; the brighter one when the set has them the wrong way round, as for Portainer).
  `index.json` lists them with their aliases for the picker.
- An SVG over `MaxSVG` (256 KiB) or one `CheckSVG` refuses is bundled as the PNG instead.
  `CheckSVG` refuses scripts, event handlers, foreignObject, references outside the file, DTDs and
  entities; a test walks the whole set, and uploads are checked by the same function.
- Served by the API with `Content-Security-Policy: default-src 'none'; sandbox`. Never fetched from a CDN.
- `TestAppsWithoutIcon` lists the recognised apps the set has no icon for: update it when apps change.
