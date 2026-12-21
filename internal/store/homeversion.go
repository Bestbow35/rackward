package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// Home's version history (decision 0105). A version is a copy of every row of
// Home's own tables and the page settings, taken before a YAML apply, a
// Homepage import, a layout preset or "Arrange Home". Rows are copied column
// by column, so a version taken before a migration added a column still
// restores (the new column takes its default). Widgets keep their IDs and
// their sealed keys: a key is sealed with its widget's ID as its context
// ("widget:<id>:<input>"), so it opens again only under that ID, which a
// restore keeps. A value stored as bytes (an uploaded icon) is kept once in
// home_version_blob by its SHA-256. The home background isn't part of a
// version: none of the four changes it (decision 0105).
//
// A version never leaves the server: the API lists only its time, its cause
// and what restoring it would change.

// HomeVersionsKept is how many versions are kept; older ones are removed.
const HomeVersionsKept = 20

// HomeVersionCauses are what saves a version.
var HomeVersionCauses = []string{"yaml", "import", "preset", "arrange", "restore", "layout", "share"}

// homeTables are Home's own tables a version holds, each with the columns its
// rows are ordered by (so the same Home gives the same version).
var homeTables = []struct{ name, order string }{
	{"home_tile", "key"},
	{"home_widget", "id"},
	{"home_group", "name"},
	{"home_bookmark", "id"},
	{"home_info", "id"},
	{"home_icon", "tile_key, variant"},
	// Decision 0109: the other layouts, before their rows (a restore
	// empties home_layout first, which takes its rows with it).
	{"home_layout", "id"},
	{"home_layout_group", "layout_id, name"},
	{"home_layout_tile", "layout_id, tile_key"},
}

// homeLookKey is the UI setting a version holds: the page settings
// (home.SettingLook; store doesn't import home).
const homeLookKey = "home_look"

// blobPrefix marks a column whose bytes are in home_version_blob: the row
// holds "$blob:<column>" = its SHA-256 in place of the column.
const blobPrefix = "$blob:"

// HomeRow is one row of a Home table as a version holds it: column → value
// (int64, float64, string or nil).
type HomeRow map[string]any

// HomeSnapshot is all of Home's own state: the page settings and each table's
// rows, bytes named by their hash.
type HomeSnapshot struct {
	Look   string               `json:"look"`
	Tables map[string][]HomeRow `json:"tables"`
}

// HomeVersion is a saved version as listed: never its rows.
type HomeVersion struct {
	ID    int64
	At    time.Time
	Cause string
}

// querier is what reading a snapshot needs: the database or a transaction.
type querier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// homeSnapshot reads Home's state now; blobs are the bytes it names, by hash.
func homeSnapshot(ctx context.Context, q querier) (HomeSnapshot, map[string][]byte, error) {
	snap := HomeSnapshot{Tables: map[string][]HomeRow{}}
	blobs := map[string][]byte{}
	err := q.QueryRowContext(ctx, `SELECT value FROM ui_setting WHERE key = ?`, homeLookKey).Scan(&snap.Look)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return snap, nil, fmt.Errorf("store: home version: %w", err)
	}
	for _, t := range homeTables {
		list, err := tableRows(ctx, q, t.name, t.order, blobs)
		if err != nil {
			return snap, nil, fmt.Errorf("store: home version: %s: %w", t.name, err)
		}
		snap.Tables[t.name] = list
	}
	return snap, blobs, nil
}

// tableRows reads every row of one of Home's tables (homeTables: constant
// names), its bytes into blobs by hash.
func tableRows(ctx context.Context, q querier, table, order string, blobs map[string][]byte) ([]HomeRow, error) {
	rows, err := q.QueryContext(ctx, "SELECT * FROM "+table+" ORDER BY "+order) //nolint:gosec // constant table and columns
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	list := []HomeRow{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := HomeRow{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				sum := sha256.Sum256(b)
				h := hex.EncodeToString(sum[:])
				blobs[h] = slices.Clone(b)
				row[blobPrefix+c] = h
				continue
			}
			row[c] = vals[i]
		}
		list = append(list, row)
	}
	return list, rows.Err()
}

// queryStrings reads a query's one text column.
func queryStrings(ctx context.Context, q querier, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// CurrentHomeSnapshot is Home's state now, as a version would hold it (for
// comparing with a version; never sent out).
func (s *Store) CurrentHomeSnapshot(ctx context.Context) (HomeSnapshot, error) {
	snap, _, err := homeSnapshot(ctx, s.db)
	return snap, err
}

// decodeSnapshot reads a version's data: whole numbers as int64.
func decodeSnapshot(data string) (HomeSnapshot, error) {
	var snap HomeSnapshot
	d := json.NewDecoder(strings.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&snap); err != nil {
		return snap, fmt.Errorf("store: home version: %w", err)
	}
	for _, rows := range snap.Tables {
		for _, row := range rows {
			for k, v := range row {
				n, ok := v.(json.Number)
				if !ok {
					continue
				}
				if i, err := n.Int64(); err == nil {
					row[k] = i
				} else if f, err := n.Float64(); err == nil {
					row[k] = f
				}
			}
		}
	}
	if snap.Tables == nil {
		snap.Tables = map[string][]HomeRow{}
	}
	return snap, nil
}

// blobsOf lists the hashes a version's data names.
func blobsOf(snap HomeSnapshot) []string {
	var out []string
	for _, rows := range snap.Tables {
		for _, row := range rows {
			for k, v := range row {
				if h, ok := v.(string); ok && strings.HasPrefix(k, blobPrefix) {
					out = append(out, h)
				}
			}
		}
	}
	return out
}

// SaveHomeVersion saves Home as it is now, before a change of the given cause.
// Nothing is saved when Home is the same as in the last version (saved false,
// id the last one). Only the last HomeVersionsKept versions are kept.
func (s *Store) SaveHomeVersion(ctx context.Context, cause string) (id int64, saved bool, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		id, saved, err = saveHomeVersion(ctx, tx, cause)
		return err
	})
	return id, saved, err
}

func saveHomeVersion(ctx context.Context, tx *sql.Tx, cause string) (int64, bool, error) {
	if !slices.Contains(HomeVersionCauses, cause) {
		return 0, false, fmt.Errorf("%w: a version's cause is %s", ErrInvalid, strings.Join(HomeVersionCauses, ", "))
	}
	snap, blobs, err := homeSnapshot(ctx, tx)
	if err != nil {
		return 0, false, err
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return 0, false, err
	}
	var lastID int64
	var last string
	err = tx.QueryRowContext(ctx, `SELECT id, data FROM home_version ORDER BY id DESC LIMIT 1`).Scan(&lastID, &last)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, false, fmt.Errorf("store: home version: %w", err)
	}
	if err == nil && bytes.Equal([]byte(last), data) {
		return lastID, false, nil
	}
	for h, b := range blobs {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO home_version_blob (sha, data) VALUES (?, ?)`, h, b); err != nil {
			return 0, false, fmt.Errorf("store: home version: %w", err)
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO home_version (created_at, cause, data) VALUES (?, ?, ?)`,
		ts(time.Now()), cause, string(data))
	if err != nil {
		return 0, false, fmt.Errorf("store: home version: %w", err)
	}
	id, _ := res.LastInsertId()
	if err := pruneHomeVersions(ctx, tx); err != nil {
		return 0, false, err
	}
	return id, true, nil
}

// pruneHomeVersions keeps the last HomeVersionsKept versions and the blobs
// they name.
func pruneHomeVersions(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM home_version WHERE id NOT IN
		(SELECT id FROM home_version ORDER BY id DESC LIMIT ?)`, HomeVersionsKept); err != nil {
		return fmt.Errorf("store: home versions: %w", err)
	}
	datas, err := queryStrings(ctx, tx, `SELECT data FROM home_version`)
	if err != nil {
		return fmt.Errorf("store: home versions: %w", err)
	}
	used := map[string]bool{}
	for _, data := range datas {
		snap, err := decodeSnapshot(data)
		if err != nil {
			return err
		}
		for _, h := range blobsOf(snap) {
			used[h] = true
		}
	}
	all, err := queryStrings(ctx, tx, `SELECT sha FROM home_version_blob`)
	if err != nil {
		return fmt.Errorf("store: home versions: %w", err)
	}
	for _, h := range all {
		if !used[h] {
			if _, err := tx.ExecContext(ctx, `DELETE FROM home_version_blob WHERE sha = ?`, h); err != nil {
				return fmt.Errorf("store: home versions: %w", err)
			}
		}
	}
	return nil
}

// HomeVersions lists the saved versions, newest first.
func (s *Store) HomeVersions(ctx context.Context) ([]HomeVersion, error) {
	out := []HomeVersion{}
	err := s.each(ctx, "home versions", `SELECT id, created_at, cause FROM home_version ORDER BY id DESC`,
		func(rows *sql.Rows) error {
			var v HomeVersion
			var at string
			if err := rows.Scan(&v.ID, &at, &v.Cause); err != nil {
				return err
			}
			v.At = parseTS(at)
			out = append(out, v)
			return nil
		})
	return out, err
}

// HomeVersionSnapshot is a saved version's state, bytes named by their hash
// (for comparing with Home now; never sent out).
func (s *Store) HomeVersionSnapshot(ctx context.Context, id int64) (HomeSnapshot, error) {
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT data FROM home_version WHERE id = ?`, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return HomeSnapshot{}, ErrNotFound
	}
	if err != nil {
		return HomeSnapshot{}, fmt.Errorf("store: home version: %w", err)
	}
	return decodeSnapshot(data)
}

// RestoreHomeVersion puts Home back as a version holds it, in one
// transaction: Home as it is now is saved first (cause "restore"), then each
// of Home's tables is replaced by the version's rows, IDs and sealed keys
// included, and the page settings by the version's.
func (s *Store) RestoreHomeVersion(ctx context.Context, id int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var data string
		err := tx.QueryRowContext(ctx, `SELECT data FROM home_version WHERE id = ?`, id).Scan(&data)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("store: restore home: %w", err)
		}
		snap, err := decodeSnapshot(data)
		if err != nil {
			return err
		}
		// The bytes it names, read before saving Home now: that save may prune this version.
		blobs := map[string][]byte{}
		for _, h := range blobsOf(snap) {
			var b []byte
			if err := tx.QueryRowContext(ctx, `SELECT data FROM home_version_blob WHERE sha = ?`, h).Scan(&b); err != nil {
				return fmt.Errorf("store: restore home: a stored image is missing: %w", err)
			}
			blobs[h] = b
		}
		if _, _, err := saveHomeVersion(ctx, tx, "restore"); err != nil {
			return err
		}
		for _, t := range homeTables {
			if err := restoreTable(ctx, tx, t.name, snap.Tables[t.name], blobs); err != nil {
				return err
			}
		}
		if snap.Look == "" {
			_, err = tx.ExecContext(ctx, `DELETE FROM ui_setting WHERE key = ?`, homeLookKey)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO ui_setting (key, value) VALUES (?, ?)
				ON CONFLICT (key) DO UPDATE SET value = excluded.value`, homeLookKey, snap.Look)
		}
		if err != nil {
			return fmt.Errorf("store: restore home: %w", err)
		}
		return nil
	})
}

// restoreTable replaces a table's rows with a version's. Only the columns the
// table has now are written; one it has that the version lacks takes its
// default.
func restoreTable(ctx context.Context, tx *sql.Tx, table string, rows []HomeRow, blobs map[string][]byte) error {
	cols, err := queryStrings(ctx, tx, `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return fmt.Errorf("store: restore home: %w", err)
	}
	sort.Strings(cols)
	if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil { //nolint:gosec // constant table
		return fmt.Errorf("store: restore home: %s: %w", table, err)
	}
	for _, row := range rows {
		var names []string
		var args []any
		for _, c := range cols {
			if h, ok := row[blobPrefix+c].(string); ok {
				names, args = append(names, `"`+c+`"`), append(args, blobs[h])
				continue
			}
			if v, ok := row[c]; ok {
				names, args = append(names, `"`+c+`"`), append(args, v)
			}
		}
		if len(names) == 0 {
			continue
		}
		// The table is a constant and the columns are its own, from pragma_table_info.
		q := "INSERT INTO " + table + " (" + strings.Join(names, ", ") + ") VALUES (?" + strings.Repeat(", ?", len(names)-1) + ")" //nolint:gosec // see above
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("store: restore home: %s: %w", table, err)
		}
	}
	return nil
}
