# 0065 — Home becomes a dashboard: every gethomepage widget, set up in the UI (M32–M36)
Status: accepted (owner, 2026-12-08)
Date: 2026-12-08
Amends: 0024 (the start page gains widgets, groups, an info strip and bookmarks)

## Context
On 2026-12-08 the owner asked for the Home tab to work like gethomepage (Homepage): the same app widgets with the same
numbers, but set up from the web UI. Homepage is set up only in YAML files.

Rackward already has much of what Homepage needs:
- **Tiles**: M10 finds every web app on its own, recognises about 200 apps, and fetches their icons.
- **Status**: M5's checks give each tile up/down and latency, like Homepage's `ping` / `siteMonitor`.
- **Keys**: sources and media apps already hold sealed read-only credentials for about 25 of the apps Homepage has
  widgets for.

Homepage v2.9.1 has 165 service widgets and 14 info widgets.
- About 115 of the service widgets are declarative: a URL template, how to sign in, the endpoints, and which fields
  to show.
- 50 have their own proxy code: session logins, JSON-RPC, cookies.

Homepage is GPL-3.0. Rackward is AGPL-3.0. Section 13 of both licences allows the two to be used together, and the whole
is then shipped under the AGPL. What can be reused is the knowledge in each widget: which endpoints to call and
which fields mean what. Homepage's React/Next.js components don't fit Rackward's UI or its server-side reads.

## Decision
**Home becomes a dashboard in Homepage's style**: groups, cards with a description, live status and a widget's
number blocks; an info strip; bookmarks; tabs. Discovery still fills it. Everything is set in the UI, and no file
is needed.

### Widgets: `internal/widgets` (new package)
- **Not a collector.**
  - It never writes inventory.
  - Its configuration is stored in the store, in a new `home_widget` table: the tile, the widget kind, the URL, the
    sealed secrets, the fields chosen, the interval, and any borrowed source.
  - Values are kept in memory only: the last good read per widget, marked stale when a read fails.
- **The catalog.** One Go file per widget, holding a `Def`: auth, endpoints, fields and their formats (number,
  percent, bytes, bit rate, duration, date, text, list).
  - One engine reads every declarative `Def`.
  - The widgets with their own sign-in or protocol implement a small `Adapter` interface.
  - A widget's `Def` names the home app slug (`internal/home/apps.go`) it belongs to, so discovery can offer it.
- **Read-only, by the same guard as collectors.** Every request goes through `collector/httpx`. Its non-GET
  allow-list is per `Def` and may hold only:
  1. a login that returns a session or token;
  2. a read call on an RPC endpoint (Deluge, Transmission, JSON-RPC). The method name is checked in the request
     body by a new `httpx` option, `AllowRPC`, because RPC uses one path for reads and writes.

  Test `TestWidgetsNeverWrite` runs every `Def` against a recording server, and `internal/widgets` may not import
  `internal/actions`.
- **Secrets**:
  - sealed with `internal/secret`;
  - never in an API answer or an SSE event;
  - never readable with a token. M27's secret scan covers widget configs.
- **Reuse before asking.**
  - A widget can *borrow* a source's or media app's URL and credentials ("Use the Pi-hole source"), without a
    copy.
  - Where the store already holds the numbers (Proxmox guests, Docker containers, TrueNAS pools), the widget reads
    the store and makes no call.
- **Offered, not added.**
  - Edit mode shows the widget for each recognised app, with the address filled in.
  - Widgets that need nothing new (no key, or a borrowed source) can be added with one click, as *Add all
    suggested*.
  - Rackward never starts reading a new app on its own.
- **Each widget is set up on its own** (owner, 2026-12-08). Two widgets of the same app can show different things.
  - *Test* lists every field the `Def` knows, each with its current value. Homepage's default fields are ticked.
    You tick, untick and order the fields (Homepage's `fields:`), and set the interval and list lengths.
  - **Rename** any block's label.
  - **Colour thresholds** per field: numeric bounds or text matches, which colour a block as good, warning or
    danger. These are Homepage's `highlight`, so M36's import carries them over.
  - **Hide when zero** per field, so a card shows only what needs attention.
  - **Add your own field**: a JSON path into the answer of an endpoint the `Def` already reads, plus a label and a
    format. It makes no new request and uses the same allow-lists.
    - Only a number or a short text can be picked, never an object or a list.
    - A path that has a part like `key`, `password`, `token`, `secret`, `apikey` or `auth` is refused, so no stored
      or relayed secret ends up on a card.
  - **Not taken: a raw data browser** that shows an app's whole answer, to pick a field by clicking (owner,
    2026-12-08). Some answers hold other apps' secrets: Seerr returns the Sonarr and Radarr keys. Filtering them out
    can never be complete.
- **Reads**:
  - every 60 s by default per widget, 10 s minimum;
  - every 5 min while no browser has Home open;
  - 8 widgets in flight at once, 10 s per read;
  - values sent over SSE.
- **Internet widgets** are the ones whose endpoint is a fixed public service: weather, stocks, CoinMarketCap,
  UptimeRobot, NextDNS, Tailscale, Azure DevOps. They're marked `Internet` and hidden until *Settings → Home →
  Widgets that call internet services* is on. That setting is off by default. A widget whose URL the user types
  (Gitea, Mastodon, an RSS feed) is not an internet widget.
- **Guides.**
  - Each `Def` carries a short guide: what's needed, where to make a read-only key, how to tell it's read-only,
    common failures. `TestEveryWidgetHasAGuide` fails without one.
  - `docs/widgets.md` is generated from the catalog (`make widgets-doc`); a test checks it's current. It replaces
    165 separate sections in `docs/setup-guide.md`.
- **Fixtures.** Every widget has synthetic fixtures in `testdata/widgets/<slug>/` and a test of its fields. The
  test data never holds anything from the lab.

### Provenance and licence
- The Homepage version that was read is pinned as `HOMEPAGE_REF` (v2.9.1) in `docs/dependencies.md`.
- Each ported file has a header naming the Homepage file it comes from, that file's GPL-3.0 licence, and that it
  was changed.
- `THIRD_PARTY.md`, the About page and the README credit Homepage and dashboard-icons.
- `testdata/widgets/upstream.txt` lists all 165 widgets with the milestone each one is due in. A test fails for any
  widget due by now that isn't ported and isn't in the *left out* list with a reason.

### Icons: dashboard-icons, bundled, following the theme (owner, 2026-12-08)
- **The set:** `homarr-labs/dashboard-icons` (Apache-2.0). The same set Homepage loads from a CDN, but here it's
  bundled and Rackward never calls the CDN.
- **`make icons`**, like `make catalog`:
  - It reads the set at a pinned commit (`ICONS_REF` in `docs/dependencies.md`).
  - It keeps only the icons of apps Rackward knows: the home fingerprints and the widget `Def`s. A name map covers
    names that differ (`pihole` → `pi-hole`, `adguard` → `adguard-home`, `uptimekuma` → `uptime-kuma`).
  - The output is committed. It's about 260 icons and about 3 MB as SVG, less once compressed.
- **Sanitised:** scripts, event handlers, `foreignObject` and external references are stripped from every SVG, and a
  test checks the committed set. SVGs over 256 KiB use their PNG version. Icons are served like fetched app icons
  are now, with `default-src 'none'; sandbox`.
- **Light and dark.** The set has variants for many apps, about 730 in all: `<name>-light` is drawn for dark
  backgrounds, `<name>-dark` for light ones.
  - Both are bundled. A card shows the one that suits the theme in use: dark, light, or Auto following the system.
  - It switches at once when the theme changes, with no reload. It's done in CSS (`[data-theme]` and
    `prefers-color-scheme`), and the hidden variant isn't downloaded.
  - An app with one icon uses it in both themes.
- **Which icon a card shows:**
  1. an uploaded icon (with an optional second one for the other theme)
  2. the bundled icon
  3. the app's own fetched icon
  4. the coloured letter

  *Settings → Home* can put the app's own icon before the bundled one.
- **Icon picker** in edit mode: search the bundled icons by name and alias, or upload one.
- **Credit:** the set's licence and notice are kept, and it's credited in `THIRD_PARTY.md` and About. Logos stay
  their owners' trademarks and are shown only to identify each app.

### What isn't taken
- **Kubernetes / Longhorn**: they need cluster access, and Rackward has no k8s source. They go to *Later*, next to
  k3s.
- **Loading icons from a CDN**, as Homepage does: dashboard-icons is bundled instead. Other packs (selfh.st, Simple
  Icons) aren't taken.
- **`custom.css` / `custom.js`**: running arbitrary JS in a page that holds a session is a risk. Not taken.
- **Docker label discovery**: taken in M36. Today the docker collector keeps no labels at all, because labels can
  hold an app's secrets. From M36 it keeps `homepage.*` labels only, minus any that carry a credential (`key`,
  `password`, `token`, `username` and the like). The key is then asked for in the UI.

### Milestones
They come after M31 by number. They don't depend on M30 or M31, so the owner may build them first.

| # | Milestone | Widgets |
|---|---|---|
| M32 | Engine, setup UI, new Home layout, the apps Rackward already reads | 27 |
| M33 | Media, reading apps, downloads, Usenet, torrents | 46 |
| M34 | Infrastructure, network, monitoring, backups, home automation | 55 |
| M35 | Everything else; the completeness test reaches zero | 37 |
| M36 | Info strip, groups and tabs, bookmarks, appearance, Homepage YAML import, Docker labels | 14 info |

## Consequences
- Home becomes the page most often open, and it makes regular reads of many more apps. That's why reads drop to every
  5 min while no one is looking.
- Rackward sends more kinds of request than before: logins, and RPC reads. The allow-lists, `AllowRPC` and
  `TestWidgetsNeverWrite` keep "read-only" checkable.
- 165 small definitions must follow upstream API changes. `HOMEPAGE_REF` makes it possible to see what changed
  upstream since the pin.
- Turning on the internet-widgets setting is the first time Rackward calls a public service on its own (the
  Cloudflare source aside). The setting says so.
- The build-all-then-test rule holds: each milestone ends at `make lint` and the race tests; its live checks go to
  `lab/pending-live-checks.md`.
