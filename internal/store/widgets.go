package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Home widgets, groups and uploaded icons (M32, decision 0065). Written only
// by the API; widget values are never stored.

// HomeWidget is one widget on a card. Secrets hold sealed values
// (internal/secret); Settings, Fields and Custom are the widgets package's
// JSON, stored as they are.
type HomeWidget struct {
	ID         int64
	TileKey    string
	Slug       string
	URL        string
	Insecure   bool
	Secrets    map[string]string // input → sealed value
	Settings   map[string]string
	Fields     json.RawMessage // [] = the widget's defaults
	Custom     json.RawMessage
	Interval   int // seconds, ≥ 10
	ListLen    int
	BorrowKind string // "" | "source" | "media"
	BorrowName string
	Position   int
}

// Limits on a widget.
const (
	maxWidgetsPerTile = 8
	maxWidgetJSON     = 64 << 10
	MinWidgetInterval = 10
)

func (w *HomeWidget) clean() error {
	w.TileKey, w.Slug, w.URL = strings.TrimSpace(w.TileKey), strings.TrimSpace(w.Slug), strings.TrimSpace(w.URL)
	if len(w.Fields) == 0 {
		w.Fields = json.RawMessage("[]")
	}
	if len(w.Custom) == 0 {
		w.Custom = json.RawMessage("[]")
	}
	switch {
	case w.TileKey == "" || len(w.TileKey) > 200:
		return fmt.Errorf("%w: a widget needs a card", ErrInvalid)
	case w.Slug == "" || len(w.Slug) > 60:
		return fmt.Errorf("%w: a widget needs a kind", ErrInvalid)
	case len(w.URL) > maxTileURL:
		return fmt.Errorf("%w: the address is too long", ErrInvalid)
	case w.Interval < MinWidgetInterval:
		return fmt.Errorf("%w: read every %d seconds at least", ErrInvalid, MinWidgetInterval)
	case w.Interval > 86400:
		return fmt.Errorf("%w: read at least once a day", ErrInvalid)
	case w.ListLen < 0 || w.ListLen > 50:
		return fmt.Errorf("%w: lists hold 1 to 50 entries", ErrInvalid)
	case w.BorrowKind != "" && w.BorrowKind != "source" && w.BorrowKind != "media":
		return fmt.Errorf("%w: borrow from a source or a media app", ErrInvalid)
	case (w.BorrowKind == "") != (w.BorrowName == ""):
		return fmt.Errorf("%w: name the source to use", ErrInvalid)
	case len(w.Fields) > maxWidgetJSON || len(w.Custom) > maxWidgetJSON:
		return fmt.Errorf("%w: too many fields", ErrInvalid)
	case !json.Valid(w.Fields) || !json.Valid(w.Custom):
		return fmt.Errorf("%w: fields aren't JSON", ErrInvalid)
	}
	return nil
}

func jsonMap(m map[string]string) (string, error) {
	if m == nil {
		m = map[string]string{}
	}
	b, err := json.Marshal(m)
	return string(b), err
}

const widgetCols = `id, tile_key, slug, url, insecure, secrets, settings, fields, custom, interval_s, list_len,
	borrow_kind, borrow_name, position`

func scanWidget(row interface{ Scan(...any) error }) (HomeWidget, error) {
	var w HomeWidget
	var ins int
	var secrets, settings, fields, custom string
	if err := row.Scan(&w.ID, &w.TileKey, &w.Slug, &w.URL, &ins, &secrets, &settings, &fields, &custom, &w.Interval,
		&w.ListLen, &w.BorrowKind, &w.BorrowName, &w.Position); err != nil {
		return w, err
	}
	w.Insecure = ins == 1
	w.Fields, w.Custom = json.RawMessage(fields), json.RawMessage(custom)
	if err := json.Unmarshal([]byte(secrets), &w.Secrets); err != nil {
		return w, fmt.Errorf("widget %d secrets: %w", w.ID, err)
	}
	if err := json.Unmarshal([]byte(settings), &w.Settings); err != nil {
		return w, fmt.Errorf("widget %d settings: %w", w.ID, err)
	}
	return w, nil
}

// HomeWidgets returns every widget, by card and position.
func (s *Store) HomeWidgets(ctx context.Context) ([]HomeWidget, error) {
	var out []HomeWidget
	err := s.each(ctx, "home widgets", `SELECT `+widgetCols+` FROM home_widget ORDER BY tile_key, position, id`,
		func(rows *sql.Rows) error {
			w, err := scanWidget(rows)
			if err != nil {
				return err
			}
			out = append(out, w)
			return nil
		})
	return out, err
}

// HomeWidget returns one widget. ErrNotFound if there is none.
func (s *Store) HomeWidget(ctx context.Context, id int64) (HomeWidget, error) {
	w, err := scanWidget(s.db.QueryRowContext(ctx, `SELECT `+widgetCols+` FROM home_widget WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return w, ErrNotFound
	}
	if err != nil {
		return w, fmt.Errorf("store: home widget: %w", err)
	}
	return w, nil
}

// AddHomeWidget adds a widget at the end of its card and returns its ID.
// seal seals its secrets once the ID is known (they are bound to it).
func (s *Store) AddHomeWidget(ctx context.Context, w HomeWidget, seal func(id int64, plain map[string]string) (map[string]string, error)) (int64, error) {
	if err := w.clean(); err != nil {
		return 0, err
	}
	var id int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var n, pos int
		if err := tx.QueryRowContext(ctx, `SELECT count(*), COALESCE(max(position), 0) + 1 FROM home_widget WHERE tile_key = ?`,
			w.TileKey).Scan(&n, &pos); err != nil {
			return err
		}
		if n >= maxWidgetsPerTile {
			return fmt.Errorf("%w: a card holds %d widgets at most", ErrInvalid, maxWidgetsPerTile)
		}
		settings, err := jsonMap(w.Settings)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO home_widget (tile_key, slug, url, insecure, settings, fields, custom,
			interval_s, list_len, borrow_kind, borrow_name, position) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			w.TileKey, w.Slug, w.URL, b2i(w.Insecure), settings, string(w.Fields), string(w.Custom), w.Interval, w.ListLen,
			w.BorrowKind, w.BorrowName, pos)
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		sealed := map[string]string{}
		if seal != nil && len(w.Secrets) > 0 {
			if sealed, err = seal(id, w.Secrets); err != nil {
				return err
			}
		}
		secrets, err := jsonMap(sealed)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE home_widget SET secrets = ? WHERE id = ?`, secrets, id)
		return err
	})
	if err != nil {
		if errors.Is(err, ErrInvalid) {
			return 0, err
		}
		return 0, fmt.Errorf("store: add widget: %w", err)
	}
	return id, nil
}

// UpdateHomeWidget replaces a widget's settings (Secrets: already sealed,
// the whole set). Its card and position are kept.
func (s *Store) UpdateHomeWidget(ctx context.Context, w HomeWidget) error {
	if w.TileKey == "" {
		w.TileKey = "-" // not changed here
	}
	if err := w.clean(); err != nil {
		return err
	}
	secrets, err := jsonMap(w.Secrets)
	if err != nil {
		return err
	}
	settings, err := jsonMap(w.Settings)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE home_widget SET slug = ?, url = ?, insecure = ?, secrets = ?, settings = ?,
		fields = ?, custom = ?, interval_s = ?, list_len = ?, borrow_kind = ?, borrow_name = ? WHERE id = ?`,
		w.Slug, w.URL, b2i(w.Insecure), secrets, settings, string(w.Fields), string(w.Custom), w.Interval, w.ListLen,
		w.BorrowKind, w.BorrowName, w.ID)
	if err != nil {
		return fmt.Errorf("store: edit widget: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteHomeWidget removes a widget (and its sealed secrets).
func (s *Store) DeleteHomeWidget(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM home_widget WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete widget: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// otherWidgets lists a card's widgets but one, in order.
func otherWidgets(ctx context.Context, tx *sql.Tx, tile string, id int64) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM home_widget WHERE tile_key = ? AND id != ? ORDER BY position, id`, tile, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var x int64
		if err := rows.Scan(&x); err != nil {
			return nil, err
		}
		ids = append(ids, x)
	}
	return ids, rows.Err()
}

// MoveHomeWidget puts a widget at position pos on its card (1 = first).
func (s *Store) MoveHomeWidget(ctx context.Context, id int64, pos int) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var tile string
		if err := tx.QueryRowContext(ctx, `SELECT tile_key FROM home_widget WHERE id = ?`, id).Scan(&tile); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		ids, err := otherWidgets(ctx, tx, tile, id)
		if err != nil {
			return err
		}
		pos = max(1, min(pos, len(ids)+1))
		ids = append(ids[:pos-1], append([]int64{id}, ids[pos-1:]...)...)
		for i, x := range ids {
			if _, err := tx.ExecContext(ctx, `UPDATE home_widget SET position = ? WHERE id = ?`, i+1, x); err != nil {
				return err
			}
		}
		return nil
	})
}

// HomeGroup is a group's look on Home (services and bookmarks share names,
// as in Homepage's layout).
type HomeGroup struct {
	Name      string
	Position  int
	Columns   int // 0 = as many as fit
	Collapsed bool
	Own       bool // made by the user (not a category or device)
	// M36: Style "" / "row" (cards side by side) or "column" (stacked); Icon
	// a bundled icon's name; Tab the tab it shows on ("" = every tab).
	Style      string
	Icon       string
	Tab        string
	HideHeader bool
	// Decision 0082: Parent is the group this one sits inside ("" = the page;
	// one level only), Width how much of its row it takes in twelfths (0 =
	// automatic, else one of GroupWidths).
	Parent string
	Width  int
}

// GroupWidths are a group's widths in twelfths of its row (¼ ⅓ ½ ⅔ ¾ and the
// whole row); 0 is automatic.
var GroupWidths = []int{3, 4, 6, 8, 9, 12}

// Limits on a group.
const (
	maxGroupTab  = 40
	maxGroupIcon = 100
)

// HomeGroups returns every stored group, in order: the layout ctx is on's
// (decision 0109).
func (s *Store) HomeGroups(ctx context.Context) ([]HomeGroup, error) {
	if id := HomeLayoutOf(ctx); id > 0 {
		return s.layoutGroups(ctx, id)
	}
	var out []HomeGroup
	err := s.each(ctx, "home groups", `SELECT name, position, columns, collapsed, own, style, icon, tab, hide_header,
		parent, width FROM home_group ORDER BY position, name`,
		func(rows *sql.Rows) error {
			var g HomeGroup
			var c, o, hh int
			if err := rows.Scan(&g.Name, &g.Position, &g.Columns, &c, &o, &g.Style, &g.Icon, &g.Tab, &hh, &g.Parent,
				&g.Width); err != nil {
				return err
			}
			g.Collapsed, g.Own, g.HideHeader = c == 1, o == 1, hh == 1
			out = append(out, g)
			return nil
		})
	return out, err
}

// SetHomeGroup stores a group's look (a new group goes last). A group goes
// inside another only when that one sits on the page and this one holds no
// groups (decision 0082: one level).
func (s *Store) SetHomeGroup(ctx context.Context, g HomeGroup) error {
	g.Name, g.Tab, g.Icon = strings.TrimSpace(g.Name), strings.TrimSpace(g.Tab), strings.TrimSpace(g.Icon)
	g.Parent = strings.TrimSpace(g.Parent)
	switch {
	case g.Name == "" || len([]rune(g.Name)) > maxTileCategory:
		return fmt.Errorf("%w: a group's name is 1 to %d characters", ErrInvalid, maxTileCategory)
	case g.Columns < 0 || g.Columns > 8:
		return fmt.Errorf("%w: 0 to 8 columns", ErrInvalid)
	case g.Style != "" && g.Style != "row" && g.Style != "column":
		return fmt.Errorf("%w: a group's style is row or column", ErrInvalid)
	case len([]rune(g.Tab)) > maxGroupTab:
		return fmt.Errorf("%w: a tab's name is at most %d characters", ErrInvalid, maxGroupTab)
	case len(g.Icon) > maxGroupIcon:
		return fmt.Errorf("%w: the icon name is too long", ErrInvalid)
	case g.Width != 0 && !slices.Contains(GroupWidths, g.Width):
		return fmt.Errorf("%w: a group's width is automatic or 3, 4, 6, 8, 9 or 12 twelfths of its row", ErrInvalid)
	case len([]rune(g.Parent)) > maxTileCategory:
		return fmt.Errorf("%w: a group's name is 1 to %d characters", ErrInvalid, maxTileCategory)
	case g.Parent == g.Name:
		return fmt.Errorf("%w: a group can't sit inside itself", ErrInvalid)
	}
	if id := HomeLayoutOf(ctx); id > 0 {
		return s.setLayoutGroup(ctx, id, g)
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if g.Parent != "" {
			var up string
			err := tx.QueryRowContext(ctx, `SELECT parent FROM home_group WHERE name = ?`, g.Parent).Scan(&up)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("store: save group: %w", err)
			}
			if up != "" {
				return fmt.Errorf("%w: %s sits inside %s, and groups go only one level deep", ErrInvalid, g.Parent, up)
			}
			var kids int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM home_group WHERE parent = ?`, g.Name).Scan(&kids); err != nil {
				return fmt.Errorf("store: save group: %w", err)
			}
			if kids > 0 {
				return fmt.Errorf("%w: %s has groups inside it, and groups go only one level deep", ErrInvalid, g.Name)
			}
			// The group it goes in is kept, so it stays a place even with no cards of its own.
			if _, err := tx.ExecContext(ctx, `INSERT INTO home_group (name, position, own) VALUES (?,
				(SELECT COALESCE(max(position), 0) + 1 FROM home_group), 1) ON CONFLICT (name) DO NOTHING`, g.Parent); err != nil {
				return fmt.Errorf("store: save group: %w", err)
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO home_group (name, position, columns, collapsed, own, style, icon, tab,
			hide_header, parent, width) VALUES (?, (SELECT COALESCE(max(position), 0) + 1 FROM home_group), ?, ?, ?, ?, ?, ?,
			?, ?, ?)
			ON CONFLICT (name) DO UPDATE SET columns = excluded.columns, collapsed = excluded.collapsed,
			own = max(home_group.own, excluded.own), style = excluded.style, icon = excluded.icon, tab = excluded.tab,
			hide_header = excluded.hide_header, parent = excluded.parent, width = excluded.width`, g.Name, g.Columns,
			b2i(g.Collapsed), b2i(g.Own), g.Style, g.Icon, g.Tab, b2i(g.HideHeader), g.Parent, g.Width)
		if err != nil {
			return fmt.Errorf("store: save group: %w", err)
		}
		return nil
	})
}

// SetHomeGroupOrder gives the named groups positions 1..n.
func (s *Store) SetHomeGroupOrder(ctx context.Context, names []string) error {
	if len(names) > 500 {
		return fmt.Errorf("%w: too many groups", ErrInvalid)
	}
	id := HomeLayoutOf(ctx)
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for i, n := range names {
			n = strings.TrimSpace(n)
			if n == "" || len([]rune(n)) > maxTileCategory {
				return fmt.Errorf("%w: a group's name is 1 to %d characters", ErrInvalid, maxTileCategory)
			}
			q, args := `INSERT INTO home_group (name, position) VALUES (?, ?)
				ON CONFLICT (name) DO UPDATE SET position = excluded.position`, []any{n, i + 1}
			if id > 0 {
				q, args = `INSERT INTO home_layout_group (layout_id, name, position) VALUES (?, ?, ?)
				ON CONFLICT (layout_id, name) DO UPDATE SET position = excluded.position`, []any{id, n, i + 1}
			}
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return fmt.Errorf("store: order groups: %w", err)
			}
		}
		return nil
	})
}

// DeleteHomeGroup forgets a group's look (an own group is removed; its cards
// keep their group name until moved). The groups inside it go back on the
// page (decision 0082).
func (s *Store) DeleteHomeGroup(ctx context.Context, name string) error {
	id := HomeLayoutOf(ctx)
	del, up, args := `DELETE FROM home_group WHERE name = ?`, `UPDATE home_group SET parent = '' WHERE parent = ?`,
		[]any{name}
	if id > 0 {
		del = `DELETE FROM home_layout_group WHERE name = ? AND layout_id = ?`
		up = `UPDATE home_layout_group SET parent = '' WHERE parent = ? AND layout_id = ?`
		args = append(args, id)
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, del, args...)
		if err != nil {
			return fmt.Errorf("store: delete group: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, up, args...); err != nil {
			return fmt.Errorf("store: delete group: %w", err)
		}
		return nil
	})
}

// HomeIcon is an icon uploaded for a card.
type HomeIcon struct {
	TileKey string
	Variant string // "main" | "other"
	Data    []byte
	Type    string
	Hash    string
}

// SetHomeIcon stores an uploaded icon.
func (s *Store) SetHomeIcon(ctx context.Context, ic HomeIcon) error {
	if ic.Variant != "main" && ic.Variant != "other" {
		return fmt.Errorf("%w: icon variant", ErrInvalid)
	}
	if ic.TileKey == "" || len(ic.TileKey) > 200 || len(ic.Data) == 0 {
		return fmt.Errorf("%w: an icon needs a card and an image", ErrInvalid)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO home_icon (tile_key, variant, data, type, hash) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (tile_key, variant) DO UPDATE SET data = excluded.data, type = excluded.type, hash = excluded.hash`,
		ic.TileKey, ic.Variant, ic.Data, ic.Type, ic.Hash)
	if err != nil {
		return fmt.Errorf("store: save icon: %w", err)
	}
	return nil
}

// HomeIconData returns an uploaded icon. ErrNotFound if there is none.
func (s *Store) HomeIconData(ctx context.Context, tileKey, variant string) (HomeIcon, error) {
	ic := HomeIcon{TileKey: tileKey, Variant: variant}
	err := s.db.QueryRowContext(ctx, `SELECT data, type, hash FROM home_icon WHERE tile_key = ? AND variant = ?`,
		tileKey, variant).Scan(&ic.Data, &ic.Type, &ic.Hash)
	if errors.Is(err, sql.ErrNoRows) {
		return ic, ErrNotFound
	}
	if err != nil {
		return ic, fmt.Errorf("store: icon: %w", err)
	}
	return ic, nil
}

// HomeIconHashes returns the hash of every uploaded icon by card, then variant.
func (s *Store) HomeIconHashes(ctx context.Context) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	err := s.each(ctx, "home icons", `SELECT tile_key, variant, hash FROM home_icon`, func(rows *sql.Rows) error {
		var k, v, h string
		if err := rows.Scan(&k, &v, &h); err != nil {
			return err
		}
		if out[k] == nil {
			out[k] = map[string]string{}
		}
		out[k][v] = h
		return nil
	})
	return out, err
}

// DeleteHomeIcon removes an uploaded icon ("" variant = both).
func (s *Store) DeleteHomeIcon(ctx context.Context, tileKey, variant string) error {
	q, args := `DELETE FROM home_icon WHERE tile_key = ?`, []any{tileKey}
	if variant != "" {
		q, args = q+` AND variant = ?`, append(args, variant)
	}
	if _, err := s.db.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("store: delete icon: %w", err)
	}
	return nil
}
