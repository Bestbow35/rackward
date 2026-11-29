# internal/showcase — M25 (decision 0041)
Pictures of the lab to show off, drawn as SVG on the server, and the public share page. Pure: no store, no network.

- Inputs are its own small types (`Device`, `Link`, `Map`, `Rack`, `RackItem`, `Stats`): only what they carry can reach
  an image. Device IDs are for joining and are never drawn (they can hold MACs or serials); no port labels, no notes.
- `Scrubber` (`NewScrubber(on, hideNames, devices)`): devices become `<kind>-NN` numbered by map position (never a name a
  device really has), or no name; racks `Rack N`; unlinked rack items their kind; IPv4 addresses a fake `10.x.y` /24 per
  real /24, host octet kept, in no real /24; IPv6 is never drawn scrubbed. Off = real values (downloads only).
- `MapSVG`, `RackSVG`, `CardSVG`: presentation attributes only (no `style=`), system fonts, light or dark, a size so the
  browser can rasterize them to PNG. Bond members / parallel cables between two devices are one line ("×2 20G").
- `Guard` (`NewGuard(secrets, Allowed(devices), scrubber.FakeIPs())`): `Check` lists every known name, hostname, domain
  (and its registrable part), serial, MAC (any spelling), real IP, any MAC-shaped string and any IPv4 the scrubber didn't
  hand out, in the raw and entity-decoded text, case-insensitive, names also hex-encoded; short names as whole words.
  Product words (vendors, models, kinds, rack item kinds), already-generic names (`server-01`) and the pictures'
  own words (`rackward`, `uptime`, their markup) aren't secrets; a name that is only part of such a word is found
  as a whole word.
- `Page` + `PageCSP`: the share page (inline SVGs, a download link each, no script; its one style allowed by hash).
