# configs — masking, rendering and diffing configs (M20, decision 0035)

Pure: no I/O. Collectors use it to mask and render a device's configuration into `model.ConfigFile.Content`;
`diff` and `store` to hash and compare versions; the API to lay a diff out side by side.

- **`Mask(field, value)`** → `[masked 3fa1]`: 4 hex digits of an HMAC of the field and value under the key set
  with `SetMaskKey` (derived from the install's `secret.key` by `serve` and `cycle`), so a changed secret shows as a
  changed line without being readable; without a key, `[masked]`. Empty values and values already masked stay.
- **`IsSecret(name)`**: the field names that hold secrets in any source's spelling (password, passphrase, pwd,
  secret, psk, pre-shared-key, private key, `*_key`, token, community, `x_*` …), minus names that only look like it
  (`public_key`, `key_exchange`, `group_rekey`; bare `key` is a name more often than a secret: the renderers that
  know better mask it themselves).
- **`JSON(v, drop)`**: a decoded JSON value as indented JSON, object keys sorted, short scalar arrays on one line,
  secret fields masked, `drop` fields left out. **`KV(map)`**: `key: value` lines sorted. **`Decode`** keeps numbers
  as written.
- **`Hash`**: SHA-256 hex of the text (a version's identity).
- **`Lines(a, b)`**: a line diff (Myers, common prefix / suffix trimmed first, at most 2000 differing lines before it
  shows the two as all removed / all added); **`Stat`**; **`SideBySide(edits, context)`**: rows (`same`, `changed`,
  `removed`, `added`, `skip` for collapsed unchanged runs); **`Sections(format, a, b, edits)`**: the section headers
  a diff touches (`[x]` ini, `/menu` routeros, `config …` / `package …` uci, the key for kv; none for xml / json).
