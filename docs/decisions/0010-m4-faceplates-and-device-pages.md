# 0010 — M4: faceplate resolution, overrides, and the device page
Status: accepted
Date: 2026-11-21
Settles: 0003 "Open" (`faceplates.online` defaults to **false**, accepted by the owner 2026-11-21)

## Context
M4 builds what decision 0003 designed: an embedded port catalog, hint files, vendor rules, model
matching, an optional online fetch, per-device overrides, and the device/switch page. Building it
settled details 0003 left open, and changed a few of its "Consequences".

## Decision

### Catalog (layer 1)
- `make catalog` (`internal/faceplate/catalog/gen`) pins `CATALOG_REF` in the Makefile
  (devicetype-library `87aa470…`, 2026-11-21). Output: `devicetypes.json.gz` (deterministic gzip,
  types sorted by slug; regenerating at the same commit gives identical bytes), `unifi-models.json`,
  `SOURCE`. All committed.
- Only types with at least one physical front-panel port are kept (**14,701** of 15,641). Interface
  **labels** are kept too (0003 didn't list them; UDM-SE's "Port 10 - SFP+ WAN 2" is useful). Size:
  **383 KB**, well under the 5 MB limit.
- Connector types map from NetBox interface types (`…-sfpp` → sfp+, `…base-t` → rj45, …). Virtual,
  LAG, wireless, telco and backplane interfaces are dropped.
- **UniFi codes**: the table keys are the catalog's own `unifi.network.model` (the controller's code),
  hyphen-free short names (`G7LT`, `USMINI`) and, for access points, `UAP`+sysid (`UAPA693`). A code
  that maps to two different SKUs is dropped, not guessed. 538 codes. All six 0003 test cases resolve.
- Ubiquiti's catalog also carries a port `diagram` for ~87 models. It's used to **verify** hint files
  (same as the NetBox photos), never shipped: its reuse terms are unstated (0003).

### No `device_type` table
0003 expected `device_type` + `device.device_type_id`. Instead, the model is **resolved at read time**
from the in-memory catalog (map lookups, microseconds). Nothing about it is stored except a user's
choice. That keeps discovery and the store free of catalog logic, and a catalog refresh takes effect
on restart without a migration. New tables (migration `00004`): `faceplate_override(device_id, model,
layout)` and `devicetype_cache(key, data, fetched_at)`.

### Hint-file semantics (made precise)
- A port's **position** is its running place across groups, left to right (1…N). A collector's
  `port_index` is that position.
- `start` is the **printed number** of a group's first port and the `{n}` in `name_pattern`. It
  defaults to the position. The CRS317's ETH/BOOT sets `start: 1` (RouterOS `ether1`, position 17).
- `order` defaults to `sequential` for one row and `odd-top` for more (the vendors' convention).
  `cluster` is ports per visual block: `cluster: 8` on a 2-row group is 4 columns.
- Live ports are placed **by name first** (the group's `name_pattern_<os>`/`name_pattern`, the
  catalog's port name, or an interface alias), **then by `port_index`**. Each live port is used once.
  Whatever is left over goes in the "extra" row, so nothing live is hidden. Names win because
  RouterOS's `port_index` is a natural sort (`ether1` first), not the panel position.
- `_rules.yaml`: `vendor`, `model_pattern` (regex on the catalog part number or model), `copper` and
  `cages` block layouts, `verified_on` (≥ 2 models, enforced when parsing). A rule lays out runs of
  same-connector catalog ports. Two rules ship (UniFi Pro Max 16/24 and 48, verified on 5 photos).

### Lab hint files (all verified 2026-11-21)
UDM-SE (NetBox photo + Ubiquiti diagram), USW-Lite-16-PoE and USW-Flex-Mini (**Ubiquiti's product
images** from its public catalog, because NetBox has no front image for them), plus the existing
CRS317 and Pro Max 24 PoE. A test checks that every hint's port count equals its catalog entry.

### Resolution and overrides
- Order as 0003: override > `<data>/faceplates` (or `faceplates.dir`) > embedded hint > catalog +
  rule > catalog + generic > the collector's own ports + generic. Everything but an override or a hint
  is marked **approximate**.
- An override has two independent parts: a chosen catalog **model** (by slug, "choose model") and/or a
  whole **layout** (hint-file form). Both are saved through `PUT /api/devices/{id}` with
  `{"faceplate": {...}}`. `{"faceplate": null}` removes them. In M4 that is the only editable field.
  Other keys are refused (manual devices and locked fields are M8).
- Local hint files and the catalog overlay are loaded at startup. Restart to pick up changes.

### Online (layer 3, opt-in, default **off**)
- Device types: GitHub's tree API lists the library once a day, then the one matching file is
  fetched from `raw.githubusercontent.com`. UniFi codes: the public catalog, at most daily, reduced
  to the derived table. Results, including "not found", are cached in `devicetype_cache` for 24 h.
  After a failed fetch it backs off for an hour. Only vendor and model names are sent. Every fetch is
  logged. Each request has a 15 s deadline.
- Only the device **ports page** (and saving an override) may fetch. The map, the device list and
  the models list never do, so a page load can't fan out into dozens of requests.
- `rackward catalog update [-ref]` runs the same generator into `<data>/catalog/` as an overlay (later
  slugs win). It needs `git` (sparse, shallow, `device-types/` only). `rackward catalog info` shows
  what's in use.

### UI
- Hash routes: `#/` map, `#/device/<id>[/<port>]` device page, `#/models`. No router dependency.
- Device page = plan screens 2 + 3: faceplate (click a port → what's on it, including bond-level links
  shown on each member port), a port table (state, speed, PoE, VLANs, DOM, connected device), guests,
  addresses, recent changes. It refetches on every SSE message, like the map.
- 0003 put unmatched models "on the Collectors page". There's no Collectors page yet, so the
  **Models** page lists every infrastructure device with its match and layout source, unmatched first,
  each with "choose model". Devices that report no ports (cameras) aren't counted as unmatched.
- Layout editor (groups: type, count, rows, order, first #, block, label) with a client-side preview
  that mirrors the server's placement. "Export" downloads the current layout as a hint file. It never
  contains device names, since it's meant for a public PR.
- Map nodes show the resolved product name (`model_name`), e.g. "Switch Pro Max 24 PoE" for `USPM24P`.

### Deferred
- Plan §11 "faceplate nodes" on the map: nodes stay cards. Full faceplates are on the device page.
- Servers' chassis + drive bays (plan §9): servers show their NICs with the generic layout. Disks
  arrive with health in M7.

### Checking Done-when
`internal/gate/ports_test.go` grades what the API serves for faceplates against the M1 answer key.
Every switch/router must use a real layout (not a generic guess), with every live port placed, none
extra, and the layout's port count equal to the device's. Each port must sit under its own printed
number, and the model must be the one the key names. Each verified cable must show on the switch port
it's plugged into. `TestFixturePorts` runs it in CI, and `make ports-check` against a running server.

## Consequences
- A catalog refresh is a deliberate commit (`CATALOG_REF` + `make catalog`), at least once per release.
- `catalog update` requires git on the host. Without it, the embedded catalog (and the optional online
  fetch) still work.
- Hint semantics are now strict enough that an exported override round-trips through `ParseLayout`
  (tested).
