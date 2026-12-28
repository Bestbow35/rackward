package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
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
	if err != nil || b.From != base || b.To != base+2 || b.Unfinished {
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

// An upgrade that is cut off between two migrations (a power cut, a crash)
// goes on at the next start, and the copy from before it stays the way back
// (decision 0167).
func TestCutOffUpgradeKeepsTheFirstCopy(t *testing.T) {
	ctx := context.Background()
	const env = "RACKWARD_TEST_CUT_OFF"
	if os.Getenv(env) != "" { // the process that is cut off, in the database's folder
		withExtra(t, goose.NewGoMigration(LatestSchema()+1, addTable("zz_one"), nil),
			goose.NewGoMigration(LatestSchema()+2, &goose.GoFunc{RunTx: func(context.Context, *sql.Tx) error { os.Exit(7); return nil }}, nil))
		_, _ = Open(ctx, "p.db", quiet())
		os.Exit(1)
	}
	path := filepath.Join(t.TempDir(), "p.db")
	s, err := Open(ctx, path, quiet())
	must(t, err)
	base := s.SchemaVersion()
	must(t, s.Close())

	cmd := exec.Command(os.Args[0], "-test.run=^TestCutOffUpgradeKeepsTheFirstCopy$") //nolint:gosec,noctx // G204: this test itself
	cmd.Dir, cmd.Env = filepath.Dir(path), append(os.Environ(), env+"=1")
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 7 {
		t.Fatalf("the upgrade wasn't cut off: %v\n%s", err, out)
	}
	if v, err := SchemaOf(ctx, path); err != nil || v != base+1 {
		t.Fatalf("cut off at schema %d %v, want %d", v, err, base+1)
	}
	if b, err := ReadBackup(path); err != nil || b.From != base || !b.Unfinished {
		t.Fatalf("record after the cut = %+v %v", b, err)
	}
	// What install.sh looks for.
	if raw, _ := os.ReadFile(BackupMeta(path)); !strings.Contains(string(raw), `"unfinished": true`) {
		t.Errorf("record: %s", raw)
	}

	one, two := goose.NewGoMigration(base+1, addTable("zz_one"), nil), goose.NewGoMigration(base+2, addTable("zz_two"), nil)
	withExtra(t, one, two)
	if got := tables(t, path); got != "zz_one,zz_two" {
		t.Errorf("tables after going on = %q", got)
	}
	if b, err := ReadBackup(path); err != nil || b.From != base || b.To != base+2 || b.Unfinished {
		t.Errorf("record after going on = %+v %v", b, err)
	}
	if v, err := SchemaOf(ctx, BackupFile(path)); err != nil || v != base {
		t.Errorf("the copy has schema %d %v, want %d: no way back", v, err, base)
	}

	// The next upgrade makes a copy of its own.
	withExtra(t, one, two, goose.NewGoMigration(base+3, addTable("zz_three"), nil))
	if got := tables(t, path); got != "zz_one,zz_three,zz_two" {
		t.Errorf("tables after the next upgrade = %q", got)
	}
	if v, err := SchemaOf(ctx, BackupFile(path)); err != nil || v != base+2 {
		t.Errorf("the next upgrade's copy has schema %d %v, want %d", v, err, base+2)
	}
}

// Cut off before the first migration, the database may have been used by the
// version before since: it is copied again. A record left as unfinished is
// put right at the next start.
func TestUnfinishedRecord(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "p.db")
	s, err := Open(ctx, path, quiet())
	must(t, err)
	base := s.SchemaVersion()
	_, err = s.db.ExecContext(ctx, `VACUUM INTO ?`, BackupFile(path))
	must(t, err)
	_, err = s.db.Exec(`INSERT INTO setting (key, value) VALUES ('later', 'yes')`)
	must(t, err)
	must(t, s.Close())
	left := Backup{File: BackupFile(path), From: base, To: base + 1, Unfinished: true}
	must(t, writeBackup(path, left))

	withExtra(t, goose.NewGoMigration(base+1, addTable("zz_one"), nil))
	tables(t, path)
	b, err := Restore(path)
	if err != nil || b.From != base {
		t.Fatalf("restore = %+v %v", b, err)
	}
	withExtra(t)
	s, err = Open(ctx, path, quiet())
	must(t, err)
	if v, ok, _ := s.Setting(ctx, "later"); !ok || v != "yes" {
		t.Error("the old copy was used: what was written after it is lost")
	}
	must(t, s.Close())

	must(t, writeBackup(path, left))
	s, err = Open(ctx, path, quiet())
	must(t, err)
	must(t, s.Close())
	if b, err := ReadBackup(path); err != nil || b.Unfinished {
		t.Errorf("still unfinished: %+v %v", b, err)
	}
	if left, _ := filepath.Glob(path + "*.new-*"); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}
