# 0066 — Home widgets as built (M32)
Status: accepted
Date: 2026-12-08

## Context
Decision 0065 sets out how Home's widgets work. Building M32 showed a few places where the plan can't be followed
as written, or needs a detail it doesn't give. None of them changes what a widget may do: every widget only reads.

## Decision
- **CPU and memory take a call.** Rackward's store holds Proxmox guests, containers and pools, but not a host's CPU
  or memory use. A borrowed Proxmox or Portainer widget reads its guest and container counts from the store with no
  call. CPU and memory are read from the API (one GET of `cluster/resources`), and only when those fields are shown.
- **Internet widgets stay behind a source until M34.** `cloudflared` calls api.cloudflare.com. Until M34 adds the
  switch for internet widgets, it can only be added by borrowing the Cloudflare source, which already calls that
  API. A typed key is refused with a message saying why.
- **Logins are allow-listed by name.** Pi-hole v6 (`POST /api/auth`), NPM (`POST /api/tokens`), qBittorrent
  (`POST /api/v2/auth/login`), UniFi (`POST /api/auth/login`, `/api/login`) and Synology (`POST /webapi/auth.cgi`)
  sign in with a POST. Unraid reads with a GraphQL query (`POST /graphql`); OpenWrt with named ubus calls
  (`AllowRPC`: `call session login`, `call system info`, `call network.device status`). `TestAllowListsAreReads` lists every
  entry and fails on a new one until someone checks it.
- **Sessions are kept per widget.** A widget's client lives as long as its settings, so a session is reused (Pi-hole
  has few seats). Sessions are held in memory only and never stored.
- **A path prefix breaks logins.** The allow-lists match absolute paths. An app served under a prefix
  (`https://host/sonarr`) still reads with a key, but a login POST under the prefix is refused. Give such apps their own
  address.
- **customapi only GETs.** It takes a header key or basic auth, and no request body.
- **Plex reads JSON.** It asks for `Accept: application/json` rather than parsing XML as Homepage does. Its library
  counts are cached for 10 minutes, so a large library isn't counted every minute.
- **No raw data browser.** *Test* shows every field the widget knows, with its value. Custom fields name a path
  without seeing the whole answer, as 0065 says. Paths that name a secret are refused.
- **Field rules are Homepage's `highlight` shape.** The editor offers a simple form (warn and danger above or below a
  number). Rules made another way, such as string rules, are kept as they are.
- **Values are rendered on the server.** `GET /api/home` and the `widgets` stream message carry blocks (label,
  value, format, level) and never a widget's settings. Hide-when-zero and the field rules are applied there, so a
  token sees what the page sees.
- **"Home is open"** is `GET /api/home`, or `PUT /api/home/watch`, which the page sends every minute while it's
  visible. With neither for 2 minutes, widgets are read every 5 minutes. When a page opens after that, every
  widget is read at once.
- **Unsafe SVGs are refused, not rewritten.** `icons.CheckSVG` refuses scripts, event handlers, `foreignObject`,
  references outside the file, DTDs and entities. Rewriting an SVG with Go's XML encoder mangles namespaces, so a
  bundled SVG that fails the check is shipped as the set's PNG, and an uploaded one is refused with the reason.
- **Icons are CSS backgrounds.** Each card carries both variants as custom properties. `[data-theme]` and
  `prefers-color-scheme` pick one, so the theme switches at once and the other variant isn't downloaded. The two
  variants are always the same type: when only one of them can be an SVG, both are bundled as PNGs where the set
  has them, or the dark variant is left out. 207 apps, 3.3 MB.
- **The demo answers in process.** `demo.Lab.WidgetTransport` answers each widget's requests from the synthetic
  fixtures, under the real guard and adapters. A stopped guest refuses, so its card goes stale.

## Consequences
- M33–M35 port the rest. `testdata/widgets/upstream.txt` says which milestone takes each widget, and
  `TestUpstreamIsPorted` fails when one that is due is missing.
- The live checks (real apps, a logging proxy) wait for the final test pass (`lab/pending-live-checks.md`).
