package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// What someone new who signs in with the app may do at first.
const (
	NewPeopleLook = "look" // look right away
	NewPeopleWait = "wait" // nothing, until the admin switches them on
)

// SignInApp is the app people sign in with (decision 0146), the only row of
// sign_in_app. ClientSecret is sealed; the store never sees it in the clear.
type SignInApp struct {
	Enabled       bool
	Name          string // on the button
	Issuer        string
	ClientID      string
	ClientSecret  string
	RedirectURL   string
	UsernameClaim string
	GroupsClaim   string
	AdminGroup    string // "" = roles are set in Rackward
	NewPeople     string
	CACert        string
	Updated       time.Time
}

// SignInApp returns the app, or ErrNotFound when none is set up.
func (s *Store) SignInApp(ctx context.Context) (SignInApp, error) {
	var a SignInApp
	var at string
	err := s.db.QueryRowContext(ctx, `SELECT enabled, name, issuer, client_id, client_secret, redirect_url, username_claim, groups_claim,
		admin_group, new_people, ca_cert, updated_at FROM sign_in_app WHERE id = 1`).Scan(&a.Enabled, &a.Name, &a.Issuer, &a.ClientID,
		&a.ClientSecret, &a.RedirectURL, &a.UsernameClaim, &a.GroupsClaim, &a.AdminGroup, &a.NewPeople, &a.CACert, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return SignInApp{}, ErrNotFound
	}
	if err != nil {
		return SignInApp{}, fmt.Errorf("store: sign-in app: %w", err)
	}
	a.Updated = parseTS(at)
	return a, nil
}

// SaveSignInApp sets the app up, or changes it.
func (s *Store) SaveSignInApp(ctx context.Context, a SignInApp) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO sign_in_app (id, enabled, name, issuer, client_id, client_secret, redirect_url,
		username_claim, groups_claim, admin_group, new_people, ca_cert, updated_at) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b2i(a.Enabled), a.Name, a.Issuer, a.ClientID, a.ClientSecret, a.RedirectURL, a.UsernameClaim, a.GroupsClaim, a.AdminGroup,
		a.NewPeople, a.CACert, ts(a.Updated))
	if err != nil {
		return fmt.Errorf("store: save the sign-in app: %w", err)
	}
	return nil
}

// DeleteSignInApp forgets the app and its secret. The people stay listed.
func (s *Store) DeleteSignInApp(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sign_in_app`); err != nil {
		return fmt.Errorf("store: delete the sign-in app: %w", err)
	}
	return nil
}
