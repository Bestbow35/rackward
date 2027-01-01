// Package store owns the SQLite database. It is the only package that writes it.
package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // pure-Go SQLite driver, registers "sqlite"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Store wraps the database handle.
type Store struct {
	db     *sql.DB
	schema int64 // the schema version after migrating
	// gearIDs names a device's chosen model as gear (SetGearIDs); nil = not known.
	gearIDs func(model string) string
}

// extraMigrations are added to the embedded ones: only the upgradetest
// build uses it (a migration that fails, to test the restore).
var extraMigrations []*goose.Migration

// Backup is what Open saves before it migrates an existing database (M19,
// decision 0034): a copy at File, from schema From to To. `rackward
// rollback` puts it back.
type Backup struct {
	File string    `json:"file"`
	From int64     `json:"from_schema"`
	To   int64     `json:"to_schema"`
	At   time.Time `json:"at"`
	By   string    `json:"by,omitempty"` // the Rackward version that migrated
	// Unfinished: the migrations after the copy haven't all run (yet). install.sh waits while it is set (decision 0167).
	Unfinished bool `json:"unfinished,omitempty"`
}

// BackupFile is where Open copies the database before migrating it, and
// BackupMeta the record of that copy.
func BackupFile(path string) string { return path + ".pre-upgrade" }

// BackupMeta is the JSON record next to the copy.
func BackupMeta(path string) string { return path + ".pre-upgrade.json" }

// AsideFile is where Restore keeps the database it replaces (decision 0131).
func AsideFile(path string) string { return path + ".before-rollback" }

// ErrNewerSchema: a newer Rackward has migrated the database (decision 0131).
var ErrNewerSchema = errors.New("this database was last used by a newer version of Rackward")

// Version is the running Rackward version, recorded with a pre-upgrade
// copy. Set by main.
var Version = "dev"

// Open opens (creating if needed) the database at path and applies all pending
// migrations. Parent directories are created with 0750.
func Open(ctx context.Context, path string, log *slog.Logger) (*Store, error) {
	if path == "" {
		return nil, errors.New("store: empty database path")
	}
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("store: create directory: %w", err)
		}
	}

	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	// SQLite allows one writer at a time; a single connection avoids SQLITE_BUSY
	// between our own goroutines. Revisit (separate read pool) if reads contend in M3+.
	db.SetMaxOpenConns(1)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}

	s := &Store{db: db}
	backup, err := s.migrate(ctx, path, log)
	if err != nil {
		_ = db.Close()
		if backup != "" {
			// Put the database back as it was: the old binary can run on it.
			if rerr := restore(backup, path); rerr != nil {
				return nil, fmt.Errorf("%w; restoring the copy %s also failed: %w", err, backup, rerr)
			}
			finishUpgrade(path, log)
			log.Error("migration failed: the database was put back as it was before", "copy", backup, "err", err)
			return nil, fmt.Errorf("%w (the database was put back as it was; run the previous version, or `rackward rollback`)", err)
		}
		return nil, err
	}
	if err := s.indexLegacyNoteLinks(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// restore copies backup over path, dropping the WAL files of the failed run.
func restore(backup, path string) error {
	fi, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, f := range []string{path + "-wal", path + "-shm"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return copyFile(backup, path, fi)
}

// Restore puts the pre-upgrade copy back at path (the service must be
// stopped) and returns what was restored. The database that was there is kept
// as AsideFile, so nothing recorded since the upgrade is destroyed.
func Restore(path string) (*Backup, error) {
	b, err := ReadBackup(path)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	aside := AsideFile(path)
	for _, f := range []string{aside, aside + "-wal", aside + "-shm", path + "-shm"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("store: %w", err)
		}
	}
	// The WAL can hold commits the database file doesn't have yet: they stay together.
	move := func(from, to string) error {
		if err := os.Rename(from+"-wal", to+"-wal"); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return os.Rename(from, to)
	}
	if err := move(path, aside); err != nil {
		return nil, fmt.Errorf("store: setting the database aside: %w", err)
	}
	if err := copyFile(b.File, path, fi); err != nil {
		if merr := move(aside, path); merr != nil {
			return nil, fmt.Errorf("store: %w; the database is in %s: %w", err, aside, merr)
		}
		return nil, fmt.Errorf("store: %w", err)
	}
	if b.Unfinished { // it is over: the database is as it was before
		b.Unfinished = false
		_ = writeBackup(path, *b) // the database is back, and the next upgrade copies it again either way
	}
	return b, nil
}

// ReadBackup returns the record of the last pre-upgrade copy of path. The copy
// is always BackupFile(path): a file name in the record isn't followed.
func ReadBackup(path string) (*Backup, error) {
	data, err := os.ReadFile(BackupMeta(path))
	if err != nil {
		return nil, fmt.Errorf("store: no pre-upgrade copy recorded: %w", err)
	}
	var b Backup
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("store: %s: %w", BackupMeta(path), err)
	}
	b.File = BackupFile(path)
	fi, err := os.Lstat(b.File)
	if err != nil {
		return nil, fmt.Errorf("store: the pre-upgrade copy is gone: %w", err)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("store: %s is not a regular file", b.File)
	}
	return &b, nil
}

// copyFile puts a copy of from at to, in one step. owner is the file it
// replaces: run as root, the copy keeps that file's owner.
func copyFile(from, to string, owner os.FileInfo) error {
	in, err := os.OpenFile(from, os.O_RDONLY|syscall.O_NOFOLLOW, 0) //nolint:gosec // G304: the database's own copy, next to it
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	// A new file with a name nobody can prepare (O_EXCL): never one that is there already.
	out, err := os.CreateTemp(filepath.Dir(to), filepath.Base(to)+".restoring-*")
	if err != nil {
		return err
	}
	tmp := out.Name()
	defer func() { _ = os.Remove(tmp) }() // gone already once renamed
	if owner != nil {
		keepOwner(out, owner)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, to)
}

// FinishRestore undoes a Restore that was cut off after it had set the database aside: without it the next start would
// make a new, empty one. Only for a caller that knows a Restore had begun (decision 0150).
func FinishRestore(path string) error {
	aside := AsideFile(path)
	if _, err := os.Stat(path); err == nil {
		// Only the WAL was moved, or the copy is in place.
		if _, err := os.Stat(aside); !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	} else if err := os.Rename(aside, path); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if err := os.Rename(aside+"-wal", path+"-wal"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// SchemaVersion is the database's schema version (the newest migration applied).
func (s *Store) SchemaVersion() int64 { return s.schema }

// SchemaOf reads a database file's schema version without migrating it
// (`rackward rollback`, `rackward version`). 0 for a new or empty file.
func SchemaOf(ctx context.Context, path string) (int64, error) {
	if _, err := os.Stat(path); err != nil {
		return 0, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close() }()
	var v sql.NullInt64
	err = db.QueryRowContext(ctx, `SELECT max(version_id) FROM goose_db_version WHERE is_applied`).Scan(&v)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return 0, nil
		}
		return 0, err
	}
	return v.Int64, nil
}

// UISettingOf reads one UI setting from a database file without migrating
// it (check-config, M34). "" for a new file, an old schema or an unset key.
func UISettingOf(ctx context.Context, path, key string) (string, error) {
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return "", err
	}
	defer func() { _ = db.Close() }()
	var v string
	err = db.QueryRowContext(ctx, `SELECT value FROM ui_setting WHERE key = ?`, key).Scan(&v)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", nil
	case err != nil && strings.Contains(err.Error(), "no such table"):
		return "", nil
	}
	return v, err
}

// LatestSchema is the newest schema version this binary knows.
func LatestSchema() int64 {
	var newest int64
	entries, _ := fs.ReadDir(migrationFS, "migrations")
	for _, e := range entries {
		var n int64
		if _, err := fmt.Sscanf(e.Name(), "%d_", &n); err == nil && n > newest {
			newest = n
		}
	}
	for _, m := range extraMigrations {
		newest = max(newest, m.Version)
	}
	return newest
}

func dsn(path string) string {
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Set("_txlock", "immediate")
	return "file:" + path + "?" + q.Encode()
}

// migrate applies pending migrations. On a database that has a schema
// already, it first copies it (VACUUM INTO) and records the copy: the
// returned path, so Open can put it back if a migration fails.
func (s *Store) migrate(ctx context.Context, path string, log *slog.Logger) (string, error) {
	fsys, err := fs.Sub(migrationFS, "migrations")
	if err != nil {
		return "", fmt.Errorf("store: migrations: %w", err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, s.db, fsys, goose.WithGoMigrations(extraMigrations...))
	if err != nil {
		return "", fmt.Errorf("store: migrations: %w", err)
	}
	from, err := p.GetDBVersion(ctx)
	if err != nil {
		return "", fmt.Errorf("store: migration version: %w", err)
	}
	if newest := LatestSchema(); from > newest {
		return "", fmt.Errorf("store: %w (database schema %d, this version knows up to %d): start the newer version again; to go back to an older one, run `rackward rollback` with the newer version installed", ErrNewerSchema, from, newest)
	}
	pending, err := p.HasPending(ctx)
	if err != nil {
		return "", fmt.Errorf("store: migrations: %w", err)
	}
	backup := ""
	if pending && from > 0 {
		if backup, err = s.copyBefore(ctx, path, from, log); err != nil {
			return "", err
		}
		if err := s.adoptRenameBuild(ctx, from, log); err != nil {
			return backup, err
		}
	}
	results, err := p.Up(ctx)
	if err != nil {
		return backup, fmt.Errorf("store: migrate: %w", err)
	}
	for _, r := range results {
		log.Info("applied migration", "version", r.Source.Version, "file", r.Source.Path, "took", r.Duration)
	}
	v, err := p.GetDBVersion(ctx)
	if err != nil {
		return "", fmt.Errorf("store: migration version: %w", err)
	}
	if from > 0 {
		finishUpgrade(path, log)
	}
	s.schema = v
	log.Debug("database ready", "schema_version", v)
	return "", nil
}

// renameBuild is the schema a build of pull request 12 left: its migration 72 is what a release has as 73.
const renameBuild = 72

// adoptRenameBuild makes a database that ran a build of pull request 12 (renaming a device) the same as a release's
// (decision 0142): it has device.reported_name, recorded as 72, but not the tables of the release's 72. Those are added and
// 73 is recorded as done, which would otherwise fail on the column that is there. Any other database is left alone.
func (s *Store) adoptRenameBuild(ctx context.Context, from int64, log *slog.Logger) error {
	if from != renameBuild {
		return nil
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		renamed, err := exists(ctx, tx, `SELECT count(*) FROM pragma_table_info('device') WHERE name = 'reported_name'`)
		if err != nil {
			return fmt.Errorf("store: schema of a test build: %w", err)
		}
		if !renamed {
			return nil
		}
		sqlText, err := migrationFS.ReadFile("migrations/00072_accepted.sql")
		if err != nil {
			return fmt.Errorf("store: migrations: %w", err)
		}
		_, up, _ := strings.Cut(string(sqlText), "-- +goose Up")
		up, _, _ = strings.Cut(up, "-- +goose Down")
		// Somebody may have made the tables by hand already.
		up = strings.ReplaceAll(up, "CREATE TABLE ", "CREATE TABLE IF NOT EXISTS ")
		if _, err := tx.ExecContext(ctx, up); err != nil {
			return fmt.Errorf("store: tables a test build lacks: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (?, 1)`, renameBuild+1); err != nil {
			return fmt.Errorf("store: schema of a test build: %w", err)
		}
		log.Info("this database ran a test build of renaming devices: it now has what the release has, and keeps its names")
		return nil
	})
}

// copyBefore copies the database before a migration and records the copy. An
// upgrade that was cut off (a power cut, a crash) goes on where it was: the
// copy from before it stays, or there would be no way back (decision 0167).
func (s *Store) copyBefore(ctx context.Context, path string, from int64, log *slog.Logger) (string, error) {
	file := BackupFile(path)
	b := Backup{File: file, From: from, To: LatestSchema(), At: time.Now().UTC(), By: Version, Unfinished: true}
	if old, err := ReadBackup(path); err == nil && old.Unfinished && old.From < from {
		if v, err := SchemaOf(ctx, file); err == nil && v == old.From {
			b.From, b.At = old.From, old.At
			if err := writeBackup(path, b); err != nil {
				return "", err
			}
			log.Warn("the last upgrade of the database was cut off: going on with it", "copy", file, "from_schema", b.From, "at_schema", from, "to_schema", b.To)
			return file, nil
		}
	}
	// The record first: it never stands next to a copy that isn't whole.
	for _, f := range []string{BackupMeta(path), file} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("store: pre-upgrade copy: %w", err)
		}
	}
	_, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, file)
	if err == nil {
		err = syncFile(file) // SQLite doesn't: a power cut could leave half a copy
	}
	if err != nil {
		_ = os.Remove(file)
		return "", fmt.Errorf("store: pre-upgrade copy: %w", err)
	}
	if err := writeBackup(path, b); err != nil {
		return "", err
	}
	log.Info("copied the database before migrating it", "copy", file, "from_schema", from, "to_schema", b.To)
	return file, nil
}

// finishUpgrade records that the upgrade the copy was made for is over.
func finishUpgrade(path string, log *slog.Logger) {
	b, err := ReadBackup(path)
	if err != nil || !b.Unfinished {
		return
	}
	b.Unfinished = false
	if err := writeBackup(path, *b); err != nil {
		log.Warn("recording that the database is upgraded (tried again at the next start)", "err", err)
	}
}

// writeBackup writes the record of the copy, in one step and onto the disk.
func writeBackup(path string, b Backup) error {
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return fmt.Errorf("store: pre-upgrade copy: %w", err)
	}
	out, err := os.CreateTemp(filepath.Dir(path), filepath.Base(BackupMeta(path))+".new-*")
	if err != nil {
		return fmt.Errorf("store: pre-upgrade copy: %w", err)
	}
	defer func() { _ = os.Remove(out.Name()) }() // gone already once renamed
	_, err = out.Write(append(data, '\n'))
	if err = errors.Join(err, out.Sync(), out.Close()); err == nil {
		err = os.Rename(out.Name(), BackupMeta(path))
	}
	if err == nil {
		err = syncFile(filepath.Dir(path))
	}
	if err != nil {
		return fmt.Errorf("store: pre-upgrade copy: %w", err)
	}
	return nil
}

// syncFile puts what was written to a file, or a folder's names, onto the disk.
func syncFile(name string) error {
	f, err := os.Open(name) //nolint:gosec // G304: the database's folder or its own copy
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// Ping checks the database is reachable (used by /healthz).
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// DB exposes the handle for packages in this module's store layer and tests.
func (s *Store) DB() *sql.DB { return s.db }

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }
