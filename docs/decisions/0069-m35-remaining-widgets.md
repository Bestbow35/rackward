# 0069 — The remaining widgets as built (M35): calendar, embedded pages, cameras, game servers
Status: accepted
Date: 2026-12-09
Amends: 0065 (calendar, iframe, mjpeg, gamedig and minecraft as built)

## Context
M35 ports the last 37 Homepage widgets (decision 0065). Most are a key and a few GETs, like those of M32–M34. Five
don't fit the engine as it was:

- The **calendar** reads several apps at once, not one address.
- The **embedded page** (`iframe`) makes no request at all: the browser loads the page, and Rackward's CSP forbids
  frames from other origins.
- The **camera** (`mjpeg`) is a stream that never ends. In Homepage the browser loads it straight from the camera.
- **gamedig** and **minecraft** don't speak HTTP. Homepage uses the gamedig library, which knows hundreds of games.
- A **feed** shouldn't be read every minute.

## Decision
- **Calendar:**
  - Reads the *arr apps Rackward already reads: every Sonarr, Radarr, Lidarr and Readarr on the Media page, and
    those apps' own Home widgets. Each app gets its own key, lent for one read (`Conf.Arrs`, `Manager.Lendables`).
    Nothing is typed again. An optional list of names narrows it down.
  - Homepage names each integration in YAML; that isn't needed here.
  - Up to three **iCal addresses**, sealed like keys (a private calendar address carries its key). Read with one GET
    each; `webcal://` is read over https.
  - The **month** and the **agenda** are two fields (formats `month` and `agenda`), so the view is picked like any
    field, and both can show. The month grid can go one month back or forward. The agenda starts *days back* before
    today and is capped by the list length.
  - One failed source shows in a *Not read* block, and the rest still show.
  - The iCal reader (`ical.go`) reads VEVENTs: summary, start, location and link, all-day events and TZIDs.
    - It repeats DAILY, WEEKLY (BYDAY), MONTHLY (BYMONTHDAY, or the nth weekday) and YEARLY (BYMONTH), with
      INTERVAL, COUNT, UNTIL and EXDATE.
    - Moved occurrences (RECURRENCE-ID) show where they moved to.
    - A rule with a part it doesn't read (BYSETPOS, BYWEEKNO…) shows its first date only.
    - To-dos (VTODO) aren't shown.
  - Read at most every 5 minutes (`Def.MinInterval`).
- **Embedded page:**
  - The widget's address is the page. It is a *local* widget (`Def.Local`): it makes no request.
  - The page's CSP gets `frame-src 'self'` plus the origins of the stored embedded-page widgets, and nothing else
    (`Manager.FrameOrigins`, cached until a widget changes).
  - An origin goes into the CSP only as `scheme://host[:port]` with a plain host name or IP address
    (`FrameOrigin`), so an address can't add to the policy. Any other address is refused when the widget is saved.
  - The frame is sandboxed (`allow-scripts allow-same-origin allow-forms allow-popups`) and gets no referrer.
  - Heights are four sizes, instead of Homepage's Tailwind classes. Homepage's refresh timer isn't ported.
- **Camera:**
  - Streamed through Rackward at `GET /api/home/widgets/{id}/stream`, so the camera stays on the LAN and `img-src`
    stays `'self'`.
  - The camera must answer an MJPEG stream (`multipart/x-mixed-replace`) or an image; the type is passed on, and the
    answer is served with `default-src 'none'; sandbox`.
  - Capped:
    - at most 4 streams at once (429 after that);
    - 30 minutes each (the page opens it again every 25);
    - 2 GiB each.
  - It stops when the page closes (the request's context). The card closes it while the tab is hidden.
  - Signed-in sessions only: the route isn't in the token allow-list.
  - The widget's own read is one look at the stream's headers, so a camera that stops answering goes stale like any
    other widget. Only basic authentication is supported.
- **Game servers:** Rackward speaks two protocols itself (`gameproto.go`), each with a 10-second deadline, sending
  nothing but the status query:
  - Valve's A2S_INFO (UDP, with its challenge) for Source and most dedicated game servers;
  - Minecraft's Server List Ping (TCP, Java edition).

  `gamedig` takes *valve*, *minecraft*, or a GameDig game ID whose servers answer A2S, so a Homepage setting carries
  over. Other games are refused with a message. As in Homepage, an unreachable server shows *Offline* / *Down* rather
  than an error. The addresses are `udp://` or `tcp://` (`Def.Scheme` may now list two).
- **Feed:**
  - RSS 2.0, RSS 1.0 and Atom, read with `encoding/xml` (and `golang.org/x/net/html/charset`, already a dependency).
  - A link that isn't http(s) is dropped; a relative one is resolved against the feed's site.
  - No images: they would widen `img-src`.
  - Read at most every 10 minutes, as Homepage caches it.
- **List rows** gain a date, an http(s) link (opened in a new tab, `noopener noreferrer`), a tone and a done mark. The
  server checks every link with `safeLink`.
- **Internet widgets:**
  - Azure DevOps (dev.azure.com), CoinMarketCap (pro-api.coinmarketcap.com) and Stocks (finnhub.io) sit behind
    M34's switch.
  - Stocks takes the Finnhub key as its own input (Homepage reads it from a global provider setting). It shows one
    list; the US market's state is an optional field.
  - CoinMarketCap shows one list, and its period is a setting, not a dropdown on the card.
- **Logins** added to the allow-list, each checked by name in `TestAllowListsAreReads`:
  - FreshRSS's `ClientLogin`;
  - Homebox's `POST /api/v1/users/login`;
  - PhotoPrism's `POST /api/v1/session`;
  - File Browser's `POST /api/login` was already there.

  Each login is kept between reads, not made on every read as Homepage does.
- **PhotoPrism** with an app password reads `/api/v1/config` with no login at all. Homepage creates a session on
  every read.
- **Defaults to current versions:** Immich, Mealie and Vikunja offer their API version as a setting, as Homepage
  does, but default to the current one.
- **Gitea** also covers Forgejo. Its counts come from `X-Total-Count`.
- **Not recognised by discovery** (no home fingerprint): Argo CD, Ghostfolio, LubeLogger, Mastodon, Plant-it,
  SparkyFitness, game servers. Their widgets are added from the full list, like any other.
- **Completeness:** every one of Homepage's 165 service widgets is ported, except `kubernetes`, which is left out with
  its reason. `TestUpstreamIsPorted` checks every milestone up to M35.

## Consequences
- Rackward serves bytes from another host to the page for the first time (the camera stream). The caps, the type
  check and the sandbox CSP keep that narrow.
- The page's CSP now depends on stored settings. `FrameOrigin` is the only way an origin gets into it.
- The live checks wait for the final test pass (`lab/pending-live-checks.md`).
