package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Layouts per screen (decision 0109). The main layout is home_tile,
// home_group and the home_look setting, as before; another layout holds its
// own page settings (home_layout.look), groups (home_layout_group) and each
// card's group, order, width, hidden and pinned (home_layout_tile). Names,
// icons, colours, a card's lines, links, widgets, bookmarks and the info strip
// are shared.
//
// Which layout Home's reads and writes go to rides in the context
// (WithHomeLayout): HomeTiles, SetHomeTile, AddHomeLink, DeleteHomeTile,
// SetHomeOrder, the group functions and the home_look UI setting follow it, so
// every caller (the API's handlers, Home as YAML, Arrange Home) works on the
// layout being viewed without knowing about layouts.

// HomeLayout is a named layout other than the main one.
type HomeLayout struct {
	ID       int64
	Slug     string // in URLs, fixed when it's made
	Name     string
	Position int
	NewCards string // "show" | "hide": what a card found later does in it
}

// NewCardsChoices are what a card found after a layout was made does in it.
var NewCardsChoices = []string{"show", "hide"}

// Layout limits and names.
const (
	MaxHomeLayouts    = 10 // the main one included
	maxLayoutName     = 40
	MainLayoutSlug    = "main"
	DefaultMainLayout = "Main"
	settingMainLayout = "home_main_layout"
)

type layoutKey struct{}

// WithHomeLayout makes Home's reads and writes in ctx go to a layout (0 =
// the main one).
func WithHomeLayout(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, layoutKey{}, id)
}

// HomeLayoutOf is the layout ctx's Home reads and writes go to (0 = main).
func HomeLayoutOf(ctx context.Context) int64 {
	id, _ := ctx.Value(layoutKey{}).(int64)
	return id
}

// HomeLayouts returns the layouts other than the main one, in order.
func (s *Store) HomeLayouts(ctx context.Context) ([]HomeLayout, error) {
	var out []HomeLayout
	err := s.each(ctx, "home layouts", `SELECT id, slug, name, position, new_cards FROM home_layout
		ORDER BY position, id`, func(rows *sql.Rows) error {
		var l HomeLayout
		if err := rows.Scan(&l.ID, &l.Slug, &l.Name, &l.Position, &l.NewCards); err != nil {
			return err
		}
		out = append(out, l)
		return nil
	})
	return out, err
}

// MainLayoutName is the main layout's name ("Main" until renamed).
func (s *Store) MainLayoutName(ctx context.Context) (string, error) {
	v, err := s.UISetting(WithHomeLayout(ctx, 0), settingMainLayout)
	return cmp.Or(v, DefaultMainLayout), err
}

// cleanLayoutName checks a layout's name against the others' (id: the one
// being renamed, -1 for a new one; 0 is the main layout).
func (s *Store) cleanLayoutName(ctx context.Context, id int64, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > maxLayoutName {
		return "", fmt.Errorf("%w: a layout's name is 1 to %d characters", ErrInvalid, maxLayoutName)
	}
	others, err := s.HomeLayouts(ctx)
	if err != nil {
		return "", err
	}
	main, err := s.MainLayoutName(ctx)
	if err != nil {
		return "", err
	}
	others = append(others, HomeLayout{ID: 0, Name: main})
	for _, o := range others {
		if o.ID != id && strings.EqualFold(o.Name, name) {
			return "", fmt.Errorf("%w: there is a layout called %s already", ErrInvalid, o.Name)
		}
	}
	return name, nil
}

// layoutSlug makes a URL name from a layout's name, unlike any taken one.
func layoutSlug(name string, taken []string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	base := strings.TrimSuffix(b.String(), "-")
	if base == "" {
		base = "layout"
	}
	slug := base
	for n := 2; slug == MainLayoutSlug || slices.Contains(taken, slug); n++ {
		slug = fmt.Sprintf("%s-%d", base, n)
	}
	return slug
}

// AddHomeLayout makes a layout from the one ctx is on: its page settings, its
// groups, and a row for each of its cards (keys: every card it shows now, so
// a card found later is told apart). The new layout shows new cards.
func (s *Store) AddHomeLayout(ctx context.Context, name string, keys []string) (HomeLayout, error) {
	from := HomeLayoutOf(ctx)
	name, err := s.cleanLayoutName(ctx, -1, name)
	if err != nil {
		return HomeLayout{}, err
	}
	all, err := s.HomeLayouts(ctx)
	if err != nil {
		return HomeLayout{}, err
	}
	if len(all)+1 >= MaxHomeLayouts {
		return HomeLayout{}, fmt.Errorf("%w: Home has %d layouts, the most it can have", ErrInvalid, MaxHomeLayouts)
	}
	if len(keys) > 2000 {
		return HomeLayout{}, fmt.Errorf("%w: too many cards", ErrInvalid)
	}
	var taken []string
	for _, l := range all {
		taken = append(taken, l.Slug)
	}
	look, err := s.UISetting(ctx, homeLookKey)
	if err != nil {
		return HomeLayout{}, err
	}
	tiles, err := s.HomeTiles(ctx)
	if err != nil {
		return HomeLayout{}, err
	}
	hideNew, err := s.HomeNewCardsHidden(ctx)
	if err != nil {
		return HomeLayout{}, err
	}
	l := HomeLayout{Slug: layoutSlug(name, taken), Name: name, NewCards: "show"}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO home_layout (slug, name, position, new_cards, look)
			VALUES (?, ?, (SELECT COALESCE(max(position), 0) + 1 FROM home_layout), 'show', ?)`, l.Slug, l.Name, look)
		if err != nil {
			return err
		}
		if l.ID, err = res.LastInsertId(); err != nil {
			return err
		}
		cols := `name, position, columns, collapsed, own, style, icon, tab, hide_header, parent, width`
		if from == 0 {
			_, err = tx.ExecContext(ctx, `INSERT INTO home_layout_group (layout_id, `+cols+`) SELECT ?, `+cols+`
				FROM home_group`, l.ID)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO home_layout_group (layout_id, `+cols+`) SELECT ?, `+cols+`
				FROM home_layout_group WHERE layout_id = ?`, l.ID, from)
		}
		if err != nil {
			return err
		}
		have := map[string]bool{}
		for _, t := range tiles {
			have[t.Key] = true
			if err := putLayoutTile(ctx, tx, l.ID, t); err != nil {
				return err
			}
		}
		for _, k := range keys {
			if k == "" || len(k) > 200 || have[k] {
				continue
			}
			have[k] = true
			t := HomeTile{Key: k}
			if hideNew {
				t.Hidden = &hideNew
			}
			if err := putLayoutTile(ctx, tx, l.ID, t); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return HomeLayout{}, fmt.Errorf("store: add layout: %w", err)
	}
	return l, nil
}

// putLayoutTile stores a card's layout fields in a layout.
func putLayoutTile(ctx context.Context, tx *sql.Tx, id int64, t HomeTile) error {
	var hidden any
	if t.Hidden != nil {
		hidden = b2i(*t.Hidden)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO home_layout_tile (layout_id, tile_key, category, position, span, hidden,
		pinned) VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (layout_id, tile_key) DO UPDATE SET category = excluded.category,
		position = excluded.position, span = excluded.span, hidden = excluded.hidden, pinned = excluded.pinned`,
		id, t.Key, t.Category, t.Position, t.Span, hidden, b2i(t.Pinned))
	return err
}

// UpdateHomeLayout renames a layout and sets what new cards do in it (ID 0:
// the main layout, whose name only changes).
func (s *Store) UpdateHomeLayout(ctx context.Context, l HomeLayout) error {
	name, err := s.cleanLayoutName(ctx, l.ID, l.Name)
	if err != nil {
		return err
	}
	if l.ID == 0 {
		if name == DefaultMainLayout {
			name = ""
		}
		return s.SetUISetting(WithHomeLayout(ctx, 0), settingMainLayout, name)
	}
	if !slices.Contains(NewCardsChoices, l.NewCards) {
		return fmt.Errorf("%w: new cards show or stay hidden", ErrInvalid)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE home_layout SET name = ?, new_cards = ? WHERE id = ?`, name, l.NewCards, l.ID)
	if err != nil {
		return fmt.Errorf("store: edit layout: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteHomeLayout removes a layout (the main one can't be).
func (s *Store) DeleteHomeLayout(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM home_layout WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete layout: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetHomeLayoutOrder gives the layouts positions 1..n (the main one is first).
func (s *Store) SetHomeLayoutOrder(ctx context.Context, ids []int64) error {
	if len(ids) > MaxHomeLayouts {
		return fmt.Errorf("%w: too many layouts", ErrInvalid)
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for i, id := range ids {
			if _, err := tx.ExecContext(ctx, `UPDATE home_layout SET position = ? WHERE id = ?`, i+1, id); err != nil {
				return fmt.Errorf("store: order layouts: %w", err)
			}
		}
		return nil
	})
}

// HomeNewCardsHidden says the layout ctx is on keeps a card found after it
// was made hidden (never for the main layout).
func (s *Store) HomeNewCardsHidden(ctx context.Context) (bool, error) {
	id := HomeLayoutOf(ctx)
	if id == 0 {
		return false, nil
	}
	var nc string
	err := s.db.QueryRowContext(ctx, `SELECT new_cards FROM home_layout WHERE id = ?`, id).Scan(&nc)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("store: layout: %w", err)
	}
	return nc == "hide", nil
}

// layoutTiles merges a layout's rows into the main tiles: shared fields from
// the main row, the rest from the layout's (a card without one is new there:
// at the end of its discovered group, one column, hidden if the layout keeps
// new cards hidden). Rows only the layout has come last.
func (s *Store) layoutTiles(ctx context.Context, id int64, main []HomeTile) ([]HomeTile, error) {
	hideNew, err := s.HomeNewCardsHidden(ctx)
	if err != nil {
		return nil, err
	}
	rows := map[string]HomeTile{}
	var keys []string
	err = s.each(ctx, "home layout tiles", `SELECT tile_key, category, position, span, hidden, pinned
		FROM home_layout_tile WHERE layout_id = ? ORDER BY tile_key`, func(r *sql.Rows) error {
		var t HomeTile
		var hidden sql.NullInt64
		var pinned int
		if err := r.Scan(&t.Key, &t.Category, &t.Position, &t.Span, &hidden, &pinned); err != nil {
			return err
		}
		if hidden.Valid {
			h := hidden.Int64 == 1
			t.Hidden = &h
		}
		t.Pinned = pinned == 1
		rows[t.Key] = t
		keys = append(keys, t.Key)
		return nil
	}, id)
	if err != nil {
		return nil, err
	}
	out := make([]HomeTile, 0, len(main)+len(rows))
	for _, t := range main {
		r, ok := rows[t.Key]
		if !ok {
			r = HomeTile{}
			if t.Manual {
				r.Category = t.Category // a link has no discovered group
			}
			if hideNew {
				r.Hidden = &hideNew
			}
		}
		delete(rows, t.Key)
		t.Category, t.Position, t.Span, t.Hidden, t.Pinned = r.Category, r.Position, r.Span, r.Hidden, r.Pinned
		out = append(out, t)
	}
	for _, k := range keys {
		if r, ok := rows[k]; ok && !strings.HasPrefix(k, "link:") {
			out = append(out, r)
		}
	}
	return out, nil
}

// ensureLayoutTile gives a card a row in a layout, as it shows there now.
func ensureLayoutTile(ctx context.Context, tx *sql.Tx, id int64, key string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO home_layout_tile (layout_id, tile_key, category, hidden)
		SELECT ?, ?, COALESCE((SELECT category FROM home_tile WHERE key = ? AND manual = 1), ''),
			(SELECT CASE new_cards WHEN 'hide' THEN 1 END FROM home_layout WHERE id = ?)
		ON CONFLICT (layout_id, tile_key) DO NOTHING`, id, key, key, id)
	return err
}

// setLayoutTile stores a card's shared fields in its main row (keeping the
// main layout's group, order, width, hidden and pinned) and the rest in the
// layout's.
func (s *Store) setLayoutTile(ctx context.Context, id int64, t HomeTile) error {
	var hidden any
	if t.Hidden != nil {
		hidden = b2i(*t.Hidden)
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		shared := append([]any{t.Name, t.URL, t.Description, t.Icon, t.Color, t.ColorStyle}, t.Show.args()...)
		urlSet := `url = CASE WHEN excluded.url != '' THEN excluded.url ELSE home_tile.url END`
		if t.Follow {
			urlSet = "url = excluded.url" // the wall took url: out: the click follows discovery, wherever the app's address moves
		}
		if t.Manual {
			res, err := tx.ExecContext(ctx, `UPDATE home_tile SET name = ?, url = ?, description = ?, icon = ?, color = ?,
				color_style = ?, show_address = ?, show_device = ?, show_guest = ?, show_description = ?
				WHERE key = ? AND manual = 1`, append(shared, t.Key)...)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return ErrNotFound
			}
		} else {
			if strings.HasPrefix(t.Key, "link:") {
				return fmt.Errorf("%w: %s is a link", ErrInvalid, t.Key)
			}
			// Nothing shared to keep: no main row is made for it (only a stored one changes).
			if !t.Follow && t.URL == "" && t.Name == "" && t.Description == "" && t.Icon == "" && t.Color == "" && t.Show == (CardShow{}) {
				if _, err := tx.ExecContext(ctx, `UPDATE home_tile SET name = '', description = '', icon = '', color = '',
					color_style = '', show_address = NULL, show_device = NULL, show_guest = NULL, show_description = NULL
					WHERE key = ? AND manual = 0`, t.Key); err != nil {
					return err
				}
			} else if _, err := tx.ExecContext(ctx, `INSERT INTO home_tile (name, url, description, icon, color, color_style,
				`+showCols+`, key) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (key) DO UPDATE SET name = excluded.name, description = excluded.description,
				icon = excluded.icon, color = excluded.color, color_style = excluded.color_style,
				show_address = excluded.show_address, show_device = excluded.show_device, show_guest = excluded.show_guest,
				show_description = excluded.show_description,
				`+urlSet+` WHERE manual = 0`, append(shared, t.Key)...); err != nil {
				return err
			}
		}
		if err := ensureLayoutTile(ctx, tx, id, t.Key); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE home_layout_tile SET category = ?, span = ?, hidden = ?, pinned = ?
			WHERE layout_id = ? AND tile_key = ?`, t.Category, t.Span, hidden, b2i(t.Pinned), id, t.Key)
		return err
	})
}

// layoutGroups returns a layout's groups, in order.
func (s *Store) layoutGroups(ctx context.Context, id int64) ([]HomeGroup, error) {
	var out []HomeGroup
	err := s.each(ctx, "home layout groups", `SELECT name, position, columns, collapsed, own, style, icon, tab,
		hide_header, parent, width FROM home_layout_group WHERE layout_id = ? ORDER BY position, name`,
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
		}, id)
	return out, err
}

// setLayoutGroup is SetHomeGroup in a layout (g already checked).
func (s *Store) setLayoutGroup(ctx context.Context, id int64, g HomeGroup) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if g.Parent != "" {
			var up string
			err := tx.QueryRowContext(ctx, `SELECT parent FROM home_layout_group WHERE layout_id = ? AND name = ?`, id,
				g.Parent).Scan(&up)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("store: save group: %w", err)
			}
			if up != "" {
				return fmt.Errorf("%w: %s sits inside %s, and groups go only one level deep", ErrInvalid, g.Parent, up)
			}
			var kids int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM home_layout_group WHERE layout_id = ? AND parent = ?`,
				id, g.Name).Scan(&kids); err != nil {
				return fmt.Errorf("store: save group: %w", err)
			}
			if kids > 0 {
				return fmt.Errorf("%w: %s has groups inside it, and groups go only one level deep", ErrInvalid, g.Name)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO home_layout_group (layout_id, name, position, own) VALUES (?, ?,
				(SELECT COALESCE(max(position), 0) + 1 FROM home_layout_group WHERE layout_id = ?), 1)
				ON CONFLICT (layout_id, name) DO NOTHING`, id, g.Parent, id); err != nil {
				return fmt.Errorf("store: save group: %w", err)
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO home_layout_group (layout_id, name, position, columns, collapsed, own,
			style, icon, tab, hide_header, parent, width) VALUES (?, ?,
			(SELECT COALESCE(max(position), 0) + 1 FROM home_layout_group WHERE layout_id = ?), ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (layout_id, name) DO UPDATE SET columns = excluded.columns, collapsed = excluded.collapsed,
			own = max(home_layout_group.own, excluded.own), style = excluded.style, icon = excluded.icon,
			tab = excluded.tab, hide_header = excluded.hide_header, parent = excluded.parent, width = excluded.width`,
			id, g.Name, id, g.Columns, b2i(g.Collapsed), b2i(g.Own), g.Style, g.Icon, g.Tab, b2i(g.HideHeader), g.Parent,
			g.Width)
		if err != nil {
			return fmt.Errorf("store: save group: %w", err)
		}
		return nil
	})
}
