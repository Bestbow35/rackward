package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// Account is the admin account kept in the app: made on first run (decision
// 0027), or standing in for the config's password once that was changed in the
// app (decision 0044). PasswordHash is bcrypt; the store never sees a plain
// password or recovery code.
type Account struct {
	Username     string
	PasswordHash string
	// RecoveryHash is the SHA-256 of the one-time recovery code; "" = none.
	RecoveryHash string
	// ReplacesConfig is the fingerprint of the config hash this account stands
	// in for; "" = an account made in the app.
	ReplacesConfig string
}

// Account returns the admin account, or ErrNotFound if none was created yet.
func (s *Store) Account(ctx context.Context) (Account, error) {
	var a Account
	err := s.db.QueryRowContext(ctx, `SELECT username, password_hash, recovery_hash, replaces_config
		FROM admin_account WHERE id = 1`).Scan(&a.Username, &a.PasswordHash, &a.RecoveryHash, &a.ReplacesConfig)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	return a, err
}

// CreateAccount stores the admin account. ErrExists if one already exists:
// the first-run setup can't be repeated to take an install over.
func (s *Store) CreateAccount(ctx context.Context, a Account) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO admin_account (id, username, password_hash, recovery_hash, replaces_config)
		VALUES (1, ?, ?, ?, ?)`, a.Username, a.PasswordHash, a.RecoveryHash, a.ReplacesConfig)
	if err != nil && (strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "PRIMARY KEY")) {
		return ErrExists
	}
	return err
}

// UpdateAccount replaces the stored admin account.
func (s *Store) UpdateAccount(ctx context.Context, a Account) error {
	res, err := s.db.ExecContext(ctx, `UPDATE admin_account SET username = ?, password_hash = ?, recovery_hash = ?,
		replaces_config = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = 1`,
		a.Username, a.PasswordHash, a.RecoveryHash, a.ReplacesConfig)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteAccount removes the admin account (`rackward reset-login`): the next
// visit to the UI asks for a new one.
func (s *Store) DeleteAccount(ctx context.Context) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM admin_account`)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AlertRule is an alert rule added in the app (decision 0027).
type AlertRule struct {
	Name      string
	Kinds     []string
	Device    []string
	Service   []string
	Notify    []string
	CooldownS int
	RemindS   int // how often it reminds of a problem that is still open, 0 = never (decision 0173)
	Immediate bool
}

// AlertRules lists the rules added in the app.
func (s *Store) AlertRules(ctx context.Context) ([]AlertRule, error) {
	var out []AlertRule
	err := s.each(ctx, "alert rules", `SELECT name, kinds, device, service, notify, cooldown_s, immediate, remind_s
		FROM alert_rule ORDER BY name`, func(rows *sql.Rows) error {
		var r AlertRule
		var kinds, device, service, notify string
		var imm int
		if err := rows.Scan(&r.Name, &kinds, &device, &service, &notify, &r.CooldownS, &imm, &r.RemindS); err != nil {
			return err
		}
		_ = json.Unmarshal([]byte(kinds), &r.Kinds)
		_ = json.Unmarshal([]byte(device), &r.Device)
		_ = json.Unmarshal([]byte(service), &r.Service)
		_ = json.Unmarshal([]byte(notify), &r.Notify)
		r.Immediate = imm == 1
		out = append(out, r)
		return nil
	})
	return out, err
}

func strs(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// SaveAlertRule adds or replaces a rule added in the app.
func (s *Store) SaveAlertRule(ctx context.Context, r AlertRule) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO alert_rule (name, kinds, device, service, notify, cooldown_s, immediate, remind_s)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (name) DO UPDATE SET kinds = excluded.kinds, device = excluded.device, service = excluded.service,
		notify = excluded.notify, cooldown_s = excluded.cooldown_s, immediate = excluded.immediate,
		remind_s = excluded.remind_s,
		updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`,
		r.Name, js(strs(r.Kinds)), js(strs(r.Device)), js(strs(r.Service)), js(strs(r.Notify)), r.CooldownS, b2i(r.Immediate), r.RemindS)
	return err
}

// DeleteAlertRule removes a rule added in the app.
func (s *Store) DeleteAlertRule(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM alert_rule WHERE name = ?`, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
