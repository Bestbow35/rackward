package store

import (
	"context"
	"testing"
	"time"
)

// A read of a service that is gone isn't stored, and a row goes with its service.
func TestAppVersions(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	res, err := s.db.ExecContext(ctx, `INSERT INTO service (name, port, source) VALUES ('Gitea', 3000, 'scan')`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	rows := []AppVersion{{ServiceID: id, App: "gitea", Version: "28.5.0", Since: now, ReadAt: now}, {ServiceID: id + 99, App: "gitea", Version: "1.0", ReadAt: now}}
	if _, err := s.SaveAppVersions(ctx, rows, nil, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.AppVersions(ctx)
	if err != nil || len(got) != 1 || got[0].Version != "28.5.0" || got[0].Port != 3000 || !got[0].Since.Equal(now) {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM service WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM app_version`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d rows left, %v", n, err)
	}
}
