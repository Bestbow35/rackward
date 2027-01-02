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
	"strings"
	"time"
)

// Undo for the racks (decision 0111). Every change to a rack, a room, an item or a
// cable goes through rackChange, which keeps the tables as they were. An undo
// puts that back in one transaction, with the same IDs, so what points at an
// item (its cables, power feeds, floor plan place, controller) is right again.

const (
	rackUndoKeep  = 20
	rackUndoMerge = 30 * time.Second // typing in a form saves every second: one step
)

// RackUndo is the last change that can be undone.
type RackUndo struct {
	ID   int64  `json:"id"`
	What string `json:"what"`
	At   string `json:"at"`
}

// rackTables are what a change is judged by; rackRefTables point at racks and
// items, and lose their rows when one is deleted.
var (
	rackTables       = []string{"room", "rack", "rack_item", "rack_cable"}
	rackRefTables    = []string{"power_feed", "floor_item", "device_bmc"}
	rackItemDefaults = []string{"orientation", "panel_id"}
)

type rackImage map[string][]map[string]any

func readTable(ctx context.Context, tx *sql.Tx, table string) ([]map[string]any, error) {
	where := ""
	switch table {
	case "power_feed":
		where = " WHERE rack_item_id IS NOT NULL"
	case "floor_item":
		where = " WHERE rack_item_id IS NOT NULL OR rack_id IS NOT NULL"
	case "device_bmc":
		where = " WHERE host_item_id IS NOT NULL"
	}
	rows, err := tx.QueryContext(ctx, "SELECT * FROM "+table+where+" ORDER BY 1") //nolint:gosec // table names are constants above
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for rows.Next() {
		vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				vals[i] = string(b)
			}
			m[c] = vals[i]
		}
		// Omit defaults added by migrations so older snapshots still match.
		if table == "rack_item" {
			for _, col := range rackItemDefaults {
				if m[col] == "" {
					delete(m, col)
				}
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func readRackImage(ctx context.Context, tx *sql.Tx, tables ...string) (rackImage, error) {
	im := rackImage{}
	for _, t := range tables {
		rows, err := readTable(ctx, tx, t)
		if err != nil {
			return nil, fmt.Errorf("store: read %s: %w", t, err)
		}
		im[t] = rows
	}
	return im, nil
}

// Check the final placement inside the transaction. An immediate unique index
// would reject a valid swap of two panels both marked A in different racks.
func (im rackImage) checkPanelIDs() error {
	seen := make(map[[2]any]bool)
	for _, item := range im["rack_item"] {
		id, _ := item["panel_id"].(string)
		if id == "" || item["rack_id"] == nil { // in a room there is no row of panels to tell apart
			continue
		}
		key := [2]any{item["rack_id"], id}
		if seen[key] {
			return fmt.Errorf("%w: panel ID %s is already in use in this rack", ErrConflict, id)
		}
		seen[key] = true
	}
	return nil
}

// hash covers the rack tables only: a map's keys are sorted by encoding/json.
func (im rackImage) hash() (string, error) {
	h := sha256.New()
	for _, t := range rackTables {
		b, err := json.Marshal(im[t])
		if err != nil {
			return "", err
		}
		h.Write(b)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// rackChange runs a change and keeps what the racks were before it. f returns
// what it did, in words, and optionally a key: changes with the same key within
// rackUndoMerge are one step.
func (s *Store) rackChange(ctx context.Context, f func(tx *sql.Tx) (what, merge string, err error)) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		before, err := readRackImage(ctx, tx, append(append([]string{}, rackTables...), rackRefTables...)...)
		if err != nil {
			return err
		}
		was, err := before.hash()
		if err != nil {
			return err
		}
		what, merge, err := f(tx)
		if err != nil {
			return err
		}
		after, err := readRackImage(ctx, tx, rackTables...)
		if err != nil {
			return err
		}
		if err := after.checkPanelIDs(); err != nil {
			return err
		}
		is, err := after.hash()
		if err != nil || is == was {
			return err
		}
		now := time.Now().UTC()
		if merge != "" {
			res, err := tx.ExecContext(ctx, `UPDATE rack_undo SET after = ?, at = ? WHERE id = (SELECT max(id) FROM rack_undo) AND merge = ? AND after = ? AND at > ?`,
				is, now.Format(time.RFC3339Nano), merge, was, now.Add(-rackUndoMerge).Format(time.RFC3339Nano))
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				return nil
			}
		}
		b, err := json.Marshal(before)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO rack_undo (at, what, merge, before, after) VALUES (?, ?, ?, ?, ?)`,
			now.Format(time.RFC3339Nano), what, merge, string(b), is); err != nil {
			return fmt.Errorf("store: keep the racks for undo: %w", err)
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM rack_undo WHERE id <= (SELECT max(id) FROM rack_undo) - ?`, rackUndoKeep)
		return err
	})
}

// LastRackUndo is the change UndoRack would undo now, or nil: none is kept, or
// the racks changed another way since (a device removed, a wall jack wired).
func (s *Store) LastRackUndo(ctx context.Context) (*RackUndo, error) {
	var out *RackUndo
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var u RackUndo
		var after string
		err := tx.QueryRowContext(ctx, `SELECT id, what, at, after FROM rack_undo ORDER BY id DESC LIMIT 1`).Scan(&u.ID, &u.What, &u.At, &after)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		im, err := readRackImage(ctx, tx, rackTables...)
		if err != nil {
			return err
		}
		if h, err := im.hash(); err != nil || h != after {
			return err
		}
		out = &u
		return nil
	})
	return out, err
}

// UndoRack undoes the last change, which must be id (what the user was shown).
func (s *Store) UndoRack(ctx context.Context, id int64) (string, error) {
	var what string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var last int64
		var before, after string
		err := tx.QueryRowContext(ctx, `SELECT id, what, before, after FROM rack_undo ORDER BY id DESC LIMIT 1`).Scan(&last, &what, &before, &after)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: there is nothing to undo", ErrConflict)
		} else if err != nil {
			return err
		}
		now, err := readRackImage(ctx, tx, rackTables...)
		if err != nil {
			return err
		}
		h, err := now.hash()
		if err != nil {
			return err
		}
		if last != id || h != after {
			return fmt.Errorf("%w: the racks have changed since, so this can't be undone any more", ErrConflict)
		}
		old := rackImage{}
		d := json.NewDecoder(bytes.NewReader([]byte(before)))
		d.UseNumber()
		if err := d.Decode(&old); err != nil {
			return fmt.Errorf("store: read the kept racks: %w", err)
		}
		if err := putRackImage(ctx, tx, old, now); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM rack_undo WHERE id = ?`, id)
		return err
	})
	return what, err
}

func rowID(m map[string]any) string { return fmt.Sprint(m["id"]) }

// plain is a kept value as the database takes it.
func plain(v any) any {
	if n, ok := v.(json.Number); ok {
		if i, err := n.Int64(); err == nil {
			return i
		} else if f, err := n.Float64(); err == nil {
			return f
		}
	}
	return v
}

// updateRow gives the row with m's id all of m's values: naming the columns here would leave out the next one that is added.
func updateRow(ctx context.Context, tx *sql.Tx, table string, m map[string]any) error {
	set, vals := make([]string, 0, len(m)), make([]any, 0, len(m)+1)
	for c, v := range m {
		if c != "id" {
			set, vals = append(set, c+" = ?"), append(vals, plain(v))
		}
	}
	_, err := tx.ExecContext(ctx, "UPDATE "+table+" SET "+strings.Join(set, ", ")+" WHERE id = ?", append(vals, plain(m["id"]))...) //nolint:gosec // columns come from this table's own SELECT *
	return err
}

func insertRow(ctx context.Context, tx *sql.Tx, table string, m map[string]any) error {
	cols, marks, vals := make([]string, 0, len(m)), make([]string, 0, len(m)), make([]any, 0, len(m))
	for c, v := range m {
		cols, marks, vals = append(cols, c), append(marks, "?"), append(vals, plain(v))
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO "+table+" ("+strings.Join(cols, ", ")+") VALUES ("+strings.Join(marks, ", ")+")", vals...) //nolint:gosec // columns come from this table's own SELECT *
	return err
}

// putRackImage makes the rack tables what they were in old.
func putRackImage(ctx context.Context, tx *sql.Tx, old, now rackImage) error {
	exec := func(q string, args ...any) error {
		_, err := tx.ExecContext(ctx, q, args...)
		return err
	}
	// Cables first: nothing points at them.
	if err := exec(`DELETE FROM rack_cable`); err != nil {
		return err
	}
	had := func(table string) map[string]map[string]any {
		m := map[string]map[string]any{}
		for _, r := range old[table] {
			m[rowID(r)] = r
		}
		return m
	}
	rooms, racks, items := had("room"), had("rack"), had("rack_item")
	have := map[string]bool{}
	for _, r := range now["rack_item"] {
		if items[rowID(r)] == nil {
			if err := exec(`DELETE FROM rack_item WHERE id = ?`, r["id"]); err != nil {
				return err
			}
			continue
		}
		have["i"+rowID(r)] = true
		// Out of the way of the unique device links and shelves while rows are put back.
		if err := exec(`UPDATE rack_item SET device_id = NULL, shelf_id = NULL WHERE id = ?`, r["id"]); err != nil {
			return err
		}
	}
	// Rooms before the racks and gear that point at them, with names that are free while they are put back.
	for _, r := range now["room"] {
		have["m"+rowID(r)] = rooms[rowID(r)] != nil
		if err := exec(`UPDATE room SET grp = char(1) || id WHERE id = ?`, r["id"]); err != nil {
			return err
		}
	}
	for _, r := range old["room"] {
		if have["m"+rowID(r)] {
			if err := updateRow(ctx, tx, "room", r); err != nil {
				return err
			}
		} else if err := insertRow(ctx, tx, "room", r); err != nil {
			return fmt.Errorf("store: put back a room: %w", err)
		}
	}
	for _, r := range now["rack"] {
		have["r"+rowID(r)] = racks[rowID(r)] != nil
		if err := exec(`UPDATE rack SET name = 'undo ' || id || ' ' || name WHERE id = ?`, r["id"]); err != nil {
			return err
		}
	}
	for _, r := range old["rack"] {
		if have["r"+rowID(r)] {
			if err := updateRow(ctx, tx, "rack", r); err != nil {
				return err
			}
		} else if err := insertRow(ctx, tx, "rack", r); err != nil {
			return fmt.Errorf("store: put back a rack: %w", err)
		}
	}
	// Shelves before what stands on them.
	for _, onShelf := range []bool{false, true} {
		for _, r := range old["rack_item"] {
			if (r["shelf_id"] != nil) != onShelf {
				continue
			}
			if !have["i"+rowID(r)] {
				// Its device may have been removed from the inventory meanwhile.
				if err := dropGone(ctx, tx, r, "device_id", "device"); err != nil {
					return err
				}
				if err := insertRow(ctx, tx, "rack_item", r); err != nil {
					return fmt.Errorf("store: put back an item: %w", err)
				}
				continue
			}
			for _, col := range rackItemDefaults {
				if _, ok := r[col]; !ok {
					r[col] = "" // the snapshot omits the default
				}
			}
			if err := updateRow(ctx, tx, "rack_item", r); err != nil {
				return fmt.Errorf("store: put back an item: %w", err)
			}
		}
	}
	for _, r := range now["rack"] {
		if racks[rowID(r)] == nil {
			if err := exec(`DELETE FROM rack WHERE id = ?`, r["id"]); err != nil {
				return err
			}
		}
	}
	for _, r := range now["room"] {
		if rooms[rowID(r)] == nil { // what was put in it since is where it was, or gone
			if err := exec(`DELETE FROM room WHERE id = ?`, r["id"]); err != nil {
				return err
			}
		}
	}
	for _, r := range old["rack_cable"] {
		if err := dropGone(ctx, tx, r, "jack_id", "floor_item"); err != nil {
			return err
		}
		if r["jack_id"] == nil {
			r["jack_port"] = 0
		}
		if err := insertRow(ctx, tx, "rack_cable", r); err != nil {
			return fmt.Errorf("store: put back a cable: %w", err)
		}
	}
	// What a deleted item took with it, unless it has been set again since.
	for _, t := range rackRefTables {
		for _, r := range old[t] {
			item, rack := r["rack_item_id"], r["rack_id"]
			if t == "device_bmc" {
				item = r["host_item_id"]
			}
			gone := item != nil && !have["i"+fmt.Sprint(item)] || rack != nil && !have["r"+fmt.Sprint(rack)]
			if !gone {
				continue
			}
			if err := insertRow(ctx, tx, t, r); err != nil && !isConstraint(err) {
				return fmt.Errorf("store: put back %s: %w", t, err)
			}
		}
	}
	return nil
}

// dropGone clears a row's reference to something that no longer exists.
func dropGone(ctx context.Context, tx *sql.Tx, row map[string]any, col, table string) error {
	if row[col] == nil {
		return nil
	}
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE id = ?", num(row[col])).Scan(&n); err != nil { //nolint:gosec // a constant
		return err
	}
	if n == 0 {
		row[col] = nil
	}
	return nil
}

// isConstraint: the row's floor or feed is gone, or its place is taken now.
func isConstraint(err error) bool { return strings.Contains(err.Error(), "constraint failed") }

func num(v any) any {
	if n, ok := v.(json.Number); ok {
		if i, err := n.Int64(); err == nil {
			return i
		}
	}
	return v
}
