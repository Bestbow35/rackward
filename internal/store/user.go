package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// View-only users (decision 0145): people and programs that look and change
// nothing, and people who sign in with another app (decision 0146). The admin
// account isn't one of them: it is in admin_account.

// Roles of a user. Only someone who signs in with another app can be an admin
// here (decision 0146); the API sees to it.
const (
	RoleViewer = "viewer"
	RoleAdmin  = "admin"
)

// User is a row of user_account. PasswordHash is bcrypt; "" = the user can't
// sign in and only holds tokens.
type User struct {
	ID           int64
	Username     string // unique, whatever the case
	Role         string
	PasswordHash string
	Enabled      bool
	Stay         bool // stays signed in for a year
	Comment      string
	Created      time.Time
	By           string
	LastLogin    *time.Time
	// Who this is in the sign-in app; "" = made in Rackward (decision 0146).
	Issuer, Subject string
}

// ErrNoUser is a user that doesn't exist.
var ErrNoUser = fmt.Errorf("%w: no such user", ErrNotFound)

const userCols = `id, username, role, password_hash, enabled, stay, comment, created_at, created_by, last_login_at, issuer, subject` // #nosec G101 -- a column list, not a credential

func scanUser(sc interface{ Scan(...any) error }) (User, error) {
	var u User
	var created string
	var login sql.NullString
	if err := sc.Scan(&u.ID, &u.Username, &u.Role, &u.PasswordHash, &u.Enabled, &u.Stay, &u.Comment, &created, &u.By, &login, &u.Issuer, &u.Subject); err != nil {
		return User{}, err
	}
	u.Created, u.LastLogin = parseTS(created), parseTSPtr(login)
	return u, nil
}

// Users lists every user by name.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	out := []User{}
	err := s.each(ctx, "users", `SELECT `+userCols+` FROM user_account ORDER BY username`, func(rows *sql.Rows) error {
		u, err := scanUser(rows)
		if err == nil {
			out = append(out, u)
		}
		return err
	})
	return out, err
}

func (s *Store) userWhere(ctx context.Context, cond string, args ...any) (User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM user_account WHERE `+cond, args...)) // #nosec G202 -- cond is one of the constants below
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNoUser
	}
	if err != nil {
		return User{}, fmt.Errorf("store: user: %w", err)
	}
	return u, nil
}

// User returns one user, or ErrNoUser.
func (s *Store) User(ctx context.Context, id int64) (User, error) {
	return s.userWhere(ctx, `id = ?`, id)
}

// UserByName finds a user by name, whatever the case, or ErrNoUser.
func (s *Store) UserByName(ctx context.Context, name string) (User, error) {
	return s.userWhere(ctx, `username = ?`, name)
}

// UserBySubject finds someone who signs in with an app, or ErrNoUser.
func (s *Store) UserBySubject(ctx context.Context, issuer, subject string) (User, error) {
	if subject == "" {
		return User{}, ErrNoUser
	}
	return s.userWhere(ctx, `issuer = ? AND subject = ?`, issuer, subject)
}

func userErr(what string, err error) error {
	if strings.Contains(err.Error(), "UNIQUE") {
		return ErrExists
	}
	return fmt.Errorf("store: %s: %w", what, err)
}

// AddUser stores a user and returns its ID. ErrExists if the name is taken.
func (s *Store) AddUser(ctx context.Context, u User) (int64, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO user_account (username, role, password_hash, enabled, stay, comment, created_at, created_by, issuer, subject)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, u.Username, u.Role, u.PasswordHash, b2i(u.Enabled), b2i(u.Stay), u.Comment, ts(u.Created), u.By, u.Issuer, u.Subject)
	if err != nil {
		return 0, userErr("add user", err)
	}
	return res.LastInsertId()
}

// UpdateUser saves what can change about a user: name, role, password, on or
// off, how long a sign-in lasts, comment. Never who they are in the sign-in
// app. ErrNoUser, ErrExists.
func (s *Store) UpdateUser(ctx context.Context, u User) error {
	res, err := s.db.ExecContext(ctx, `UPDATE user_account SET username = ?, role = ?, password_hash = ?, enabled = ?, stay = ?, comment = ? WHERE id = ?`,
		u.Username, u.Role, u.PasswordHash, b2i(u.Enabled), b2i(u.Stay), u.Comment, u.ID)
	if err != nil {
		return userErr("update user", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoUser
	}
	return nil
}

// DeleteUser removes a user with all of their tokens and sessions.
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM user_account WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete user: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoUser
	}
	return nil
}

// TouchUserLogin records a sign-in.
func (s *Store) TouchUserLogin(ctx context.Context, id int64, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE user_account SET last_login_at = ? WHERE id = ?`, ts(at), id)
	return err
}

// userRef is a user_id column: NULL = the admin account.
func userRef(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}
