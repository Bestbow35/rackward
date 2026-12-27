package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// API tokens (M27, decision 0055). A token is a secret ("rwt_…") shown once;
// only its SHA-256 is stored. Tokens read and never write: what a token may
// read is decided by the API from its scopes, not here.

// APIToken is a stored token. The secret and its hash never leave the store
// except through TokenByHash's lookup key.
type APIToken struct {
	ID       int64
	Name     string
	Hint     string // the last characters of the secret
	Scopes   []string
	Created  time.Time
	By       string
	Expires  *time.Time
	LastUsed *time.Time
	LastFrom string
	Revoked  *time.Time
	// Whose it is (decision 0145): 0 = the admin account. The rest is that
	// user's, read with the token and never written.
	UserID   int64
	User     string
	UserRole string
	UserOff  bool // switched off: none of their tokens works
}

// Live reports whether the token can be used at this time.
func (t APIToken) Live(now time.Time) bool {
	return t.Revoked == nil && (t.Expires == nil || now.Before(*t.Expires))
}

// ErrNoToken is a token that doesn't exist.
var ErrNoToken = fmt.Errorf("%w: no such token", ErrNotFound)

const tokenFrom = `SELECT t.id, t.name, t.hint, t.scopes, t.created_at, t.created_by, t.expires_at, t.last_used_at, t.last_used_from, t.revoked_at,
	COALESCE(t.user_id, 0), COALESCE(u.username, ''), COALESCE(u.role, ''), COALESCE(u.enabled, 0)
	FROM api_token t LEFT JOIN user_account u ON u.id = t.user_id` // #nosec G101 -- a column list, not a credential

func scanToken(sc interface{ Scan(...any) error }) (APIToken, error) {
	var t APIToken
	var scopes, created string
	var expires, used, revoked sql.NullString
	var on bool
	if err := sc.Scan(&t.ID, &t.Name, &t.Hint, &scopes, &created, &t.By, &expires, &used, &t.LastFrom, &revoked,
		&t.UserID, &t.User, &t.UserRole, &on); err != nil {
		return APIToken{}, err
	}
	t.UserOff = t.UserID != 0 && !on
	_ = json.Unmarshal([]byte(scopes), &t.Scopes)
	if t.Scopes == nil {
		t.Scopes = []string{}
	}
	t.Created, t.Expires, t.LastUsed, t.Revoked = parseTS(created), parseTSPtr(expires), parseTSPtr(used), parseTSPtr(revoked)
	return t, nil
}

// CreateToken stores a token by the SHA-256 (hex) of its secret and returns
// its ID. ErrExists if the hash is already stored.
func (s *Store) CreateToken(ctx context.Context, t APIToken, hash string) (int64, error) {
	scopes, err := json.Marshal(t.Scopes)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO api_token (name, hash, hint, scopes, created_at, created_by, expires_at, user_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, t.Name, hash, t.Hint, string(scopes), ts(t.Created), t.By, tsPtr(t.Expires), userRef(t.UserID))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return 0, ErrExists
		}
		return 0, fmt.Errorf("store: create token: %w", err)
	}
	return res.LastInsertId()
}

// Tokens lists every token, newest first, revoked ones included.
func (s *Store) Tokens(ctx context.Context) ([]APIToken, error) {
	rows, err := s.db.QueryContext(ctx, tokenFrom+` ORDER BY t.created_at DESC, t.id DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: tokens: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []APIToken{}
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, fmt.Errorf("store: tokens: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TokenByHash finds a token by the SHA-256 (hex) of its secret, live or not.
func (s *Store) TokenByHash(ctx context.Context, hash string) (APIToken, error) {
	if hash == "" {
		return APIToken{}, ErrNoToken
	}
	t, err := scanToken(s.db.QueryRowContext(ctx, tokenFrom+` WHERE t.hash = ?`, hash))
	if errors.Is(err, sql.ErrNoRows) {
		return APIToken{}, ErrNoToken
	}
	if err != nil {
		return APIToken{}, fmt.Errorf("store: token: %w", err)
	}
	return t, nil
}

// RevokeToken stops a token working at once. ErrNoToken if there is none; a
// token that was revoked already keeps its first revocation time.
func (s *Store) RevokeToken(ctx context.Context, id int64, at time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE api_token SET revoked_at = COALESCE(revoked_at, ?) WHERE id = ?`, ts(at), id)
	if err != nil {
		return fmt.Errorf("store: revoke token: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoToken
	}
	return nil
}

// TouchToken records a use: when and from where. It writes at most once a
// minute per token, so a dashboard polling every few seconds costs no writes.
func (s *Store) TouchToken(ctx context.Context, id int64, at time.Time, from string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE api_token SET last_used_at = ?, last_used_from = ?
		WHERE id = ? AND (last_used_at IS NULL OR last_used_at <= ?)`, ts(at), from, id, ts(at.Add(-time.Minute)))
	return err
}
