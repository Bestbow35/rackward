# internal/exposure — M17 (decision 0032)
What the internet can reach, and how worrying each thing is. Pure; depends on `model` only (diff and the API use it).

- `Collect(routers, routes, owner, entrances)` → `[]Item`: enabled port forwards, UPnP mappings, enabled VPN servers, a tunnel's
  names and ports (Cloudflare, Pangolin), and a reverse proxy's names when a TCP forward reaches the proxy's device on 443 (HTTPS names) / 80.
  `Item.Key` is stable across cycles (`<kind>|<source>|…`); `owner(ip)` is the device with an address;
  `entrances(source)` are more addresses a source's names are answered at (a cluster's, decision 0143).
- `Grade(Facts)` → `danger | warning | ok` + reasons, worst first: risky ports (`riskyPorts`), admin apps
  (`adminApps`), apps without a login (`noLogin`), plain HTTP, no login seen, nothing known answering, unknown target,
  UPnP; what the proxy asks for first (`Login`, decision 0158: a sign-in makes any app ok, an admin app a warning); ok for HTTPS / tunnels to an app with its own login or a 401/403 page, and VPN servers. No version grading
  until M19.
- `Accepted` (decision 0141): the user's word that an item is meant to be there; `Covers` says whether it still holds (same `Target`, graded no worse).
- `Private(nets)` → what the machines of a private network may reach through one of them (`KindMesh`, decision 0178): not the internet, so not in `Collect`, not graded or counted; `diff` raises the same events for it.
- Events (`exposure_new` / `exposure_gone`) are raised by `internal/diff` (`exposures.go`); the page is `GET
  /api/exposure` (`internal/api/exposure.go`).
- What CrowdSec blocks (decision 0211) is beside it on the page, not in here: `internal/api/blocked.go` tells which blocked addresses are the user's own.
