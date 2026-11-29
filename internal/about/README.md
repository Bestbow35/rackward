# about — Rackward's own releases (M19, decision 0034)

- `Parse(changelog)`: `## vX.Y.Z — YYYY-MM-DD` / `## [X.Y.Z] - date` / `## Unreleased` sections, in file order.
- `IsRelease(v)`: a release version (`v1.2.3`), not a dev build (`v1.2.3-4-gabc`, `dev`).
- `Between(sections, from, to)`: what's new after upgrading from → to; `Find`.

The changelog itself is `CHANGELOG.md` at the repository root, embedded by the root package (`rackward.Changelog`).
