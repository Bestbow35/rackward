# internal/secret — media setup (decision 0014)
Encrypts small secrets typed into the UI (media API keys) for storage in the database.

- `Load(path, env)`: the key from `RACKWARD_SECRET_KEY` (base64, 32 bytes) or the key file (default
  `secret.key` next to the database), created with mode 0600 on first use.
- `Seal(plain, context)` / `Open(sealed, context)`: AES-256-GCM, random nonce, `context` (e.g. `media:sonarr`)
  as associated data, so a value only opens for the row it was sealed for. Stored form: `v1:<base64>`.
- A value sealed with another key gives `ErrUnreadable`: callers report it and never fall back to "no key".
