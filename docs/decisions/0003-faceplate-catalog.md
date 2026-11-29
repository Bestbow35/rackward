# 0003 — Faceplate catalog: embedded library + optional on-demand fetch
Status: accepted — built in M4; details and deviations in 0010
Date: 2026-11-21

## Context
Rackward must draw a faceplate for any device a user owns, not just the lab's
models. Two different facts are needed per model:

1. **Which ports exist** (names, types, PoE, U height).
2. **Where they sit** on the front panel (rows, order, clusters).

The NetBox `devicetype-library` (GitHub, **CC0**) covers (1) well. Measured 2026-11-21:
15,641 device types, 474 vendors, 15.8 MB raw YAML (e.g. Ubiquiti 210, MikroTik 118,
HPE 535, Cisco 1,076). It does **not** cover (2): it only has front/rear photos
(3,051 images, 1.08 GB, vendor renders, unclear copyright).

Checking the lab switches against those photos showed the plan's generic guess
(2 rows if > 12 ports) is wrong for both — layout data really matters.

## Decision

### Layer 1 — Port catalog (embedded, complete, offline)
- `make catalog` runs a generator (`internal/faceplate/catalog/gen`) that does a
  sparse, shallow clone of `devicetype-library` at a **pinned commit**
  (`device-types/` only, no images), keeps only the fields we use, and writes
  `internal/faceplate/catalog/devicetypes.json.gz` plus `SOURCE` (commit SHA, date).
- Kept fields: manufacturer, model, part_number, slug, u_height, interfaces
  (name, type, poe_mode, poe_type, mgmt_only), front_image/rear_image flags.
- The generated file **is committed** (vendored), so `make build` works offline and
  is reproducible. Expected size ~1–2 MB gzipped — measure when generated; if it
  exceeds 5 MB, keep only vendors with network gear + servers.
- Embedded with `go:embed`, loaded lazily into an in-memory index on first use.
- Refreshed deliberately (`make catalog`, new pinned SHA) — at least once per release.

### Layer 2 — Layout catalog (embedded, grows over time)
- `faceplates/<vendor>/<model>.yaml` hint files (exact, verified layouts).
- `faceplates/_rules.yaml` — per-vendor/model-pattern layout heuristics for models
  with no hint file (e.g. "UniFi Pro / Pro Max / Enterprise: one row, sequential,
  clusters of 8"). Each rule must be verified against at least two models' photos.
  Faceplates drawn from a rule are marked **approximate** in the UI.

### Layer 3 — Pull as needed (optional, OFF by default)
- `faceplates.online: false` in config. When enabled and a model is not in the
  embedded catalog (released after our pinned commit), fetch that one file from
  `raw.githubusercontent.com/netbox-community/devicetype-library/<ref>/device-types/...`,
  locate it via the repo tree index (fetched at most once a day), cache it in SQLite
  (`devicetype_cache`), never re-fetch on every cycle.
- `rackward catalog update` CLI: download the whole latest library into the data dir
  as an overlay over the embedded one (same generator code path).
- Only the vendor/model name leaves the network — never IPs, serials, hostnames.
  Each fetch is logged. Timeout + failure is non-fatal (falls back to Layer 1/2).

### Model matching
Collector model strings don't equal library names (UniFi reports internal codes;
MikroTik reports `CRS317-1G-16S+` while the library slug ends `-plus-rm`).
1. Normalize: lowercase, strip space/`-`/`_`, `+` → `plus`, drop trailing `rm`.
2. Match against part_number, then model, then slug, within the vendor.
3. `faceplates/aliases.yaml`: per-vendor map of API model codes → part numbers
   (seed the UniFi map from a public source such as `unpoller/unifi`'s model table —
   check its license before copying).
4. Unmatched models are listed on the Collectors page with "choose model";
   the choice is saved as a per-device override and offered for export.

### Vendor model-code catalogs (UniFi) — added 2026-11-21
UniFi's API reports internal codes, never product names — in `stat/device` **and** the v2
device list (e.g. `.model` `UAPA693`, `.shortname` `G7LT`). The UniFi web UI resolves them
from Ubiquiti's **public device catalog** `https://static.ui.com/fingerprint/ui/public.json`
(checked 2026-11-21: 701 devices, ~830 KB). Each entry has `sku`, `product.name`, `sysid`
and `shortnames[]`; the API's model code is `UAP`/… + `sysid`, or one of the `shortnames`.

- `make catalog` also derives a small **code → SKU + product name** table from it (the SKU
  equals the NetBox `part_number`). Ship only that derived table, never the raw file (its
  reuse terms are unstated). Record the catalog's `version` hash in `SOURCE`.
- With `faceplates.online: true`, unknown codes trigger a fetch of the public catalog
  (cached, at most daily) — same rules as Layer 3.
- Chain: UniFi `.model` → catalog (shortnames / sysid) → SKU → NetBox device type → ports.
- `faceplates/aliases.yaml` stays for manual overrides only.
- Test cases (verified against a live UniFi Network + the catalog, 2026-11-21):
  `USPM24P`→USW-Pro-Max-24-PoE · `USL16LP`→USW-Lite-16-PoE · `USMINI`→USW-Flex-Mini ·
  `U6ENT`→U6-Enterprise · `UDMPROSE`→UDM-SE · `UAPA693` (shortname `G7LT`)→U7-Lite.
  Note the NetBox library files the UDM-SE as `UniFi-Dream-Machine-Pro-Special-Edition`.

### Resolution order for a device's faceplate
1. User override (DB, set in UI)
2. Local hint file in the data dir (`<data>/faceplates/…`) — add models without rebuilding
3. Embedded hint file (`faceplates/`)
4. Catalog ports + vendor layout rule → *approximate*
5. Collector's own port list + generic layout → *approximate*

The **collector is always truth for which ports exist and their state**. Catalog/hints
only supply type and position. Ports seen live but missing from the catalog are
drawn in an "extra" row so nothing is hidden.

### Contribution loop
UI "Export faceplate" turns an override into a hint-file YAML ready for a PR, so the
layout catalog grows with the community (same path as new collectors).

## Consequences
- New package `internal/faceplate` (resolve + match), plus `catalog/` (embedded data + generator).
- New tables: `device_type`, `faceplate_override`, `devicetype_cache`; `device.device_type_id`.
- Repo carries a ~1–2 MB generated file; diffs on refresh are noisy but rare.
- Credit NetBox devicetype-library (CC0) in README — not required, but good manners.

## Open
- [x] `faceplates.online` defaults to **false** — accepted by the owner 2026-11-21 (a homelab tool
      shouldn't make internet calls unless asked).
