# feeds — online version lookups (M19, decision 0034)

Opt-in network fetches. Collectors never import this package.

- `Fetcher`: `Release(feed)` (GitHub `releases/latest`, MikroTik `NEWESTa7.stable`, OpenWrt `.versions.json`),
  `Image(im)` (OCI distribution API: anonymous bearer token from the 401's realm, tag pages up to 10, never a link to
  another host; HEAD for the tag's digest), `CVEs(cpe)` (NVD 2.0 `virtualMatchString` for the *product*, pages of 500,
  rejected CVEs dropped), `Rackward()` (this repository's latest release). Every request: a timeout, a 32 MB cap,
  User-Agent `rackward`, nothing else about the lab. Base URLs are fields so tests use a local server.
- `Settings`: the two switches (`updates.online`, `updates.rackward_releases`), stored in the `setting` table once
  changed in the app; the config gives the defaults.
- `Loop`: an hourly look at what's due (a thing at most once per `Every`, a failure again after 6 h, "Check now" not
  within 10 min), one request at a time, NVD spaced 6.5 s (0.7 s with a key), results in `release_cache` (a failed
  lookup keeps the last good answer with the error). `RunningNow` (stored versions + media apps) and `KnownFrom`
  (the cache decoded) are shared with the API.
