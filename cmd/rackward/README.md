# cmd/rackward
Entry point. Subcommands (stdlib `flag`): `serve` (M0; runs the scheduler from M2), `version` (M0),
`probe <collector>` (M1), `links` (M1), `cycle` + `events` (M2), `hash-password` (M3), `catalog` (M4), `checks` (M5), `alerts` (M6), `serve --demo` + `check-config` (M9), `reset-login` (0027), `rollback` (M19), `dr` (M22).
Keep this thin: parse flags, load config, wire packages, run.

- `probe <name|kind> [-record dir] [-replay dir]` prints one collector's normalized snapshot.
  `-record` saves the raw responses (unscrubbed: keep them in `testdata/*/raw/` or `lab/`);
  `-replay` parses a recorded directory without contacting anything.
- `links [-json] [-save dir] [-snapshots dir] [-infra]` runs every enabled collector in parallel
  (each under `schedule.collector_timeout`), correlates, and prints one row per cable, plus
  guests, unresolved evidence and notes. Exit 1 if any collector failed.
- `cycle` runs one collection cycle into the database (`storage.path`) and prints its events;
  `events [-n 50]` lists the newest events. Both are for checking by hand until the UI (M3).
- `serve` (M3) wires the API: an SSE broker fed by the scheduler's `Publish`/`Done` hooks, `POST /api/scan`
  → `Trigger()`, and auth from `server.*`. In `auth: password` mode without `server.admin_password_hash` it
  starts in first-run setup: the first visitor creates the admin account in the UI (decision 0027), logged
  as a warning with the address.
- `dr [-pdf] [-o file]` (M22, decision 0037) writes the disaster-recovery document from the database, without the
  server (it's needed when the lab is down): Markdown, or a PDF with `-pdf`. `-o` writes the file mode 0600.
- `serve --demo` seeds the demo's power feeds (`demo.SeedPower`) and notes + credentials locations
  (`demo.SeedNotes`) once, after the first cycle, on a fresh demo database.
- `reset-login` deletes the account kept in the database (forgotten password and no recovery code); restart, then
  the UI asks again, or the config password applies again if there is one (decision 0044).
- `rollback` (M19, decisions 0034, 0131) puts back `<binary>.prev` (kept by install.sh) and, when that version doesn't know
  the database's schema (it is asked: `version`), the pre-upgrade copy; the database is kept as `.before-rollback`. As root, the
  database's part runs as the data folder's owner (the internal command `rollback-database`); stops / starts the unit unless `-no-service`; asks unless `-yes`. `version` also
  prints the newest database schema the binary knows.
- `hash-password [-cost 10]` reads a password (prompted twice without echo on a terminal, else one line
  from stdin) and prints its bcrypt hash for `server.admin_password_hash`.
- `catalog info | update [-ref]` (M4): show the faceplate catalog in use; download the latest device-type
  library (git, sparse) into `<data>/catalog/` as an overlay. `serve` builds the faceplate resolver with the
  overlay, `<data>/faceplates` (or `faceplates.dir`) hint files, and the online fetcher when `faceplates.online`.
- `alerts [list] [-n 20]` (M6) lists incidents and what was sent; `alerts test <target>` sends a test
  message to a target from `alerts.targets`. `serve` builds the alert loop (`newAlertLoop`: each target URL's
  service must be one shoutrrr knows) and feeds it both loops' events, cycles and check rounds (decision 0013).
- `media [-record dir] [-replay dir] [-pipeline]` (M6b) reads every media app (config + added in the UI) once (or replays a
  recording) and prints what was read, or with `-pipeline` the stages, edges and requests. `serve` runs the media
  loop (`newMediaLoop`) when `media.apps` is set; its events feed the live stream and the alert engine.
- `serve` loads the secret key (`secret.key` next to the database, or `RACKWARD_SECRET_KEY`) for media apps
  added in the UI, and always runs the media loop, so apps added there are read from the next round (decision 0014).
- `serve` and `cycle` read collectors from the sources catalog (`newSources`: config.yaml + sources added on the
  Sources page, decision 0015); `probe` and `links` (gate tooling) use config.yaml only. Alert targets added on
  the Alerts page are merged with `alerts.targets`.
- `serve --demo` (also `rackward --demo`, M9, decision 0018) runs `runServer` on the built-in fake lab
  (`internal/demo`): its own config (`demo.Config`), a temporary database (`-data DIR` keeps one), no login,
  `127.0.0.1:8080` (`-listen`). The lab's collectors replace the sources catalog, and the check loop's
  `RunCheck` / `Discoverer` answer from the lab, so nothing on the network is contacted. `serve -listen`
  also overrides `server.listen` for a normal config.
- `check-config [-ready]` (M9) loads a config the way `serve` does and prints `ok`, `auth`, `password
  set|missing` (password mode), `listen`, `storage`, `sources` and each `warning` as `key value` lines;
  `-ready` also fails when `serve` would refuse to start. `deploy/install.sh` reads these instead of parsing YAML.
