# internal/collector/backupfile — M18 (decision 0033)
Kind `backup_status`: a JSON file a backup script writes, read over HTTP(S) (optional basic auth, 20 s) or from a
`file://` path on the Rackward host. Capped at 32 MB. Raw file: `status.json`.

The shape decides how it's read:
- **restic** `restic snapshots --json` (a JSON array): the newest snapshot per host and set of paths is a copy
  (`host/<name>`), its count and `summary.total_bytes_processed`.
- **Borg** `borg list --json` / `borg info --json` (`archives` + `repository`): per host when archives name one, else
  per repository (`path/<location>`); zoneless times are the Rackward host's.
- **Rackward** `{"rackward_backup_status": 1, "jobs": [...]}`: each job (name, host, paths, tool, dest, schedule,
  last_run, status ok|warning|failed, error, last_success, next_run, size; RFC 3339 times), so a script can report a
  failure (`backup_failed`); a job with a host is also that host's copy.

Repositories themselves (restic's REST server, Borg over SSH) aren't read: their content is encrypted and reading it
needs the repository password. Fixtures: `testdata/backup_status/{restic,borg,rackward}`.
