package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Share links (M25, decision 0041): a frozen, scrubbed snapshot served
// logged-out at /share/<token>. Written only by the API.

// ErrNoShare is a share that doesn't exist (or was revoked).
var ErrNoShare = fmt.Errorf("%w: no such share", ErrNotFound)

// SharePart is one drawn image of a share.
type SharePart struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	SVG   string `json:"svg"`
}

// Share is a share link. Parts are loaded by ShareByToken only.
type Share struct {
	ID         int64       `json:"id"`
	Token      string      `json:"token"`
	Title      string      `json:"title"`
	Spec       string      `json:"-"` // JSON: what was chosen
	Parts      []SharePart `json:"-"`
	Created    time.Time   `json:"created_at"`
	Updated    time.Time   `json:"updated_at"`
	Expires    *time.Time  `json:"expires_at"`
	CreatedBy  string      `json:"created_by,omitempty"`
	Views      int         `json:"views"`
	LastViewed *time.Time  `json:"last_viewed"`
}

// AddShare stores a new share.
func (s *Store) AddShare(ctx context.Context, sh Share) (int64, error) {
	parts, err := json.Marshal(sh.Parts)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO share (token, title, spec, parts, created_at, updated_at, expires_at, created_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, sh.Token, sh.Title, sh.Spec, string(parts), ts(sh.Created), ts(sh.Created),
		tsPtr(sh.Expires), sh.CreatedBy)
	if err != nil {
		return 0, fmt.Errorf("store: add share: %w", err)
	}
	return res.LastInsertId()
}

func tsPtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return ts(*t)
}

func parseTSPtr(s sql.NullString) *time.Time {
	if !s.Valid {
		return nil
	}
	t := parseTS(s.String)
	return &t
}

const shareCols = `id, token, title, spec, created_at, updated_at, expires_at, created_by, views, last_viewed`

func scanShare(sc interface{ Scan(...any) error }, extra ...any) (Share, error) {
	var sh Share
	var created, updated string
	var expires, viewed sql.NullString
	err := sc.Scan(append([]any{&sh.ID, &sh.Token, &sh.Title, &sh.Spec, &created, &updated, &expires, &sh.CreatedBy,
		&sh.Views, &viewed}, extra...)...)
	sh.Created, sh.Updated, sh.Expires, sh.LastViewed = parseTS(created), parseTS(updated), parseTSPtr(expires), parseTSPtr(viewed)
	return sh, err
}

// Shares lists every share, newest first, without their images.
func (s *Store) Shares(ctx context.Context) ([]Share, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+shareCols+` FROM share ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: shares: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Share{}
	for rows.Next() {
		sh, err := scanShare(rows)
		if err != nil {
			return nil, fmt.Errorf("store: shares: %w", err)
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

// ShareByID is one share without its images.
func (s *Store) ShareByID(ctx context.Context, id int64) (Share, error) {
	sh, err := scanShare(s.db.QueryRowContext(ctx, `SELECT `+shareCols+` FROM share WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Share{}, ErrNoShare
	}
	if err != nil {
		return Share{}, fmt.Errorf("store: share: %w", err)
	}
	return sh, nil
}

// ShareByToken is a share with its images. An empty token is never a share.
func (s *Store) ShareByToken(ctx context.Context, token string) (Share, error) {
	if token == "" {
		return Share{}, ErrNoShare
	}
	var parts string
	sh, err := scanShare(s.db.QueryRowContext(ctx, `SELECT `+shareCols+`, parts FROM share WHERE token = ?`, token), &parts)
	if errors.Is(err, sql.ErrNoRows) {
		return Share{}, ErrNoShare
	}
	if err != nil {
		return Share{}, fmt.Errorf("store: share: %w", err)
	}
	if err := json.Unmarshal([]byte(parts), &sh.Parts); err != nil {
		return Share{}, fmt.Errorf("store: share %d: %w", sh.ID, err)
	}
	return sh, nil
}

// SetShareParts replaces a share's images (Refresh).
func (s *Store) SetShareParts(ctx context.Context, id int64, parts []SharePart, now time.Time) error {
	b, err := json.Marshal(parts)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE share SET parts = ?, updated_at = ? WHERE id = ?`, string(b), ts(now), id)
	if err != nil {
		return fmt.Errorf("store: refresh share: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoShare
	}
	return nil
}

// DeleteShare revokes a share: its link stops working at once.
func (s *Store) DeleteShare(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM share WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: revoke share: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoShare
	}
	return nil
}

// ShareViewed counts one view.
func (s *Store) ShareViewed(ctx context.Context, id int64, at time.Time) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE share SET views = views + 1, last_viewed = ? WHERE id = ?`, ts(at), id); err != nil {
		return fmt.Errorf("store: share view: %w", err)
	}
	return nil
}
