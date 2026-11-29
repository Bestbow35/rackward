# internal/scrub — fixture scrubber (dev tooling, M1)
Turns real captures into committable fixtures; driven by `tools/scrub` / `make fixtures`.
Rules and usage: `testdata/README.md`. Never imported by the app.

- `Map`: persistent real→fake mapping (`lab/scrub-map.json`, gitignored, mode 0600).
- `Files(kind, raw)`: JSON sources are decoded into the collector's wire types (`WireType`)
  and re-encoded (unread fields vanish, unknown files are dropped); `scrub:"…"` tags name the
  identifying strings. SwitchOS `.b` files are scrubbed by key and re-encoded.
- Media recordings (M6b): `apps.json` names each app's kind; files go through `media.WireType`. `scrub:"path"`
  maps every folder/file name of a path to a label (extension kept) except mount folders (`scrub:"root"`), the
  same way everywhere, so files still match across apps. `.txt` files (errors, versions) get the free-text pass.
- Addresses: a fake /24 per real /24 with an unrelated last number (`.1`, `.254` kept).
- Text pass: MACs (all separators / cases / bare hex / `enx…`), IPv4, IPv6, record IDs (`Map.ID`).
- `Leaks(out)`: searches output (contents + paths) for every real value in every encoding
  (plain, separator-free, hex-encoded strings, little/big-endian IPv4). Non-empty = don't commit.
- `Unapproved(kind, out)` (decision 0043): refuses by default. Every file name, field and piece of text must be a line
  of `approved/<kind>.txt` (`Facts` shows them: fakes as `<…>`, digits as `#`, long text by hash). Real-looking
  addresses and record IDs can't be approved. `tools/scrub` checks before writing; tests check what's committed.
