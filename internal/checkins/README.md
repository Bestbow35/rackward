# internal/checkins (decision 0157)
The check-in links of people's own scripts, and the reminders to try a restore.

- `Watch.Hit(secret, exit code)`: a script called. A failed run raises `backup_failed`, at most once per half an interval while it keeps failing.
- `Watch.Run`: from 10 minutes after the start, every minute `CheckLate` (`backup_missing`, once per missed call) and every hour `CheckRestores` (`restore_test_due`, once per test).
- `Late` and `Restores` are pure. What is late, and what a restore can be tried from, is `internal/backup`'s to say.
- `Hash` is all that is stored of a link.
