package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
)

func TestUsers(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "u.db"), quiet())
	must(t, err)
	defer func() { _ = s.Close() }()
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

	id, err := s.AddUser(ctx, User{Username: "monitoring", Role: RoleViewer, Enabled: true, Created: now, By: "admin"})
	must(t, err)
	if _, err := s.AddUser(ctx, User{Username: "Monitoring", Role: RoleViewer, Created: now}); !errors.Is(err, ErrExists) {
		t.Errorf("the same name in capitals: %v", err)
	}
	u, err := s.UserByName(ctx, "MONITORING")
	if err != nil || u.ID != id || !u.Enabled || u.Stay || u.LastLogin != nil || !u.Created.Equal(now) || u.By != "admin" {
		t.Fatalf("user = %+v, %v", u, err)
	}
	must(t, s.TouchUserLogin(ctx, id, now))
	u.Username, u.PasswordHash, u.Enabled, u.Stay, u.Role = "wall", "hash", false, true, RoleAdmin
	must(t, s.UpdateUser(ctx, u))
	u, err = s.User(ctx, id)
	if err != nil || u.Username != "wall" || u.PasswordHash != "hash" || u.Enabled || !u.Stay || u.LastLogin == nil {
		t.Errorf("after the change: %+v, %v", u, err)
	}
	if u.Role != RoleAdmin {
		t.Errorf("made an admin, and is %q", u.Role)
	}
	u.Role = RoleViewer
	must(t, s.UpdateUser(ctx, u))

	// Tokens and sessions say whose they are, and whether that user is off.
	_, err = s.CreateToken(ctx, APIToken{Name: "mine", Scopes: []string{"read"}, Created: now}, "admin-hash")
	must(t, err)
	_, err = s.CreateToken(ctx, APIToken{Name: "theirs", Scopes: []string{"read"}, Created: now, UserID: id}, "user-hash")
	must(t, err)
	if x, err := s.TokenByHash(ctx, "user-hash"); err != nil || x.UserID != id || x.User != "wall" || x.UserRole != RoleViewer || !x.UserOff {
		t.Errorf("the user's token: %+v, %v", x, err)
	}
	if x, err := s.TokenByHash(ctx, "admin-hash"); err != nil || x.UserID != 0 || x.User != "" || x.UserOff {
		t.Errorf("the admin's token: %+v, %v", x, err)
	}
	for h, user := range map[string]int64{"a": 0, "b": 0, "c": id, "d": id} {
		must(t, s.SaveLoginSession(ctx, LoginSession{Hash: h, Cred: "x", Expires: now.Add(time.Hour), UserID: user}))
	}
	must(t, s.DeleteLoginSessionsExcept(ctx, 0, "a"))
	left, err := s.LoginSessions(ctx, now)
	if err != nil || len(left) != 3 {
		t.Errorf("ending the admin's other session touched a user's: %+v, %v", left, err)
	}

	// Deleting the user takes theirs along, and hands nothing to the admin.
	must(t, s.DeleteUser(ctx, id))
	if _, err := s.TokenByHash(ctx, "user-hash"); !errors.Is(err, ErrNoToken) {
		t.Errorf("a deleted user's token: %v", err)
	}
	if toks, _ := s.Tokens(ctx); len(toks) != 1 || toks[0].Name != "mine" {
		t.Errorf("tokens left: %+v", toks)
	}
	if left, _ = s.LoginSessions(ctx, now); len(left) != 1 || left[0].Hash != "a" || left[0].UserID != 0 {
		t.Errorf("sessions left: %+v", left)
	}
	if err := s.DeleteUser(ctx, id); !errors.Is(err, ErrNoUser) {
		t.Errorf("deleted twice: %v", err)
	}
	// An ID is never handed out again.
	if again, err := s.AddUser(ctx, User{Username: "wall", Role: RoleViewer, Created: now}); err != nil || again == id {
		t.Errorf("a new user got the ID %d of the deleted one (%v)", again, err)
	}
}

// Migration 00077: tokens and sessions from before it stay the admin's, and
// going back never turns a user's into one of the admin's.
func TestUserMigration(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "m.db"), quiet())
	must(t, err)
	defer func() { _ = s.Close() }()
	fsys, err := fs.Sub(migrationFS, "migrations")
	must(t, err)
	p, err := goose.NewProvider(goose.DialectSQLite3, s.db, fsys)
	must(t, err)
	_, err = p.DownTo(ctx, 76)
	must(t, err)
	_, err = s.db.Exec(`INSERT INTO api_token (name, hash, hint, scopes, created_at) VALUES ('old', 'old-token', 'xxxx', '["read","mcp"]', '2026-12-01T00:00:00.000Z');
		INSERT INTO login_session (hash, cred, expires_at) VALUES ('old-session', 'c', 4102444800)`)
	must(t, err)
	_, err = p.Up(ctx)
	must(t, err)

	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	if x, err := s.TokenByHash(ctx, "old-token"); err != nil || x.UserID != 0 || x.UserOff || len(x.Scopes) != 2 {
		t.Errorf("a token from before: %+v, %v", x, err)
	}
	if left, err := s.LoginSessions(ctx, now); err != nil || len(left) != 1 || left[0].UserID != 0 {
		t.Errorf("a session from before: %+v, %v", left, err)
	}
	id, err := s.AddUser(ctx, User{Username: "wall", Role: RoleViewer, Enabled: true, Created: now})
	must(t, err)
	_, err = s.CreateToken(ctx, APIToken{Name: "theirs", Created: now, UserID: id}, "user-token")
	must(t, err)
	must(t, s.SaveLoginSession(ctx, LoginSession{Hash: "user-session", Cred: "c", Expires: now.AddDate(1, 0, 0), UserID: id}))
	_, err = p.DownTo(ctx, 76)
	must(t, err)
	for _, table := range []string{"api_token", "login_session"} {
		var n int
		must(t, s.db.QueryRow(`SELECT count(*) FROM `+table).Scan(&n))
		if n != 1 {
			t.Errorf("%s: %d rows after going back, want only the admin's", table, n)
		}
	}
	var name string
	if err := s.db.QueryRow(`SELECT name FROM sqlite_master WHERE name = 'user_account'`).Scan(&name); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("user_account after going back: %q, %v", name, err)
	}
}
