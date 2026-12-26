# Release databases for the upgrade test

One file per release, `vX.Y.Z.db.gz`: the database that release's demo lab (`rackward serve --demo`) leaves after
100 seconds — about three scans, with the demo's notes, rack, floor plan, assets and power feeds seeded. Compacted
(`VACUUM INTO`) and gzipped. Demo data only: `10.10.0.0/16`, `02:00:00:…` MACs, invented names.

`TestUpgradeFromEveryRelease` (`internal/store/release_upgrade_test.go`) opens a copy of each one, which upgrades it
to the current schema, then checks that every table kept its rows and that devices, links, notes, racks, floor
plans, assets, power feeds and events still read back through the store. A migration that removes rows on purpose
says so in `upgradeDrops` there.

**At each release:** `make upgrade-fixture` writes `testdata/store/synthetic-releases/v$(cat VERSION).db.gz` from the version
being released; commit it with the release. Never regenerate an old one: it stands for what that release wrote.

The files up to v1.3.0 were made on 2026-12-02 by building each tag (`git archive vX.Y.Z`) and running its demo.
v1.3.1 and later come from `make upgrade-fixture` at release time.

Between v1.3.2 and v1.18.0 that was left out at most releases. On 2026-12-25 one was made, the same way as the first
ones, for every schema that had none: the last release with each schema.
