# internal/gate — M1 gate grading (test tooling)
Loads an answer key (`lab/expected-topology.yaml`, schema in
`lab/expected-topology.example.yaml`) and grades a `correlate.Result` against it.
**Only tests and `tools/scrub` import this package.** The app never reads an answer key:
discovery must work without one ([CONTRIBUTING.md](../../CONTRIBUTING.md)).

- `TestLabGate`: the real gate. It grades `lab/links.json` (`rackward links -json` from the
  live lab). It skips when the gitignored files are absent. Run it with `make gate`.
- `TestFixtureGate`: the same grading in CI, on the scrubbed lab recordings + `testdata/gate/`.
  `TestFixtureGateCatchesErrors` proves a dropped link, wrong port, duplicate or wrong source fails.
- `TestFixtureGateSNMP` / `make gate-snmp` (M8, decision 0017): the same key with the SwitchOS switch read
  over SNMP alone (swos off, snmp on). Key fields `port_snmp` / `expect_source_snmp` (defaults: the SwOS ones).
  A bond-level link with unknown member ports may satisfy every member cable that matches it the same way;
  the bond check accepts the key's `port_snmp` as the LAG. `ports-check` applies the same variant when only
  snmp ran (from `/api/collectors`).

- `TestFixtureMap` / `TestLabMap` (M3, `make map-check`): grade **the map**. A `correlate.Result` is
  rebuilt from what the API serves (`/api/devices`, `/api/devices/{id}`, `/api/topology` links,
  `/api/collectors`), then graded with the same rules, plus: one node per device, no guest nodes, every
  key device on the map. `TestLabMap` needs `RACKWARD_MAP_URL` (and `RACKWARD_MAP_PASSWORD`).

Grading rules:
- Each key device must match **exactly one** discovered device (name / hostname / aliases /
  mgmt_ip). More than one = a duplicate. Shared serials/MACs after merging are also duplicates.
- If any of a device's `sources` ran, the device must have been seen by them. Its port names are
  graded only then; otherwise nothing could report them.
- `os: swos` devices use `port_swos` and `expect_source_swos`.
- Bonded links: found per member, with the bond membership on every directly observed side; the
  far end may be the bond itself (bond-level, e.g. LACP on SwitchOS).
- Unverified links are listed but not graded. Any other link between key devices, or on a
  key port, counts as wrong.
