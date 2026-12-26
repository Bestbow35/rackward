# internal/health — M7
Grades health items (disks, pools, storage, backups) against the `health:` thresholds (decision 0016).
Pure: no I/O; the caller passes the clock. Called by the scheduler on every snapshot before correlation
(and by `rackward probe`).

- `Grade(items, rules, now)` only ever **raises** a status: the collector's verdict (pool DEGRADED,
  SMART FAILED, failed backup) is kept, and a threshold adds a reason: used ≥ `storage_warn` /
  `storage_degraded`, endurance left ≤ `life_left_warn`, last scrub older than `scrub_max_age`, last good
  backup older than `backup_max_age` (or none); a certificate (M11) with `cert_warn` / `cert_degraded` left, or a
  fifth / a twelfth of its lifetime if less (`CertLimits`), or expired. Idempotent.
- `FromZFS(state)`: ONLINE → ok, empty → unknown, anything else → degraded (shared by both collectors).
- `Summary`, `Label`, `Age`: the wording events and the UI use.
- `FullIn`, `FullWhy`, `IsFullIn` (`full.go`, decision 0133): the words for when something will be full. The warning itself is
  raised in `diff/fill.go`, which has the stored days (`health.full_within`).
