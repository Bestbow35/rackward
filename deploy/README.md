# deploy — M9 (decision 0018)
Rackward runs as a native binary under systemd (decision 0002).

- `rackward.service` — the systemd unit: user `rackward`, `/etc/rackward/config.yaml` + `rackward.env`,
  data in `/var/lib/rackward` (`StateDirectory`), `CAP_NET_RAW` for ICMP checks, systemd sandboxing.
- `install.sh` — root on any systemd host: binary (`--binary` or a release download checked against
  `SHA256SUMS`), user, config (kept if present), secrets, unit, start, wait for `/healthz`. A new install
  has no password: the first visit to the web page creates the admin account (decision 0027). Re-run to upgrade: the
  running binary is kept as `rackward.prev`, and a new version that isn't healthy after 30 tries is rolled back (the time it takes to change the database doesn't count, decision 0167)
  (`rackward rollback`: previous binary + pre-upgrade database, M19). `--uninstall [--purge]` to remove.
  The unit is embedded in it as a heredoc: `deploy_test.go` keeps it identical to `rackward.service`.
  `--allow-upgrades` (M26, decisions 0042 and 0164) adds the root helper for one-click upgrades, and is what turns them on:
  `rackward-upgrade.path` / `.service` run the installer's `--run-upgrade-request`, which installs only a
  newer official release (`upgrade_test.go` runs it against stand-ins).
- `proxmox-lxc.sh` — root on a Proxmox VE host: a Debian LXC (unprivileged, nesting on) with Rackward
  installed by `install.sh`. `--help` lists the options.
- `forward-guest-logs.sh` — root on a Proxmox VE host (decision 0021): every running Debian/Ubuntu container
  (`pct exec`) and VM with a working QEMU guest agent (`qm guest exec`) gets rsyslog (installed if missing) and
  `/etc/rsyslog.d/90-rackward.conf` sending to Rackward's syslog port; VMs without an answering agent get the
  agent option turned on and a to-do line. Never restarts a guest. `--skip IDS`. Safe to re-run.
- The container image (`../Dockerfile`, decision 0149) runs `rackward container` (decision 0150, `internal/container`): `serve`, watched, with the version
  before it put back when an update doesn't start.
- `make dist` puts the release files in `dist/` (with CHANGELOG.md); `.github/workflows/release.yml` publishes them on
  a `v*` tag, with the tag's CHANGELOG.md section as the release notes (no section, no release: decision 0034).
