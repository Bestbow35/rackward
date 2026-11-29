# lab/ — your real lab (gitignored)

Everything in this folder except this README and `*.example.yaml` is ignored by git,
because it holds **real** addresses, hostnames and MACs.

- `expected-topology.yaml`: ground truth for the M1 gate (copy from the example)
- `secrets.env`: passwords/tokens as `RACKWARD_*` env vars (`set -a; source lab/secrets.env; set +a`)
- `notes.md`: real lab facts (OS versions, serials, port labels, open questions)
- `snapshots/`, `links.json`: written by `make gate` (live snapshots + `rackward links -json`)
- `scrub-map.json`: real→fake mapping used by `tools/scrub` (keep it: fixtures stay consistent across re-recordings)

Also local-only, in the repo root: `config.yaml`, the real config with your lab's IPs
(generic committed version: `config.example.yaml`).

Never copy files from here into `testdata/` without running them through the scrubber
(`make fixtures`).
