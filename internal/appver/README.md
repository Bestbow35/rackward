# appver — which version web apps run (decision 0147)

The start page recognises the app at a port (`internal/home`, `web_ident`); most apps tell their version to anyone who asks.

- `sources`: per app slug the paths to ask and how the answer reads. Add one only after checking the path in the app's source or on a real
  instance, together with a `Product` (`Web`) in `internal/updates/catalog.go` and an answer in `appver_test.go` (`TestSources` wants both).
- `Clean`: a version as its releases are named (no `v`, build metadata or commit), or "" when it isn't one.
- `Loop`: once a minute it looks for apps that are due (each once an hour, or on "Check now"), sends GETs through `Getter` (`home.HTTPReader.Fetch`: same
  host, no redirects, no login) and saves to `app_version` with a `version_changed` event. Never on first sight. A failed read keeps the last version.
- `Logins` (`widgets.Manager`): for apps that want a login, the one of the widget on the app's card.
- `Covered`: apps something else reads already (an image, a NAS catalog, a media app, a DNS server). `Running`: what goes to Updates.
  `UnreadApps`: recognised, but no version, and why.
