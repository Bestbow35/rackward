# feeds — online version lookups (M19, decision 0034)

Opt-in network fetches. Collectors never import this package.

- `Fetcher`: `Release(feed)` (GitHub `releases/latest`, or the newest of one major version for `…@<major>`; Codeberg; MikroTik `NEWESTa7.stable`, OpenWrt `.versions.json`),
  `Image(im)` (OCI distribution API: anonymous bearer token from the 401's realm, tag pages up to 10, never a link to
  another host; HEAD for the tag's digest), `CVEs(cpe)` (NVD 2.0 `virtualMatchString` for the *product*, pages of 500,
  rejected CVEs dropped), `Rackward(running)` (this repository's latest release, and when that is newer the ones between, decision 0177). Every request: a timeout, a 32 MB cap,
  User-Agent `rackward`, nothing else about the lab. Base URLs are fields so tests use a local server.
- `Settings`: the two switches (`updates.online`, `updates.rackward_releases`), stored in the `setting` table once
  changed in the app; the config gives the defaults. `Answered` (has anyone said yes or no to the release check:
  until then the app asks) and `ReleaseAlerts` (`updates.release_alerts`, on unless switched off).
- Release notices (decision 0047): when the newest release is newer than `Loop.Version`, one log warning per start
  and `Loop.Announce` (the alert targets) once per release (`updates.release_announced`; retried while there's no
  target or none is reached).
- `Loop`: Rackward's own releases every hour, first and saved at once (`CheckOwn`: now, for the Update button; decision 0177); an hourly look at what else is due (a thing at most once per `Every`, a failure again after 6 h, "Check now" not
  within 10 min), one request at a time, NVD spaced 6.5 s (0.7 s with a key), results in `release_cache` (a failed
  lookup keeps the last good answer with the error). `Wake` looks up only what is new. `RunningNow` (stored versions, media apps and the web apps of `appver`), `UnreadNow` and `KnownFrom`
  (the cache decoded) are shared with the API.
- `News` (decision 0122): after every cycle and lookup, compares what the Updates page knows with the setting `updates.seen` and raises
  `update_available` and `security_issue` (high and critical CVEs). Looks nothing up; never on first sight; more than 3 at once are one event.
