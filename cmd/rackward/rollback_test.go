package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
		`,"at":"` + time.Now().UTC().Format(time.RFC3339) + `"}`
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

func copyTo(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, b, 0o600)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
