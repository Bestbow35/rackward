# Backup status files (M18)

Written by hand in the shapes the tools print (no restic or Borg in the lab):

- `restic/status.json`: `restic snapshots --json` (restic 0.17, with `summary`):
  two hosts, one with two path sets.
- `borg/status.json`: `borg info --json` with archives that name their host.
- `rackward/status.json`: Rackward's own format, one job failed.
