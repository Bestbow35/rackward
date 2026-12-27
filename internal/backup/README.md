# internal/backup — M18 (decision 0033)
Judges what is protected. Pure: depends on `model` only; the caller passes the clock, `health.backup_max_age` and
when each thing was first seen.

- `Assess(infos, now, maxAge, firstSeen, ignored) → ([]Item, []Other)`: every `BackupInfo.Protect` target with the copies that
  count for it and a status, plus the copies nothing claims.
- Matching: a guest (`vm/…`, `ct/…`) counts copies of its device (same snapshot) from any system, and copies with the
  same target whose name agrees (a VMID is reused after a delete; when two listed guests share a target, a name is
  required). A dataset or path counts only its own system's copies.
- Statuses, by precedence: `failed` (newest attempt failed after the last good copy; newest copy failed verification),
  `ok` (good copy within max age), `stale`, `missing` (covered, but the job ran after it appeared without copying it),
  `pending` (covered, new, no run since), `missing` (covered, no copy, seen longer than max age), `local` (snapshots
  on the same pool only), `missing` (in no job). Stale, failed and missing count as unprotected.
- `Item.Ignored`: needs no backup by the user's word (`State.IgnoredBackups`, decision 0135): status as it is, never counted, flagged or an event.
- Check-ins (`checkin.go`, decision 0157): `CheckInState` (`waiting | ok | failed | late`), `CheckInDue`; `WithCheckIns` adds the ones that name a device as copies of it, good for
  as long as their own schedule says. Pass its result to `Assess`, never `State.Backups` alone. `Systems` lists what a restore can be tried from, `RestoreDue` when the next one is due.
- Used by diff (events) and the API (the Backups page).
