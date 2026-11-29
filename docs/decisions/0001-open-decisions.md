# 0001 — Open decisions from plan §15 (+ ones the build needs)
Status: proposed
Date: 2026-11-21

Each item has a recommendation. Mark **accepted** (or change it) before the
milestone listed under "Needed by".

| ID | Question | Needed by | Recommendation |
|---|---|---|---|
| D1 | Go module path / GitHub org | M0 (`go mod init`) | ✅ **Accepted 2026-11-21:** `github.com/Bestbow35/rackward` (repo: https://github.com/Bestbow35/rackward). Domain still unchecked. |
| D2 | License | M9 (but choose early — it affects contributions) | ✅ **Accepted 2026-11-22:** **AGPL-3.0** (owner's choice; hosted forks stay open). `LICENSE` added in M9, decision 0018. |
| D3 | Auth for v1 | M3 (first real UI) | ✅ **Accepted 2026-11-21** as recommended (built in M3, decision 0009). Single admin password (bcrypt hash in config, session cookie) **and** a documented reverse-proxy mode (`auth: none` + trusted header). The API exposes your whole network map — don't ship with zero auth by default. |
| D4 | Read Prometheus as an optional source | after v1 | Defer. Fits "not a metrics database" only as a read-only status source; revisit after M9. |
| D5 | CLI framework | M0 | Stdlib `flag` with subcommands; only 4 commands. |
| D6 | Frontend package manager | M3 | ✅ **Accepted 2026-11-21:** `npm` (already installed, lockfile committed). |
| D7 | Node-position storage for the map | M3 | ✅ **Accepted 2026-11-21** (decision 0009): server-side table `layout(device_id, x, y)`, so every browser sees the same map. |
