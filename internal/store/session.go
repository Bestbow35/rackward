package store

import (
	"context"
	"fmt"
	"time"
)

// Login sessions (decision 0061): the API keeps them in memory and writes
// them here, so they outlive a restart. Only the token's SHA-256 is stored.

// LoginSession is one signed-in browser.
type LoginSession struct {
	Hash    string    // hex SHA-256 of the cookie's token
	Cred    string    // hex SHA-256 of the password hash it was opened with
	Expires time.Time // to the second
	UserID  int64     // who signed in: 0 = the admin account (decision 0145)
}

// LoginSessions returns the sessions that haven't expired at now, and removes
// the ones that have.
func (s *Store) LoginSessions(ctx context.Context, now time.Time) ([]LoginSession, error) {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM login_session WHERE expires_at <= ?`, now.Unix()); err != nil {
		return nil, fmt.Errorf("store: login sessions: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT hash, cred, expires_at, COALESCE(user_id, 0) FROM login_session`)
	if err != nil {
		return nil, fmt.Errorf("store: login sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []LoginSession
	for rows.Next() {
		var x LoginSession
		var exp int64
		if err := rows.Scan(&x.Hash, &x.Cred, &exp, &x.UserID); err != nil {
			return nil, fmt.Errorf("store: login sessions: %w", err)
		}
		x.Expires = time.Unix(exp, 0).UTC()
		out = append(out, x)
	}
	return out, rows.Err()
}

// SaveLoginSession stores a session (or replaces the one with its hash).
func (s *Store) SaveLoginSession(ctx context.Context, x LoginSession) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO login_session (hash, cred, expires_at, user_id) VALUES (?, ?, ?, ?)
		ON CONFLICT (hash) DO UPDATE SET cred = excluded.cred, expires_at = excluded.expires_at`,
		x.Hash, x.Cred, x.Expires.Unix(), userRef(x.UserID))
	if err != nil {
		return fmt.Errorf("store: save login session: %w", err)
	}
	return nil
}

// DeleteLoginSessions removes the sessions with these hashes.
func (s *Store) DeleteLoginSessions(ctx context.Context, hashes ...string) error {
	for _, h := range hashes {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM login_session WHERE hash = ?`, h); err != nil {
			return fmt.Errorf("store: delete login session: %w", err)
		}
	}
	return nil
}

// DeleteLoginSessionsExcept removes every session of a user (0 = the admin
// account) but the one with hash keep ("" = all of them).
func (s *Store) DeleteLoginSessionsExcept(ctx context.Context, user int64, keep string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM login_session WHERE COALESCE(user_id, 0) = ? AND hash <> ?`, user, keep); err != nil {
		return fmt.Errorf("store: delete login sessions: %w", err)
	}
	return nil
}
