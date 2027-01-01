# internal/sources — in-app source setup (decision 0015)
The collectors Rackward reads: `config.yaml` ones (built once, read-only here) and ones added in the UI
(`store.Source`, secrets sealed per field with `internal/secret`). No store writes beyond its own table.

- `Kinds()`: the form spec per kind (fields, help, which are secret); only kinds with a registered collector.
  A **preset** (`As`, decision 0060) is a form for another kind's collector, listed where people look for it
  (`esxi` → `snmp`, under Servers): stored under its own kind, turned into `As` only by `collectorKind` where the
  collector is validated and built. Its fields must be its collector's (`TestPresetsAreTheirCollectorsFields`).
  Each carries its `category`, `short` (the picker's line, decision 0144), `adds` and step-by-step `guide` from `guides.go` (decision 0027);
  `TestEveryKindHasAGuide` fails for a registered collector without a form and a guide.
- A UI source is built like a config one: its fields → `config.OneCollector` (defaults, validation, **no**
  `${ENV}` expansion) → `collector.BuildOne`. Secrets are opened only to build the collector.
- `Collectors(ctx)`: what the scheduler runs this cycle (`Scheduler.Sources`); UI collectors are rebuilt only
  when their settings change. `List()` never returns a secret, only which are set.
- `Add` / `Update` (secret nil = keep, "" = clear) / `Remove` call `Changed` (the scheduler's `Trigger`).
- `Test(input)`: one real collection with the given settings (stored secrets fill the blanks): a name for the source when it reads one device (that device's), counts of what it
  reported and its warnings, or the error.
- `Kinds()` adds the tips every web address can need (`addressTips`) to each such guide: don't repeat them in
  `guides.go`.
- `CheckCertificate(kind, url)` (`cert.go`, decisions 0049, 0204): a TLS handshake, where that kind reads, that says what the
  form makes of the certificate. Remembered (`cert_sha256`) when this host can't trust it; a trusted one with the wrong
  name or dates isn't, and it says why. Every kind with `insecureField` has `certField` too
  (`TestEverySourceKeepsToItsRememberedCertificate`).
