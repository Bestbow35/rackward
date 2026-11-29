# updates — what needs updating (M19, decision 0034)

Pure: model + its own types, no network, no store.

- `Compare(a, b)`: version order (numeric parts, a leading `v`, pre-releases before their release); `IsVersion`.
- `ParseImage` / `Image.Ref` / `Image.Name`: container image references (Docker Hub's `library/`, registries);
  `NewerTag(current, tags)`: the newest tag of the same shape (`1.27` → `1.29`, never `latest` or `1.29.1`).
- `Products`: what Rackward can look up — by device OS, media app kind or DNS server kind — with its feed
  (`github:<owner>/<repo>`, `mikrotik:routeros`, `openwrt`, or none) and its NVD CPE (`<part>:<vendor>:<product>`).
- `CVE` / `Range` / `Affecting`: NVD's vulnerable ranges matched against a version, worst first, with the fixing
  version when NVD gives one. A bare `Version` also covers its release line when it has two or more parts.
- `Assess(running, reports, known)`: one `Item` per running version; the system's own report
  (`model.UpdateInfo`) wins, else a feed / registry answer from `Known` (the online cache, empty when off).
  Outdated / current / unknown; reports nothing running claims (RouterBOOT) become items of their own.
  `Summarize` counts them.
