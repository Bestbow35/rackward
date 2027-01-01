# updates — what needs updating (M19, decision 0034)

Pure: model + its own types, no network, no store.

- `Compare(a, b)`: version order (numeric parts, a leading `v`, pre-releases before their release); `IsVersion`.
- `ParseImage` / `Image.Ref` / `Image.Name`: container image references (Docker Hub's `library/`, registries);
  `NewerTag(current, tags)`: the newest tag of the same shape (`1.27` → `1.29`, never `latest` or `1.29.1`).
- `MovingTag` / `Follow`: the tag that follows an image's releases (`latest`) and which tags to compare it with, so feeds can stop at the version it is
  (decision 0135).
- `Ignore` / `MarkIgnored` / `Item.IgnoreNow`: what the user doesn't want to hear about, until something newer or always; `Summarize` leaves it out.
- `Products`: what Rackward can look up — by device OS, media app kind, DNS server kind or web app (`KindWeb`, decision 0147) — with its feed
  (`github:<owner>/<repo>`, `codeberg:<owner>/<repo>`, `mikrotik:routeros`, `openwrt`, or none) and its NVD CPE (`<part>:<vendor>:<product>`).
- `Product.FeedFor(version)`: the feed for what runs. `Lines` (InfluxDB): each major version is compared with its own newest (`…@2`). `From` (Seerr): an older version
  was another app, and is compared with nothing.
- `CVE` / `Range` / `Affecting`: NVD's vulnerable ranges matched against a version, worst first, with the fixing
  version when NVD gives one. A bare `Version` also covers its release line when it has two or more parts.
- `Assess(running, reports, known)`: one `Item` per running version; the system's own report
  (`model.UpdateInfo`) wins, else a feed / registry answer from `Known` (the online cache, empty when off).
  Outdated / current / unknown; reports nothing running claims (RouterBOOT) become items of their own.
  `UpdateInfo.App` makes that an app, also without a running version; `NotSaid` keeps it unknown (decision 0210).
  `Summarize` counts them.
