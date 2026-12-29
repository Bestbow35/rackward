package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// The start page (M10, decision 0024): what web pages answered (web_ident,
// written by the home loop), the user's tile choices and links (home_tile,
// written by the API) and small UI settings (ui_setting).

// WebIdent is what a web service or a source's web UI answered when read.
type WebIdent struct {
	Key      string // "service:<id>" | "source:<name>"
	Target   string // the URL that was read
	OK       bool
	Status   int
	App      string // fingerprint slug, "" = not recognised
	Title    string
	FinalURL string
	Icon     []byte // nil = none; only loaded by WebIcon
	IconType string
	IconHash string
	Error    string
	ReadAt   time.Time
	// KeepIcon: leave the stored icon as it is (a failed read).
	KeepIcon bool
}

// WebIdents returns every stored read, without icon bytes.
func (s *Store) WebIdents(ctx context.Context) (map[string]WebIdent, error) {
	out := map[string]WebIdent{}
	err := s.each(ctx, "web idents", `SELECT key, target, ok, status, app, title, final_url, icon_type, icon_hash,
		error, read_at FROM web_ident`, func(rows *sql.Rows) error {
		var w WebIdent
		var ok int
		var read string
		if err := rows.Scan(&w.Key, &w.Target, &ok, &w.Status, &w.App, &w.Title, &w.FinalURL, &w.IconType,
			&w.IconHash, &w.Error, &read); err != nil {
			return err
		}
		w.OK, w.ReadAt = ok == 1, parseTS(read)
		out[w.Key] = w
		return nil
	})
	return out, err
}

// SaveWebIdent stores one read, replacing the previous one for its key.
func (s *Store) SaveWebIdent(ctx context.Context, w WebIdent) error {
	var icon any
	if len(w.Icon) > 0 {
		icon = w.Icon
	} else {
		w.IconType, w.IconHash = "", ""
	}
	if w.KeepIcon {
		_, err := s.db.ExecContext(ctx, `INSERT INTO web_ident (key, target, ok, status, app, title, final_url,
			error, read_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (key) DO UPDATE SET target = excluded.target, ok = excluded.ok, status = excluded.status,
			app = excluded.app, title = excluded.title, final_url = excluded.final_url, error = excluded.error,
			read_at = excluded.read_at`,
			w.Key, w.Target, b2i(w.OK), w.Status, w.App, w.Title, w.FinalURL, w.Error, ts(w.ReadAt))
		if err != nil {
			return fmt.Errorf("store: save web ident: %w", err)
		}
		return nil
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO web_ident (key, target, ok, status, app, title, final_url, icon,
		icon_type, icon_hash, error, read_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET target = excluded.target, ok = excluded.ok, status = excluded.status,
		app = excluded.app, title = excluded.title, final_url = excluded.final_url, icon = excluded.icon,
		icon_type = excluded.icon_type, icon_hash = excluded.icon_hash, error = excluded.error,
		read_at = excluded.read_at`,
		w.Key, w.Target, b2i(w.OK), w.Status, w.App, w.Title, w.FinalURL, icon, w.IconType, w.IconHash, w.Error,
		ts(w.ReadAt))
	if err != nil {
		return fmt.Errorf("store: save web ident: %w", err)
	}
	return nil
}

// PruneWebIdents deletes reads whose key isn't in keep.
func (s *Store) PruneWebIdents(ctx context.Context, keep map[string]bool) (int, error) {
	var drop []string
	if err := s.each(ctx, "web idents", `SELECT key FROM web_ident`, func(rows *sql.Rows) error {
		var k string
		if err := rows.Scan(&k); err != nil {
			return err
		}
		if !keep[k] {
			drop = append(drop, k)
		}
		return nil
	}); err != nil {
		return 0, err
	}
	for _, k := range drop {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM web_ident WHERE key = ?`, k); err != nil {
			return 0, fmt.Errorf("store: prune web idents: %w", err)
		}
	}
	return len(drop), nil
}

// WebIcon returns a stored icon. ErrNotFound if there is none.
func (s *Store) WebIcon(ctx context.Context, key string) (data []byte, typ string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT icon, icon_type FROM web_ident WHERE key = ? AND icon IS NOT NULL`, key).
		Scan(&data, &typ)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", fmt.Errorf("store: web icon: %w", err)
	}
	return data, typ, nil
}

// HomeTile is the user's choices for one tile, or a link added by hand.
type HomeTile struct {
	Key      string
	Name     string // "" = the discovered name
	Category string // "" = the discovered category
	URL      string // links only; "" = a card that only holds widgets (decision 0101)
	// Follow hands a discovered card's click back to discovery: an empty URL
	// on this write then clears the stored click target instead of keeping it.
	Follow   bool
	Hidden   *bool // nil = the tile's default
	Pinned   bool
	Position int // 0 = not placed by the user
	Manual   bool
	// Description is shown under the card's name (M32); Icon is "" (automatic),
	// a bundled icon's name, or "upload" (home_icon).
	Description string
	Icon        string
	// Span is how many grid columns the card takes (decision 0073): 0 = one,
	// 2–4 = that many.
	Span int
	// Color is the card's own colour, "" (the page's) or #rrggbb, and
	// ColorStyle how it is laid on: "" a tint, "gradient" or "solid" (decision 0074).
	Color      string
	ColorStyle string
	// Show is the card's own choice of the lines under its name; a nil
	// field follows the page's (decision 0104).
	Show CardShow
}

// CardShow is a card's choice for each line it can show: nil = as the page
// says, else shown or hidden on this card (decision 0104).
type CardShow struct {
	Address     *bool
	Device      *bool
	Guest       *bool
	Description *bool
}

// args are the four choices as SQL values (NULL = the page's).
func (c CardShow) args() []any {
	v := func(b *bool) any {
		if b == nil {
			return nil
		}
		return b2i(*b)
	}
	return []any{v(c.Address), v(c.Device), v(c.Guest), v(c.Description)}
}

// showCols are home_tile's columns for a CardShow, in args' order.
const showCols = "show_address, show_device, show_guest, show_description"

// scanShow reads the four columns into a CardShow.
type scanShow [4]sql.NullInt64

func (n *scanShow) dest() []any { return []any{&n[0], &n[1], &n[2], &n[3]} }

func (n *scanShow) show() CardShow {
	b := func(x sql.NullInt64) *bool {
		if !x.Valid {
			return nil
		}
		v := x.Int64 == 1
		return &v
	}
	return CardShow{Address: b(n[0]), Device: b(n[1]), Guest: b(n[2]), Description: b(n[3])}
}

// MaxTileSpan is the most columns a card takes.
const MaxTileSpan = 4

// TileColorStyles are the ways a card's colour is laid on.
var TileColorStyles = []string{"", "gradient", "solid"}

// IsHexColor says whether s is a #rrggbb colour.
func IsHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, c := range s[1:] {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Limits on what the user types.
const (
	maxTileName     = 80
	maxTileCategory = 40
	maxTileURL      = 2000
	maxTileDesc     = 200
	maxTileIcon     = 100
)

func (t *HomeTile) clean() error {
	t.Name, t.Category, t.URL = strings.TrimSpace(t.Name), strings.TrimSpace(t.Category), strings.TrimSpace(t.URL)
	t.Description, t.Icon = strings.TrimSpace(t.Description), strings.TrimSpace(t.Icon)
	t.Color = strings.ToLower(strings.TrimSpace(t.Color))
	switch {
	case t.Key == "" || len(t.Key) > 200:
		return fmt.Errorf("%w: a tile needs a key", ErrInvalid)
	case len([]rune(t.Name)) > maxTileName:
		return fmt.Errorf("%w: the name is longer than %d characters", ErrInvalid, maxTileName)
	case len([]rune(t.Category)) > maxTileCategory:
		return fmt.Errorf("%w: the group is longer than %d characters", ErrInvalid, maxTileCategory)
	case len(t.URL) > maxTileURL:
		return fmt.Errorf("%w: the address is too long", ErrInvalid)
	case len([]rune(t.Description)) > maxTileDesc:
		return fmt.Errorf("%w: the description is longer than %d characters", ErrInvalid, maxTileDesc)
	case len(t.Icon) > maxTileIcon:
		return fmt.Errorf("%w: the icon name is too long", ErrInvalid)
	case t.Span < 0 || t.Span > MaxTileSpan:
		return fmt.Errorf("%w: a card takes 1 to %d columns", ErrInvalid, MaxTileSpan)
	case t.Color != "" && !IsHexColor(t.Color):
		return fmt.Errorf("%w: a card's colour is #rrggbb", ErrInvalid)
	case !slices.Contains(TileColorStyles, t.ColorStyle):
		return fmt.Errorf("%w: a card's colour is a tint, a gradient or solid", ErrInvalid)
	}
	if t.Color == "" {
		t.ColorStyle = ""
	}
	if t.Span == 1 {
		t.Span = 0
	}
	if t.Manual {
		if t.Name == "" {
			return fmt.Errorf("%w: a link needs a name", ErrInvalid)
		}
		// No address at all: a card that only holds widgets (decision 0101).
		if t.URL != "" && !strings.HasPrefix(strings.ToLower(t.URL), "http://") && !strings.HasPrefix(strings.ToLower(t.URL), "https://") {
			return fmt.Errorf("%w: a link's address starts with http:// or https://", ErrInvalid)
		}
	} else if t.URL != "" && !strings.HasPrefix(strings.ToLower(t.URL), "http://") && !strings.HasPrefix(strings.ToLower(t.URL), "https://") {
		// A service card carries the wall's click-target override.
		return fmt.Errorf("%w: a card's click target starts with http:// or https://", ErrInvalid)
	}
	return nil
}

// HomeTiles returns every stored tile choice and link, links in the order
// added, as the layout ctx is on has them (decision 0109).
func (s *Store) HomeTiles(ctx context.Context) ([]HomeTile, error) {
	out, err := s.mainTiles(ctx)
	if id := HomeLayoutOf(ctx); id > 0 && err == nil {
		return s.layoutTiles(ctx, id, out)
	}
	return out, err
}

func (s *Store) mainTiles(ctx context.Context) ([]HomeTile, error) {
	var out []HomeTile
	err := s.each(ctx, "home tiles", `SELECT key, name, category, url, hidden, pinned, position, manual, description, icon,
		span, color, color_style, `+showCols+` FROM home_tile ORDER BY created_at, key`, func(rows *sql.Rows) error {
		var t HomeTile
		var hidden sql.NullInt64
		var pinned, manual int
		var show scanShow
		if err := rows.Scan(append([]any{&t.Key, &t.Name, &t.Category, &t.URL, &hidden, &pinned, &t.Position, &manual,
			&t.Description, &t.Icon, &t.Span, &t.Color, &t.ColorStyle}, show.dest()...)...); err != nil {
			return err
		}
		t.Show = show.show()
		if hidden.Valid {
			h := hidden.Int64 == 1
			t.Hidden = &h
		}
		t.Pinned, t.Manual = pinned == 1, manual == 1
		out = append(out, t)
		return nil
	})
	return out, err
}

// SetHomeTile stores the user's choices for a discovered tile (Manual false)
// or edits a link (Manual true, the link must exist). Position is kept. In a
// layout, its group, width, hidden and pinned go to the layout (decision 0109).
func (s *Store) SetHomeTile(ctx context.Context, t HomeTile) error {
	if err := t.clean(); err != nil {
		return err
	}
	if id := HomeLayoutOf(ctx); id > 0 {
		return s.setLayoutTile(ctx, id, t)
	}
	var hidden any
	if t.Hidden != nil {
		hidden = b2i(*t.Hidden)
	}
	if t.Manual {
		args := append([]any{t.Name, t.Category, t.URL, hidden, b2i(t.Pinned), t.Description, t.Icon, t.Span, t.Color,
			t.ColorStyle}, t.Show.args()...)
		res, err := s.db.ExecContext(ctx, `UPDATE home_tile SET name = ?, category = ?, url = ?, hidden = ?, pinned = ?,
			description = ?, icon = ?, span = ?, color = ?, color_style = ?, show_address = ?, show_device = ?,
			show_guest = ?, show_description = ? WHERE key = ? AND manual = 1`, append(args, t.Key)...)
		if err != nil {
			return fmt.Errorf("store: edit link: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	}
	if strings.HasPrefix(t.Key, "link:") {
		return fmt.Errorf("%w: %s is a link", ErrInvalid, t.Key)
	}
	urlSet := `url = CASE WHEN excluded.url != '' THEN excluded.url ELSE home_tile.url END`
	if t.Follow {
		urlSet = "url = excluded.url" // the wall took url: out: the click goes back to the found address, whenever discovery moves it
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO home_tile (key, name, category, hidden, pinned, description, icon, span,
		color, color_style, `+showCols+`, url) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET name = excluded.name, category = excluded.category, hidden = excluded.hidden,
		pinned = excluded.pinned, description = excluded.description, icon = excluded.icon, span = excluded.span,
		color = excluded.color, color_style = excluded.color_style, show_address = excluded.show_address,
		show_device = excluded.show_device, show_guest = excluded.show_guest, show_description = excluded.show_description,
		`+urlSet+`
		WHERE manual = 0`,
		append([]any{t.Key, t.Name, t.Category, hidden, b2i(t.Pinned), t.Description, t.Icon, t.Span, t.Color, t.ColorStyle},
			append(t.Show.args(), t.URL)...)...)
	if err != nil {
		return fmt.Errorf("store: save tile: %w", err)
	}
	return nil
}

// AddHomeLink adds a link by hand and returns its key ("link:<n>"). It's new
// in every layout; the one ctx is on places it last, where it was added.
func (s *Store) AddHomeLink(ctx context.Context, t HomeTile) (string, error) {
	t.Manual = true
	t.Key = "link:new"
	if err := t.clean(); err != nil {
		return "", err
	}
	var key string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var n int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(max(CAST(substr(key, 6) AS INTEGER)), 0) + 1 FROM home_tile
			WHERE key LIKE 'link:%'`).Scan(&n); err != nil {
			return err
		}
		key = fmt.Sprintf("link:%d", n)
		var pos int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(max(position), 0) + 1 FROM home_tile`).Scan(&pos); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO home_tile (key, name, category, url, pinned, position, manual,
			description, icon, span, color, color_style, `+showCols+`) VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			append([]any{key, t.Name, t.Category, t.URL, b2i(t.Pinned), pos, t.Description, t.Icon, t.Span, t.Color,
				t.ColorStyle}, t.Show.args()...)...)
		if id := HomeLayoutOf(ctx); id > 0 && err == nil {
			if err := tx.QueryRowContext(ctx, `SELECT COALESCE(max(position), 0) + 1 FROM home_layout_tile
				WHERE layout_id = ?`, id).Scan(&pos); err != nil {
				return err
			}
			err = putLayoutTile(ctx, tx, id, HomeTile{Key: key, Category: t.Category, Position: pos, Span: t.Span,
				Pinned: t.Pinned})
		}
		return err
	})
	if err != nil {
		return "", fmt.Errorf("store: add link: %w", err)
	}
	return key, nil
}

// DeleteHomeTile removes a link (from every layout), or resets a discovered
// tile to its defaults: in a layout, its shared fields and its place there.
// ErrNotFound if there was nothing stored for the key.
func (s *Store) DeleteHomeTile(ctx context.Context, key string) error {
	id := HomeLayoutOf(ctx)
	if id > 0 && !strings.HasPrefix(key, "link:") {
		return s.inTx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `UPDATE home_tile SET name = '', description = '', icon = '', color = '',
				color_style = '', show_address = NULL, show_device = NULL, show_guest = NULL, show_description = NULL
				WHERE key = ?`, key); err != nil {
				return fmt.Errorf("store: reset tile: %w", err)
			}
			if err := putLayoutTile(ctx, tx, id, HomeTile{Key: key}); err != nil {
				return fmt.Errorf("store: reset tile: %w", err)
			}
			return nil
		})
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM home_tile WHERE key = ?`, key)
		if err != nil {
			return fmt.Errorf("store: delete tile: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if strings.HasPrefix(key, "link:") {
			if _, err := tx.ExecContext(ctx, `DELETE FROM home_layout_tile WHERE tile_key = ?`, key); err != nil {
				return fmt.Errorf("store: delete tile: %w", err)
			}
		}
		return nil
	})
}

// SetHomeOrder gives the keys positions 1..n (the UI sends every tile in its
// new order). Keys of discovered tiles without a stored choice get a row.
func (s *Store) SetHomeOrder(ctx context.Context, keys []string) error {
	if len(keys) > 2000 {
		return fmt.Errorf("%w: too many tiles", ErrInvalid)
	}
	id := HomeLayoutOf(ctx)
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for i, k := range keys {
			if k == "" || len(k) > 200 {
				return fmt.Errorf("%w: a tile needs a key", ErrInvalid)
			}
			if id > 0 {
				if err := ensureLayoutTile(ctx, tx, id, k); err != nil {
					return fmt.Errorf("store: order tiles: %w", err)
				}
				if _, err := tx.ExecContext(ctx, `UPDATE home_layout_tile SET position = ? WHERE layout_id = ?
					AND tile_key = ?`, i+1, id, k); err != nil {
					return fmt.Errorf("store: order tiles: %w", err)
				}
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO home_tile (key, position) VALUES (?, ?)
				ON CONFLICT (key) DO UPDATE SET position = excluded.position`, k, i+1); err != nil {
				return fmt.Errorf("store: order tiles: %w", err)
			}
		}
		return nil
	})
}

// UISetting returns a UI setting, "" if unset. Home's page settings
// (home_look) are the layout ctx is on's (decision 0109).
func (s *Store) UISetting(ctx context.Context, key string) (string, error) {
	var v string
	q, arg := `SELECT value FROM ui_setting WHERE key = ?`, any(key)
	if id := HomeLayoutOf(ctx); id > 0 && key == homeLookKey {
		q, arg = `SELECT look FROM home_layout WHERE id = ?`, id
	}
	err := s.db.QueryRowContext(ctx, q, arg).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: ui setting: %w", err)
	}
	return v, nil
}

// SetUISetting stores a UI setting; "" removes it. Home's page settings
// (home_look) go to the layout ctx is on (decision 0109).
func (s *Store) SetUISetting(ctx context.Context, key, value string) error {
	var err error
	if id := HomeLayoutOf(ctx); id > 0 && key == homeLookKey {
		res, err := s.db.ExecContext(ctx, `UPDATE home_layout SET look = ? WHERE id = ?`, value, id)
		if err != nil {
			return fmt.Errorf("store: set ui setting: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	}
	if value == "" {
		_, err = s.db.ExecContext(ctx, `DELETE FROM ui_setting WHERE key = ?`, key)
	} else {
		_, err = s.db.ExecContext(ctx, `INSERT INTO ui_setting (key, value) VALUES (?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	}
	if err != nil {
		return fmt.Errorf("store: set ui setting: %w", err)
	}
	return nil
}
