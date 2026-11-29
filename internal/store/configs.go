package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"

	"github.com/Bestbow35/rackward/internal/configs"
	"github.com/Bestbow35/rackward/internal/diff"
)

// MaxConfigVersions is how many versions of one config are kept; the oldest
// go first (with their text, once nothing else uses it).
const MaxConfigVersions = 500

// ErrNoConfig: no config or version by that key / hash.
var ErrNoConfig = errors.New("store: no such config")

func gz(s string) []byte {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte(s))
	_ = w.Close()
	return b.Bytes()
}

func gunzip(b []byte) (string, error) {
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	out, err := io.ReadAll(io.LimitReader(r, 64<<20))
	if err != nil {
		return "", err
	}
	return string(out), nil
}

type execer interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// saveConfigs rewrites the config rows and keeps each new version (text
// once per hash). Runs inside SaveCycle's transaction.
func saveConfigs(ctx context.Context, tx execer, next *diff.State) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM config`); err != nil {
		return fmt.Errorf("store: configs: %w", err)
	}
	for _, c := range next.Configs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO config (key, device_id, source, name, format, ext, hash, masked, since, checked)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, c.Key, c.DeviceID, c.Source, c.Name, c.Format, c.Ext,
			c.Hash, c.Masked, ts(c.Since), ts(c.Checked)); err != nil {
			return fmt.Errorf("store: config: %w", err)
		}
		if !c.New {
			continue
		}
		var last, lastHash string
		err := tx.QueryRowContext(ctx, `SELECT hash FROM config_version WHERE key = ? ORDER BY id DESC LIMIT 1`,
			c.Key).Scan(&lastHash)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("store: config version: %w", err)
		}
		if lastHash == c.Hash {
			continue
		}
		added, removed := 0, 0
		if lastHash != "" {
			var blob []byte
			if err := tx.QueryRowContext(ctx, `SELECT content FROM config_blob WHERE hash = ?`, lastHash).Scan(&blob); err == nil {
				if last, err = gunzip(blob); err == nil {
					added, removed = configs.Stat(configs.Lines(last, c.Content))
				}
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO config_blob (hash, content, size) VALUES (?, ?, ?)
			ON CONFLICT DO NOTHING`, c.Hash, gz(c.Content), len(c.Content)); err != nil {
			return fmt.Errorf("store: config text: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO config_version (key, hash, at, added, removed) VALUES (?, ?, ?, ?, ?)`,
			c.Key, c.Hash, ts(c.Since), added, removed); err != nil {
			return fmt.Errorf("store: config version: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM config_version WHERE key = ? AND id NOT IN
			(SELECT id FROM config_version WHERE key = ? ORDER BY id DESC LIMIT ?)`, c.Key, c.Key, MaxConfigVersions); err != nil {
			return fmt.Errorf("store: config versions: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM config_blob WHERE hash NOT IN (SELECT hash FROM config_version)
		AND hash NOT IN (SELECT hash FROM config)`); err != nil {
		return fmt.Errorf("store: config texts: %w", err)
	}
	return nil
}

// loadConfigs reads every config's latest version, with its text.
func (s *Store) loadConfigs(ctx context.Context) ([]diff.ConfigState, error) {
	var out []diff.ConfigState
	err := s.each(ctx, "configs", `SELECT c.key, c.device_id, c.source, c.name, c.format, c.ext, c.hash, c.masked,
		c.since, c.checked, b.content FROM config c LEFT JOIN config_blob b ON b.hash = c.hash ORDER BY c.key`,
		func(rows *sql.Rows) error {
			var c diff.ConfigState
			var since, checked string
			var blob []byte
			if err := rows.Scan(&c.Key, &c.DeviceID, &c.Source, &c.Name, &c.Format, &c.Ext, &c.Hash, &c.Masked,
				&since, &checked, &blob); err != nil {
				return err
			}
			c.Since, c.Checked = parseTS(since), parseTS(checked)
			if blob != nil {
				text, err := gunzip(blob)
				if err != nil {
					return fmt.Errorf("config %s: %w", c.Key, err)
				}
				c.Content = text
			}
			out = append(out, c)
			return nil
		})
	return out, err
}

// Config is one device config as listed: its latest version, without text.
type Config struct {
	Key      string `json:"key"`
	DeviceID string `json:"device_id,omitempty"`
	Source   string `json:"source"`
	Name     string `json:"name"`
	Format   string `json:"format"`
	Ext      string `json:"ext"`
	Hash     string `json:"hash"`
	Masked   int    `json:"masked"`
	Size     int    `json:"size"`
	Since    string `json:"since"`
	Checked  string `json:"checked"`
	Versions int    `json:"versions"`
}

// ConfigVersion is one kept version.
type ConfigVersion struct {
	ID      int64  `json:"id"`
	Hash    string `json:"hash"`
	At      string `json:"at"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	Size    int    `json:"size"`
}

// Configs lists every config (deviceID "" = all).
func (s *Store) Configs(ctx context.Context, deviceID string) ([]Config, error) {
	q := `SELECT c.key, c.device_id, c.source, c.name, c.format, c.ext, c.hash, c.masked, c.since, c.checked,
		COALESCE(b.size, 0), (SELECT COUNT(*) FROM config_version v WHERE v.key = c.key)
		FROM config c LEFT JOIN config_blob b ON b.hash = c.hash`
	var args []any
	if deviceID != "" {
		q += ` WHERE c.device_id = ?`
		args = append(args, deviceID)
	}
	q += ` ORDER BY c.device_id, c.name, c.key`
	out := []Config{}
	err := s.each(ctx, "configs", q, func(rows *sql.Rows) error {
		var c Config
		var since, checked string
		if err := rows.Scan(&c.Key, &c.DeviceID, &c.Source, &c.Name, &c.Format, &c.Ext, &c.Hash, &c.Masked, &since,
			&checked, &c.Size, &c.Versions); err != nil {
			return err
		}
		c.Since, c.Checked = parseTS(since).Format(tsFormat), parseTS(checked).Format(tsFormat)
		out = append(out, c)
		return nil
	}, args...)
	return out, err
}

// Config returns one config by key.
func (s *Store) Config(ctx context.Context, key string) (Config, error) {
	all, err := s.Configs(ctx, "")
	if err != nil {
		return Config{}, err
	}
	for _, c := range all {
		if c.Key == key {
			return c, nil
		}
	}
	return Config{}, ErrNoConfig
}

// ConfigVersions lists a config's versions, newest first.
func (s *Store) ConfigVersions(ctx context.Context, key string) ([]ConfigVersion, error) {
	out := []ConfigVersion{}
	err := s.each(ctx, "config versions", `SELECT v.id, v.hash, v.at, v.added, v.removed, COALESCE(b.size, 0)
		FROM config_version v LEFT JOIN config_blob b ON b.hash = v.hash WHERE v.key = ? ORDER BY v.id DESC`,
		func(rows *sql.Rows) error {
			var v ConfigVersion
			var at string
			if err := rows.Scan(&v.ID, &v.Hash, &at, &v.Added, &v.Removed, &v.Size); err != nil {
				return err
			}
			v.At = parseTS(at).Format(tsFormat)
			out = append(out, v)
			return nil
		}, key)
	return out, err
}

// ConfigText returns a version's text by hash, if it belongs to key.
func (s *Store) ConfigText(ctx context.Context, key, hash string) (string, error) {
	var blob []byte
	err := s.db.QueryRowContext(ctx, `SELECT b.content FROM config_blob b WHERE b.hash = ? AND (
		EXISTS (SELECT 1 FROM config_version v WHERE v.key = ? AND v.hash = b.hash) OR
		EXISTS (SELECT 1 FROM config c WHERE c.key = ? AND c.hash = b.hash))`, hash, key, key).Scan(&blob)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoConfig
	}
	if err != nil {
		return "", fmt.Errorf("store: config text: %w", err)
	}
	return gunzip(blob)
}
