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
}

// BackupFile is where Open copies the database before migrating it, and
// BackupMeta the record of that copy.
func BackupFile(path string) string { return path + ".pre-upgrade" }

// BackupMeta is the JSON record next to the copy.
func BackupMeta(path string) string { return path + ".pre-upgrade.json" }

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
	for _, f := range []string{path + "-wal", path + "-shm"} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return copyFile(backup, path)
}

// Restore puts the pre-upgrade copy back over the database at path (the
// service must be stopped). It returns what was restored.
func Restore(path string) (*Backup, error) {
	b, err := ReadBackup(path)
	if err != nil {
		return nil, err
	}
	return b, restore(b.File, path)
}

// ReadBackup returns the record of the last pre-upgrade copy of path.
func ReadBackup(path string) (*Backup, error) {
	data, err := os.ReadFile(BackupMeta(path))
	if err != nil {
		return nil, fmt.Errorf("store: no pre-upgrade copy recorded: %w", err)
	}
	var b Backup
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("store: %s: %w", BackupMeta(path), err)
	}
	if _, err := os.Stat(b.File); err != nil {
		return nil, fmt.Errorf("store: the pre-upgrade copy is gone: %w", err)
	}
	return &b, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from) //nolint:gosec // G304: the database's own copy, next to it
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	tmp := to + ".restoring"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) //nolint:gosec // G304: see above
	if err != nil {
		return err
	}
	// Run as root (rackward rollback), keep the owner the service runs as.
	if fi, err := os.Stat(to); err == nil {
		keepOwner(tmp, fi)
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
	pending, err := p.HasPending(ctx)
	if err != nil {
		return "", fmt.Errorf("store: migrations: %w", err)
	}
	backup := ""
	if pending && from > 0 {
		if backup, err = s.copyBefore(ctx, path, from, log); err != nil {
			return "", err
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
	s.schema = v
	log.Debug("database ready", "schema_version", v)
	return "", nil
}

// copyBefore copies the database before a migration and records the copy.
func (s *Store) copyBefore(ctx context.Context, path string, from int64, log *slog.Logger) (string, error) {
	file := BackupFile(path)
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("store: pre-upgrade copy: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, file); err != nil {
		return "", fmt.Errorf("store: pre-upgrade copy: %w", err)
	}
	meta, _ := json.MarshalIndent(Backup{File: file, From: from, To: LatestSchema(), At: time.Now().UTC(), By: Version}, "", "  ")
	if err := os.WriteFile(BackupMeta(path), append(meta, '\n'), 0o600); err != nil {
		return "", fmt.Errorf("store: pre-upgrade copy: %w", err)
	}
	log.Info("copied the database before migrating it", "copy", file, "from_schema", from, "to_schema", LatestSchema())
	return file, nil
}

// Ping checks the database is reachable (used by /healthz).
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// DB exposes the handle for packages in this module's store layer and tests.
func (s *Store) DB() *sql.DB { return s.db }

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }
