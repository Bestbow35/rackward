package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

// rollback swaps the binaries and puts back the pre-upgrade database copy
// when the upgrade migrated it.
func TestRollback(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db := filepath.Join(dir, "rackward.db")
	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("storage: { path: "+db+" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, db, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	schema := st.SchemaVersion()
	_ = st.Close()
	// What an upgrade leaves: a copy at schema-1 and its record.
	if err := copyTo(db, store.BackupFile(db)); err != nil {
		t.Fatal(err)
	}
	meta := `{"file":"` + store.BackupFile(db) + `","from_schema":` + itoa(schema-1) + `,"to_schema":` + itoa(schema) +
		`,"at":"` + time.Now().UTC().Format(time.RFC3339) + `","by":"` + version + `"}`
	if err := os.WriteFile(store.BackupMeta(db), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "rackward")
	_ = os.WriteFile(bin, []byte("new"), 0o700)
	_ = os.WriteFile(bin+".prev", []byte("old"), 0o700)

	var out, errb bytes.Buffer
	if code := rollback(ctx, []string{"-config", cfg, "-binary", bin}, strings.NewReader("n\n"), &out, &errb); code != 1 {
		t.Fatalf("answered no: code %d", code)
	}
	if b, _ := os.ReadFile(bin); string(b) != "new" {
		t.Fatal("changed something after no")
	}
	out.Reset()
	if code := rollback(ctx, []string{"-config", cfg, "-binary", bin, "-yes", "-no-service"}, nil, &out, &errb); code != 0 {
		t.Fatalf("code %d: %s %s", code, out.String(), errb.String())
	}
	if b, _ := os.ReadFile(bin); string(b) != "old" {
		t.Errorf("binary = %q", b)
	}
	if b, _ := os.ReadFile(bin + ".failed"); string(b) != "new" {
		t.Errorf("failed binary = %q", b)
	}
	if !strings.Contains(out.String(), "is lost") {
		t.Errorf("didn't warn about lost changes: %s", out.String())
	}
	// No .prev left: nothing to roll back to.
	if code := rollback(ctx, []string{"-config", cfg, "-binary", bin, "-yes", "-no-service"}, nil, &out, &errb); code != 1 ||
		!strings.Contains(errb.String(), "no previous version") {
		t.Errorf("second rollback: %d %s", code, errb.String())
	}
}

// The copy from an earlier upgrade stays when the last one didn't change the
// schema: rolling that one back keeps the database (decision 0131).
func TestRollbackKeepsTheDatabaseOfAnUpgradeWithoutMigration(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T, by, prev string) (db, bin string, args []string) {
		dir := t.TempDir()
		db = filepath.Join(dir, "rackward.db")
		st, err := store.Open(ctx, db, quietLog())
		if err != nil {
			t.Fatal(err)
		}
		schema := st.SchemaVersion()
		if err := copyTo(db, store.BackupFile(db)); err != nil {
			t.Fatal(err)
		}
		if _, err := st.DB().Exec(`INSERT INTO setting (key, value) VALUES ('since', 'yes')`); err != nil {
			t.Fatal(err)
		}
		_ = st.Close()
		meta := `{"from_schema":` + itoa(schema-1) + `,"to_schema":` + itoa(schema) + `,"by":"` + by + `"}`
		cfg := filepath.Join(dir, "config.yaml")
		bin = filepath.Join(dir, "rackward")
		for f, text := range map[string]string{store.BackupMeta(db): meta, cfg: "storage: { path: " + db + " }\n", bin: "new",
			bin + ".prev": strings.ReplaceAll(prev, "SCHEMA", itoa(schema))} {
			if err := os.WriteFile(f, []byte(text), 0o700); err != nil { //nolint:gosec // G306: a script to run
				t.Fatal(err)
			}
		}
		return db, bin, []string{"-config", cfg, "-binary", bin, "-yes", "-no-service"}
	}
	hasSince := func(t *testing.T, db string) bool {
		st, err := store.Open(ctx, db, quietLog())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = st.Close() }()
		_, ok, _ := st.Setting(ctx, "since")
		return ok
	}
	for _, c := range []struct {
		name, by, prev string
		kept           bool
	}{
		{"the previous version knows the schema", version, "#!/bin/sh\necho 'rackward v1 (built x, database schema SCHEMA)'\n", true},
		{"the previous version is older than the schema", "v0.9.0", "#!/bin/sh\necho 'rackward v1 (built x, database schema 3)'\n", false},
		{"it doesn't say, an earlier upgrade made the copy", "v0.9.0", "not a program", true},
		{"it doesn't say, this version made the copy", version, "not a program", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			db, _, args := setup(t, c.by, c.prev)
			var out, errb bytes.Buffer
			if code := rollback(ctx, args, nil, &out, &errb); code != 0 {
				t.Fatalf("code %d: %s %s", code, out.String(), errb.String())
			}
			if got := hasSince(t, db); got != c.kept {
				t.Errorf("database kept = %v, want %v\n%s", got, c.kept, out.String())
			}
			if !c.kept && !hasSince(t, store.AsideFile(db)) {
				t.Error("the replaced database wasn't kept aside")
			}
		})
	}
}

// Run as root, the database's part runs as the data folder's owner.
func TestRollbackDatabaseOwner(t *testing.T) {
	fi, err := os.Stat(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if c := ownerOf(fi, 1000); c != nil {
		t.Errorf("not root: %+v", c)
	}
	if uid := os.Getuid(); uid != 0 {
		if c := ownerOf(fi, 0); c == nil || int(c.Uid) != uid {
			t.Errorf("root, somebody else's folder: %+v", c)
		}
	}
	var out, errb bytes.Buffer
	if code := rollbackDatabase(context.Background(), []string{filepath.Join(t.TempDir(), "none.db")}, &out, &errb); code != 0 ||
		!strings.Contains(out.String(), `"schema":0`) {
		t.Errorf("no database: %d %s %s", code, out.String(), errb.String())
	}
	if code := rollbackDatabase(context.Background(), nil, &out, &errb); code != 2 {
		t.Errorf("no arguments: %d", code)
	}
}

// As root, for real: the database's part runs as the data folder's owner,
// who can't be led out of the folder by a link. CI runs it (ci.yml):
//
//	go test -c -o rollback.test ./cmd/rackward && sudo RACKWARD_TEST_BINARY=$PWD/rackward ./rollback.test -test.run AsRoot -test.v
func TestRollbackAsRoot(t *testing.T) {
	bin := os.Getenv("RACKWARD_TEST_BINARY")
	if os.Geteuid() != 0 || bin == "" {
		t.Skip("needs root and RACKWARD_TEST_BINARY")
	}
	const owner = 65534 // nobody
	ctx := context.Background()
	dir, err := os.MkdirTemp("", "rackward-rollback-") // t.TempDir is closed to others
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	exe, data := filepath.Join(dir, "rackward"), filepath.Join(dir, "data")
	db := filepath.Join(data, "rackward.db")
	if err := errors.Join(os.Chmod(dir, 0o755), os.Mkdir(data, 0o700), copyTo(bin, exe), os.Chmod(exe, 0o755)); err != nil { //nolint:gosec // G302: others run it
		t.Fatal(err)
	}
	old := thisProgram
	thisProgram = func() (string, error) { return exe, nil }
	t.Cleanup(func() { thisProgram = old })

	st, err := store.Open(ctx, db, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	schema := st.SchemaVersion()
	_ = st.Close()
	if err := errors.Join(copyTo(db, store.BackupFile(db)), os.WriteFile(store.BackupMeta(db),
		[]byte(`{"from_schema":`+itoa(schema-1)+`,"to_schema":`+itoa(schema)+`,"by":"v9"}`), 0o600)); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(data, "*"))
	for _, f := range append(files, data) {
		if err := os.Chown(f, owner, owner); err != nil {
			t.Fatal(err)
		}
	}
	in, err := onDatabase(ctx, db, false)
	if err != nil || in.Schema != schema || !in.Copy || in.By != "v9" {
		t.Fatalf("read as the owner: %+v %v", in, err)
	}
	if _, err := onDatabase(ctx, db, true); err != nil {
		t.Fatalf("restored as the owner: %v", err)
	}
	for _, f := range []string{db, store.AsideFile(db)} {
		fi, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		if uid := fi.Sys().(*syscall.Stat_t).Uid; uid != owner {
			t.Errorf("%s belongs to uid %d", f, uid)
		}
	}
	// The owner's link to a file of root's: root would read it, the owner can't.
	secret := filepath.Join(dir, "secret")
	if err := errors.Join(os.WriteFile(secret, []byte("root only"), 0o600), os.Remove(db), os.Symlink(secret, db)); err != nil {
		t.Fatal(err)
	}
	if in, err := onDatabase(ctx, db, false); err == nil {
		t.Errorf("read root's file through a link: %+v", in)
	}
}

// "rackward rollback" on an installed host, as the docs say it: no config in
// the current folder, secrets the shell doesn't have.
func TestRollbackFindsTheInstalledDatabase(t *testing.T) {
	dir := t.TempDir()
	oldCfg, oldData := installedConfig, installedData
	t.Cleanup(func() { installedConfig, installedData = oldCfg, oldData })
	installedConfig, installedData = filepath.Join(dir, "etc.yaml"), filepath.Join(dir, "lib")
	t.Chdir(t.TempDir())
	if _, err := rollbackDB("config.yaml"); err == nil {
		t.Error("no config anywhere, no error")
	}
	cfg := "collectors:\n  proxmox:\n    - name: a\n      token_secret: ${RACKWARD_NOT_IN_THIS_SHELL}\nstorage:\n  path: /srv/r.db\n"
	if err := os.WriteFile(installedConfig, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if db, err := rollbackDB("config.yaml"); err != nil || db != "/srv/r.db" {
		t.Errorf("installed: %q %v", db, err)
	}
	_ = os.WriteFile(installedConfig, []byte("server: {}\n"), 0o600)
	if db, err := rollbackDB(installedConfig); err != nil || db != filepath.Join(installedData, "data/rackward.db") {
		t.Errorf("installed, no path: %q %v", db, err)
	}
	// A config in the current folder, or one named, wins.
	_ = os.WriteFile("config.yaml", []byte("storage: { path: here.db }\n"), 0o600)
	if db, err := rollbackDB("config.yaml"); err != nil || db != "here.db" {
		t.Errorf("here: %q %v", db, err)
	}
}

func copyTo(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, b, 0o600)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
