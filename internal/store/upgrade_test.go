package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

func withExtra(t *testing.T, ms ...*goose.Migration) {
	t.Helper()
	old := extraMigrations
	extraMigrations = ms
	t.Cleanup(func() { extraMigrations = old })
}

func addTable(name string) *goose.GoFunc {
	return &goose.GoFunc{RunTx: func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TABLE `+name+` (x TEXT)`)
		return err
	}}
}

func tables(t *testing.T, path string) string {
	t.Helper()
	s, err := Open(context.Background(), path, quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	var names []string
	rows, err := s.DB().Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name LIKE 'zz_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var n string
		_ = rows.Scan(&n)
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(names, ",")
}

// An upgrade whose migration fails leaves the database as it was before
// (M19): the earlier migrations of the same upgrade are undone too.
func TestFailedMigrationRestoresTheDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "p.db")
	s, err := Open(ctx, path, quiet())
	if err != nil {
		t.Fatal(err)
	}
	base := s.SchemaVersion()
	if base != LatestSchema() || base < 27 {
		t.Fatalf("schema %d, latest %d", base, LatestSchema())
	}
	if _, err := s.DB().Exec(`INSERT INTO setting (key, value) VALUES ('kept', 'yes')`); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if _, err := os.Stat(BackupFile(path)); !errors.Is(err, os.ErrNotExist) {
		t.Error("a new database needs no pre-upgrade copy")
	}

	withExtra(t, goose.NewGoMigration(base+1, addTable("zz_one"), nil),
		goose.NewGoMigration(base+2, &goose.GoFunc{RunTx: func(context.Context, *sql.Tx) error { return errors.New("deliberate") }}, nil))
	if _, err := Open(ctx, path, quiet()); err == nil || !strings.Contains(err.Error(), "put back as it was") {
		t.Fatalf("open = %v", err)
	}
	if v, err := SchemaOf(ctx, path); err != nil || v != base {
		t.Errorf("schema after the failed upgrade = %d %v, want %d", v, err, base)
	}
	b, err := ReadBackup(path)
	if err != nil || b.From != base || b.To != base+2 {
		t.Errorf("backup = %+v %v", b, err)
	}

	// The fixed upgrade: migrates, keeps a copy; rollback puts it back.
	withExtra(t, goose.NewGoMigration(base+1, addTable("zz_one"), nil))
	if got := tables(t, path); got != "zz_one" {
		t.Errorf("tables after upgrade = %q", got)
	}
	if v, _ := SchemaOf(ctx, path); v != base+1 {
		t.Errorf("schema = %d", v)
	}
	if b, err := Restore(path); err != nil || b.From != base {
		t.Fatalf("restore = %+v %v", b, err)
	}
	if v, _ := SchemaOf(ctx, path); v != base {
		t.Errorf("schema after rollback = %d", v)
	}
	withExtra(t)
	s, err = Open(ctx, path, quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if v, ok, _ := s.Setting(ctx, "kept"); !ok || v != "yes" {
		t.Error("data written before the upgrade was lost")
	}
}

// A database a newer version has migrated isn't opened (decision 0131).
func TestNewerDatabaseIsRefused(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "p.db")
	withExtra(t, goose.NewGoMigration(LatestSchema()+1, addTable("zz_newer"), nil))
	if got := tables(t, path); got != "zz_newer" {
		t.Fatalf("tables = %q", got)
	}
	withExtra(t)
	if _, err := Open(ctx, path, quiet()); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("open = %v, want ErrNewerSchema", err)
	}
	if v, err := SchemaOf(ctx, path); err != nil || v != LatestSchema()+1 {
		t.Errorf("the database was changed: schema %d %v", v, err)
	}
}

// The data folder belongs to the service's user: a prepared link or record
// can't lead the restore to another file (decision 0131).
func TestRestoreFollowsNothingInTheDataFolder(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	path := filepath.Join(dir, "p.db")
	victim, secret := filepath.Join(outside, "victim"), filepath.Join(outside, "secret")
	for f, text := range map[string]string{path: "now", BackupFile(path): "copy", victim: "untouched", secret: "secret",
		BackupMeta(path): `{"file":"` + secret + `","from_schema":1,"to_schema":2}`} {
		if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	must(t, os.Symlink(victim, path+".restoring"))
	if _, err := Restore(path); err != nil {
		t.Fatal(err)
	}
	for f, want := range map[string]string{path: "copy", AsideFile(path): "now", victim: "untouched"} {
		if got, err := os.ReadFile(f); err != nil || string(got) != want {
			t.Errorf("%s = %q %v, want %q", filepath.Base(f), got, err, want)
		}
	}
	// The copy itself a link: refused, and the database stays.
	must(t, os.Remove(BackupFile(path)))
	must(t, os.Symlink(secret, BackupFile(path)))
	if _, err := Restore(path); err == nil {
		t.Error("a link was restored as the copy")
	}
	if got, _ := os.ReadFile(path); string(got) != "copy" {
		t.Errorf("the database changed: %q", got)
	}
}
