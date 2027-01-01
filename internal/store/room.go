package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Rooms (decision 0213): places outside the racks that hold gear, like a TV and
// the PC next to it. Kept by the user only. Gear there is a rack item with a
// RoomID instead of a RackID, so its cables, power and controller work as in a
// rack. (A Room is something else: a shape drawn on a floor plan.)

// HomeRoom is a room and the gear in it, oldest first.
type HomeRoom struct {
	ID    int64      `json:"id"`
	Name  string     `json:"name"`
	Group string     `json:"group,omitempty"` // "Upstairs"
	Items []RackItem `json:"items"`
}

// Where says where gear in the room is: "Living room · TV stand", or the room alone.
func (r HomeRoom) Where(it RackItem) string {
	if it.Spot == "" {
		return r.Name
	}
	return r.Name + " · " + it.Spot
}

// Rooms returns every room, by group and name, with its gear.
func (s *Store) Rooms(ctx context.Context) ([]HomeRoom, error) {
	out := []HomeRoom{}
	idx := map[int64]int{}
	err := s.each(ctx, "room", `SELECT id, name, grp FROM room ORDER BY grp, name`, func(rows *sql.Rows) error {
		r := HomeRoom{Items: []RackItem{}}
		if err := rows.Scan(&r.ID, &r.Name, &r.Group); err != nil {
			return err
		}
		idx[r.ID] = len(out)
		out = append(out, r)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = s.eachItem(ctx, `room_id IS NOT NULL ORDER BY room_id, id`, func(it RackItem) {
		if i, ok := idx[it.RoomID]; ok {
			out[i].Items = append(out[i].Items, it)
		}
	})
	return out, err
}

func cleanRoom(name, group string) (string, string, error) {
	name, group = strings.TrimSpace(name), strings.TrimSpace(group)
	switch {
	case name == "":
		return "", "", fmt.Errorf("%w: a room needs a name", ErrInvalid)
	case utf8.RuneCountInString(name) > 80 || utf8.RuneCountInString(group) > 80:
		return "", "", fmt.Errorf("%w: room name and group: at most 80 characters", ErrInvalid)
	}
	return name, group, nil
}

// roomFree refuses a name its group has already. The database compares only
// plain letters without case, so the names are compared here.
func roomFree(ctx context.Context, tx *sql.Tx, name, group string, except int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT name, grp FROM room WHERE id != ?`, except)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var n, g string
		if err := rows.Scan(&n, &g); err != nil {
			return err
		}
		if strings.EqualFold(n, name) && strings.EqualFold(g, group) {
			return fmt.Errorf("%w: there is already a room called %q", ErrConflict, n)
		}
	}
	return rows.Err()
}

// roomName is the name of a room somebody chose, or an error when it's gone.
func roomName(ctx context.Context, tx *sql.Tx, id int64) (string, error) {
	var name string
	err := tx.QueryRowContext(ctx, `SELECT name FROM room WHERE id = ?`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: no such room", ErrInvalid)
	}
	return name, err
}

// inRoom checks an item that goes in a room, and drops what only a rack has. Its
// height and depth stay, for when it goes back in a rack.
func inRoom(ctx context.Context, tx *sql.Tx, it *RackItem) error {
	if it.RackID != 0 || it.ShelfID != 0 {
		return fmt.Errorf("%w: it is in a rack or in a room, not both", ErrInvalid)
	}
	if it.Height < 0 || it.Height > MaxRackUnits {
		return fmt.Errorf("%w: height must be 1 to %d U", ErrInvalid, MaxRackUnits)
	}
	it.Position, it.Slot, it.Side = 0, 0, "front"
	it.Mount, it.Across, it.Cols, it.Edge, it.Orientation = "", "", 0, "", ""
	_, err := roomName(ctx, tx, it.RoomID)
	return err
}

// AddRoom adds an empty room and returns its ID. A name is used once in a group.
func (s *Store) AddRoom(ctx context.Context, name, group string) (int64, error) {
	name, group, err := cleanRoom(name, group)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		if err := roomFree(ctx, tx, name, group, 0); err != nil {
			return "", "", err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO room (name, grp) VALUES (?, ?)`, name, group)
		if err != nil {
			return "", "", fmt.Errorf("store: add room: %w", err)
		}
		id, err = res.LastInsertId()
		return "Added " + name, "", err
	})
	return id, err
}

// UpdateRoom renames a room or puts it in another group. Cables that end at the
// room get its new name.
func (s *Store) UpdateRoom(ctx context.Context, id int64, name, group string) error {
	name, group, err := cleanRoom(name, group)
	if err != nil {
		return err
	}
	return s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		if err := roomFree(ctx, tx, name, group, id); err != nil {
			return "", "", err
		}
		res, err := tx.ExecContext(ctx, `UPDATE room SET name = ?, grp = ? WHERE id = ?`, name, group, id)
		if err != nil {
			return "", "", fmt.Errorf("store: update room: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return "", "", ErrNotFound
		}
		_, err = tx.ExecContext(ctx, `UPDATE rack_cable SET exit = ? WHERE b_room = ?`, name, id)
		return "Changed " + name, fmt.Sprintf("room %d", id), err
	})
}

// DeleteRoom removes a room with the gear in it; a device that gear showed stays
// in the inventory. Cables between two things in the room go too. One that comes
// from elsewhere stays and leaves to the room's old name. Racks that stand in the
// room stay.
func (s *Store) DeleteRoom(ctx context.Context, id int64) error {
	return s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		var name string
		if err := tx.QueryRowContext(ctx, `SELECT name FROM room WHERE id = ?`, id).Scan(&name); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return "", "", ErrNotFound
			}
			return "", "", err
		}
		const here = `(SELECT id FROM rack_item WHERE room_id = ?)`
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`UPDATE rack_cable SET b_item = NULL, b_port = '', exit = ? WHERE b_item IN ` + here + ` AND a_item NOT IN ` + here, []any{name, id, id}},
			// The end that stays is the first one: a cable needs it.
			{`UPDATE rack_cable SET a_item = b_item, a_port = b_port, b_item = NULL, b_port = '', exit = ? WHERE a_item IN ` + here + ` AND b_item NOT IN ` + here, []any{name, id, id}},
			{`DELETE FROM room WHERE id = ?`, []any{id}}, // takes its gear along, and the cables still on it
		} {
			if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
				return "", "", fmt.Errorf("store: delete room: %w", err)
			}
		}
		return "Removed " + name, "", nil
	})
}
