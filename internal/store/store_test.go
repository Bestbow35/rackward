package store

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestOpenMigratesAndSetsPragmas(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nested", "dir", "rackward.db")

	s, err := Open(ctx, path, quiet())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	var n int
	if err := s.DB().QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='collector_run'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("collector_run table missing (n=%d, err=%v)", n, err)
	}

	var fk int
	var mode string
	if err := s.DB().QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Errorf("foreign_keys = %d (%v), want 1", fk, err)
	}
	if err := s.DB().QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Errorf("journal_mode = %q (%v), want wal", mode, err)
	}

	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO collector_run (collector, started_at, ok, counts) VALUES ('x', '2026-01-01T00:00:00Z', 1, '{"devices":3}')`); err != nil {
		t.Errorf("insert: %v", err)
	}
	if _, err := s.DB().ExecContext(ctx,
		`INSERT INTO collector_run (collector, started_at, counts) VALUES ('x', 'now', 'not json')`); err == nil {
		t.Error("counts must be rejected when not valid JSON")
	}
}

func TestReopenIsIdempotent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "p.db")
	for i := 0; i < 2; i++ {
		s, err := Open(ctx, path, quiet())
		if err != nil {
			t.Fatalf("Open #%d: %v", i+1, err)
		}
		if err := s.Ping(ctx); err != nil {
			t.Fatal(err)
		}
		s.Close()
	}
}
