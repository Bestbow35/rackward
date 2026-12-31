# internal/config — M0
Loads `config.yaml`, expands `${ENV}` references, overlays `RACKWARD_*` env vars,
applies defaults (plan §7 intervals), validates. Errors name the field path,
e.g. `collectors.proxmox[0].url: must be https`. Logs a warning for every `insecure: true` that has no `cert_sha256`.
Schema reference: `config.example.yaml`.
`actions:` (M26, `actions.go`) is off by default; when on it is checked strictly (login required, own
addresses and credentials) and every enabled kind is a warning, so `check-config` and each start list them.
`metrics:` (M28) has one switch, `public`: `/metrics` without a token. Off by default; `check-config` warns when on.
`services.checks: false` (M30) turns service checks off altogether: `DiscoverOn` and `IdentifyOn` then report false
whatever their own keys say, and validation warns (twice if `services.manual` lists checks that won't run).
