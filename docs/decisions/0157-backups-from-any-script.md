# 0157: Backups from any script, four backup programs, and trying a restore

**Status:** accepted, 2026-12-27 (owner)

## Context
Most homelab backups are a script (rsync, restic, Borg, rclone). Rackward knew them only through a status file somebody had to publish on a web server, and a script that no longer ran was
noticed after 8 days at best. Four backup programs with a web page were on Home only. And in the survey behind the plan more than a quarter had never tried a restore.

## Decision
- **A check-in link per script.** `GET` or `POST /checkin/<secret>/<exit code>`, so one line after the backup command says both "done" and "failed". The user sets how often it runs and how
  late it may be; a missing call is told once.
- **The secret is in the address,** unlike an API token (0055), because that is what a one-line call can carry. So it can do one thing only: note that this script ran. It is stored as a
  hash, shown once, replaceable, and left out of Rackward's request log. A reverse proxy's log may still hold it.
- **`HEAD` doesn't count.** Opening the link does, and the page says so.
- **The events are the ones there are:** `backup_failed` and `backup_missing`. Alerts already switched on tell about scripts too.
- **A check-in can name the machine it backs up.** A good run is then a copy of that guest, fresh for as long as its own schedule says, but at least `health.backup_max_age`.
- **After a start nothing is called missing for 10 minutes,** so calls that are being tried again can arrive.
- **Duplicati, Kopia, Backrest and UrBackup are sources.** What each lists "should have a copy" (`Protect`), so a job that stopped is told like a guest without a backup. They are read
  when health is due. The widgets on Home can borrow them.
- **What isn't needed isn't kept:** Duplicati's answer holds destinations' logins and jobs' passphrases. Fetch writes only the fields of its wire types, and takes logins out of addresses
  and error messages.
- **UrBackup's "ok" means recent, not successful.** When it says no, that is a warning with those words, not a failed run. Images count only where one was made.
- **Restore tests are written down by hand,** per source or script. `restore_test_due` comes 180 days after the last one, or after the system was first listed. Its topic is a recommended
  one.

## Consequences
- Migration `00081_backup_checkin.sql`, no new dependency.
- A file backup from inside a VM (Kopia, UrBackup) doesn't count as the VM's backup: it may hold one folder only. A check-in does, because the user says so.
- Kopia answers only with a token from its web page and the cookie that came with it (found on a real one, 2026-12-28: v1.26.0 couldn't read it). Both are read again each time.
- A run that fails altogether leaves nothing in Kopia, and Backrest gives no reason: the page says where to look.
- UrBackup's disk use isn't read: it needs one more right.
- No start signal, so no running time and no "still running".
