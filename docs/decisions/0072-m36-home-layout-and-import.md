# 0072 — Home's layout, info strip, bookmarks and Homepage import as built (M36)
Status: accepted
Date: 2026-12-09
Amends: 0065 (the info strip, layout, appearance, bookmarks, import, export and Docker labels as built)

## Context
M36 finishes the Homepage work of decision 0065. It covers the rest of Homepage's page:
- the info widgets along the top;
- tabs and each group's layout;
- bookmarks;
- `settings.yaml`'s layout and appearance;
- importing and exporting a Homepage config;
- suggestions from the `homepage.*` labels on Docker containers.

M32–M35 stored cards, groups and widgets. Everything else needed a place, and a few of Homepage's choices don't fit
Rackward.

## Decision
- **Info strip:**
  - A `home_info` table: kind, position, settings, and the widget for widget items.
  - The browser draws the greeting, the date and time (`Intl.DateTimeFormat` with Homepage's options as JSON), the
    logo and the web search. None of them is read by the server.
  - The other items are ordinary widgets on the card key `info`. They are added through `POST /api/home/widgets`
    (tile `info`), and their values come over the same stream as cards'.
  - Removing the widget removes its item, and the other way round.
  - An info widget's item keeps one setting of its own: Homepage's `label`.
  - `Def.Info` marks a widget kind that can sit in the strip (glances, customapi, unifi, stocks, and the new ones).
    `Def.InfoOnly` marks one that sits nowhere else: resources and the weather widgets.
  - A card refuses an info-only kind, and the strip refuses a card-only kind.
  - At most 16 items.
- **Web search:**
  - Homepage's providers, or a custom address. More than one provider shows a picker.
  - The browser opens the results page. Rackward sends nothing, and makes no suggestion requests (Homepage's
    `showSearchSuggestions` isn't ported).
- **resources:**
  - Reads the Rackward host's `/proc` and `statfs`: CPU over two samples, load, memory, up to four disks, uptime,
    temperature (hwmon or thermal), and network rx/tx on the default route's interface or a named one.
  - It is a *local* widget: it makes no network request.
  - In the demo it shows the real host's numbers. They identify nothing.
- **Weather:**
  - `openmeteo`, `openweathermap` and `weatherapi` are internet widgets behind M34's switch, read at most every
    5 minutes.
  - OpenWeatherMap's key is sealed, and is redacted from errors because it travels in the query.
  - The checklist didn't name `weatherapi`. It is ported, so all 14 of Homepage's info widgets are accounted for
    (`TestUpstreamIsPorted`).
  - `kubernetes` and `longhorn` are left out with their reason (*Later*, with k3s).
- **Layout:**
  - `home_group` gains `style`, `icon`, `tab` and `hide_header`.
  - Rackward's default is `""` (cards side by side), which is Homepage's `row`. Homepage's default is `column`, and
    import and export translate between the two.
  - Neighbouring column groups share a row, up to the page's most group columns.
  - Service groups and bookmark groups share names and layouts, as in Homepage's `layout`.
  - Tabs are a list in the page settings. A group without a tab shows on every tab, and searching shows every tab.
  - The group's icon is a bundled icon. Homepage's mdi/si icons and URLs aren't taken.
- **Page settings:**
  - Stored as one JSON object in the UI setting `home_look` (`internal/home.Look`).
  - It holds the title, tabs, card target, status style (dot, text or off), stats, equal heights, full width, most
    group columns, the background filters, card blur, header style and quick launch.
  - `PUT /api/home/look` replaces all of it.
  - Rackward's light, dark and system themes stay. Homepage's `theme` and `color` are listed as not taken.
- **Background image:**
  - Uploaded and stored like a floor plan: raster only, checked by content, 10 MB, in `home_background`.
  - Served sandboxed with the icon CSP.
  - Homepage's background *address* isn't fetched. The page's `img-src` stays `'self'`.
- **Quick launch:**
  - When it's on, typing anywhere on Home (outside a field, not in edit mode) goes into the search.
  - The search filters cards and bookmarks. Enter opens the first match in the page's card target.
- **Bookmarks:**
  - A `home_bookmark` table: group, name, abbreviation (≤ 3), bundled icon, http(s) address, description,
    position. At most 500.
  - A bookmark without an icon shows its abbreviation on a colour taken from its name.
- **Import:**
  - `POST /api/home/import/preview` makes a plan and changes nothing. `POST /api/home/import` carries the plan out
    (`internal/homeimport`).
  - It takes the four files, 1 MiB each.
  - Placeholders are replaced in values after the YAML is parsed, never in the text, so a value can't add YAML.
  - The values the files name are asked for in the dialog. They are used for that request only, and then sealed into
    the widgets they belong to.
  - Cards match a discovered card by host:port, using its address, domain and other addresses. They then match by a
    link the user made, then by the container's name. Anything else becomes a link. An entry with no http(s) address
    is skipped, with the reason.
  - Homepage's option names are mapped to Rackward's. For example, Proxmox `username`/`password` become `token_id` and
    `token_secret`, and `apiKey` becomes `key`.
  - When a key is missing but a Rackward source or media app of the same kind can lend one, the widget borrows it.
  - Every key, field and setting Rackward doesn't take is listed with its file.
  - **Conflicts:** anything that would replace a user's choice (a card's name, group, description, icon or widget, a
    group's layout, a changed page setting, an existing info strip) is a conflict with an ID. It is replaced only
    when its box is ticked.
  - *Hide the cards Rackward found that the import doesn't name* is an option, off by default.
  - **Deviation from the checklist:** a widget whose key the files don't give is left out and listed ("add it with
    its key"). It isn't added without the key, because a widget can't be stored without a required secret.
- **Export:**
  - `GET /api/home/export` is a zip of the four files: visible cards in order, groups with their layouts, widgets,
    bookmarks, the info strip and the page settings.
  - Every key becomes its own `{{HOMEPAGE_VAR_…}}`. A widget that borrows a source's key says so in a comment.
  - No secret value leaves the server, sealed or open.
- **Docker labels:**
  - The docker collector keeps `homepage.*` labels only. It leaves out any label with a credential word in its path
    (key, password, pass, token, secret, user, username, auth, cookie, session, credential, bearer, jwt, salt, cert,
    and the like) when it decodes the API's answer.
  - At most 64 labels, keys of up to 200 bytes and values of up to 1000.
  - They are stored on the device (`device.home_labels`). They never raise an event and are never lockable.
  - In edit mode, a card whose container has them shows what they suggest (name, group, description, icon, widgets),
    minus what the card already has.
  - *Use them* applies the card's part. *Add the … widget* opens the widget editor filled in, and the key is typed
    there.
  - `homepage.instance.<name>.…` labels (for other Homepage instances) are left out.
- **Tokens:** every new route is for signed-in sessions only. A read-only token still reads `GET /api/home`, which
  now carries the layout, the info strip and the bookmarks.

## Consequences
- The docker collector reads one more thing (the labels it keeps), and `docs/setup-guide.md` says so. Its access
  doesn't change.
- Home's API response grows: look, background address, info and bookmarks.
- An import can make many changes in one request. Each change goes through the same checks as the UI. One failure
  doesn't stop the rest and is listed in the result.
- The live checks wait for the final test pass (`lab/pending-live-checks.md`): a real Homepage config, a phone and a
  4K screen.
