# Duplicati, Kopia, Backrest, UrBackup (decision 0157)

Written by hand after each program's own source (their wire types), not captured from a running one:

- `duplicati/`: `GET /api/v1/backups` and `/api/v1/notifications` as Rackward keeps them (no settings, no login in the address):
  one job fine, one that finished with a warning, one that failed after a good run, one switched off, one by hand that never ran.
- `kopia/`: `GET /api/v1/sources`: a daily folder, one with files it couldn't read, one another machine sends, one without a snapshot yet.
- `backrest/`: `GetSummaryDashboard`: a good plan, one whose last run failed, one that never ran.
- `urbackup/`: `/x?a=status`: a computer in order, one with old backups, one without images, one turned away, one being deleted.
