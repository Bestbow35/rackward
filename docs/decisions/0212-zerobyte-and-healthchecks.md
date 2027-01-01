# 0212: Zerobyte and Healthchecks on the Backups page

**Status:** accepted, 2027-01-01 (owner)

## Context
Two more places where homelab backups are kept track of: Zerobyte, a web page for restic, and Healthchecks, which many scripts call when they finish. Both were cards on Home only. They fit
what decision 0157 built for Duplicati and the others: a list of jobs, the newest copy of each, and that each should have one.

## Decision
- **Two more kinds in `backupapps`,** read when health is due, with the same statuses and events (`backup_failed`, `backup_missing`).
- **A Zerobyte mirror is a job of its own.** It can fail while the backup is fine, and it is often the copy that is somewhere else.
- **After a run that wasn't good, the newest snapshot says when the last good copy was made.** Zerobyte's list has only the last run. All those reads together get 15 seconds: the
  repository may be far away, or be the reason for the failure.
- **Healthchecks' own judgement counts.** It knows each job's schedule, so a check that is down is a failed run, also when the job just didn't call. When it went down tells which of the two it was.
- **Only the read-only key is taken.** The full key can change checks, and with it each answer holds the ping addresses, which are secrets.
- **A tag limits it to backups,** because a project usually watches other jobs too. It is optional: without it every check is listed.
- **A good copy may get as old as the job's own schedule allows** (`MaxAgeMin`), so a monthly job isn't too old after 8 days.

## Consequences
- No migration, no new event or dependency.
- Zerobyte has no read-only key, and another account doesn't see the backups: the key can do what its owner can. Rackward's HTTP client lets only GET out.
- A job that runs monthly and has never run is *No backup* after `health.backup_max_age`: neither program tells since when it has been waiting. *Ignore* it until then.
- Rackward's own check-in links (0157) stay: they need no other program.
