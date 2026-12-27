package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// An install that ran a build of pull request 12 has the renaming column as migration 72, which a release uses for something
// else (decision 0142). It updates like any other and keeps its names, also when the missing tables were made by hand first.
func TestUpgradeFromTheRenameBuild(t *testing.T) {
	const byHand = `CREATE TABLE exposure_accepted (key TEXT PRIMARY KEY, level TEXT NOT NULL CHECK (level IN ('danger', 'warning')),
			target TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '', accepted_by TEXT NOT NULL DEFAULT '', accepted_at TEXT NOT NULL) WITHOUT ROWID;
		CREATE TABLE guest_fine_off (device_id TEXT PRIMARY KEY REFERENCES device (id) ON DELETE CASCADE, created_at TEXT NOT NULL) WITHOUT ROWID;`
	for name, extra := range map[string]string{
		"as it was left":           "",
		"tables made by hand":      byHand,
		"73 recorded by hand, too": byHand + `INSERT INTO goose_db_version (version_id, is_applied) VALUES (73, 1);`,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "rackward.db")
			unzipFixture(t, filepath.Join(releaseFixtures, "v1.22.0.db.gz"), path)
			db, err := sql.Open("sqlite", "file:"+path)
			must(t, err)
			var id, reported string
			must(t, db.QueryRow(`SELECT id, name FROM device WHERE source <> 'manual' ORDER BY id LIMIT 1`).Scan(&id, &reported))
			var schema int
			must(t, db.QueryRow(`SELECT max(version_id) FROM goose_db_version`).Scan(&schema))
			if schema != renameBuild-1 {
				t.Fatalf("the fixture has schema %d, want %d: the one the test build started from", schema, renameBuild-1)
			}
			_, err = db.Exec(`ALTER TABLE device ADD COLUMN reported_name TEXT NOT NULL DEFAULT '';
				UPDATE device SET reported_name = name WHERE source <> 'manual';
				INSERT INTO goose_db_version (version_id, is_applied) VALUES (72, 1);` + extra)
			must(t, err)
			_, err = db.Exec(`UPDATE device SET name = 'My own name' WHERE id = ?`, id)
			must(t, err)
			must(t, db.Close())
			before := rowCounts(t, path)

			s, err := Open(ctx, path, quiet())
			if err != nil {
				t.Fatalf("upgrade: %v", err)
			}
			defer func() { _ = s.Close() }()
			if v := s.SchemaVersion(); v != LatestSchema() {
				t.Errorf("schema %d, want %d", v, LatestSchema())
			}
			var mine, theirs string
			must(t, s.DB().QueryRow(`SELECT name, reported_name FROM device WHERE id = ?`, id).Scan(&mine, &theirs))
			if mine != "My own name" || theirs != reported {
				t.Errorf("the renamed device is %q (reported %q), want My own name (%q)", mine, theirs, reported)
			}
			var times int
			must(t, s.DB().QueryRow(`SELECT count(*) FROM goose_db_version WHERE version_id = 73`).Scan(&times))
			if times != 1 {
				t.Errorf("73 is recorded %d times", times)
			}
			after := rowCounts(t, path)
			for _, table := range []string{"exposure_accepted", "guest_fine_off"} {
				if _, ok := after[table]; !ok {
					t.Errorf("no table %s", table)
				}
			}
			if after["device"] != before["device"] || after["event"] != before["event"] {
				t.Errorf("rows went missing: %v → %v", before, after)
			}
		})
	}
}

// A release's own database at 72 isn't taken for the test build: 73 runs.
func TestSchema72OfAReleaseIsLeftAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rackward.db")
	unzipFixture(t, filepath.Join(releaseFixtures, "v1.23.0.db.gz"), path)
	db, err := sql.Open("sqlite", "file:"+path)
	must(t, err)
	_, err = db.Exec(`ALTER TABLE device DROP COLUMN reported_name; DELETE FROM goose_db_version WHERE version_id = 73`)
	must(t, err)
	must(t, db.Close())
	s, err := Open(context.Background(), path, quiet())
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	defer func() { _ = s.Close() }()
	var empty int
	must(t, s.DB().QueryRow(`SELECT count(*) FROM device WHERE source <> 'manual' AND name <> '' AND reported_name = ''`).Scan(&empty))
	if empty > 0 || s.SchemaVersion() != LatestSchema() {
		t.Errorf("schema %d, %d devices without their reported name", s.SchemaVersion(), empty)
	}
}
