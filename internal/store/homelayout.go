package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// Home's info strip, bookmarks and background image (M36, decisions 0065,
// 0072). Written only by the API.

// HomeBookmark is one link in a bookmark group.
type HomeBookmark struct {
	ID          int64  `json:"id"`
	Group       string `json:"group"`
	Name        string `json:"name"`
	Abbr        string `json:"abbr"`        // up to 3 characters, shown when there's no icon
	Icon        string `json:"icon"`        // a bundled icon's name, "" = none
	URL         string `json:"url"`         // http(s)
	Description string `json:"description"` // shown under the name
	Position    int    `json:"position"`
}

// Limits on bookmarks and the info strip.
const (
	maxBookmarks     = 500
	maxBookmarkAbbr  = 3
	MaxInfoItems     = 16
	maxInfoSettings  = 8 << 10
	MaxHomeBgImage   = MaxFloorImage
	infoWidgetTile   = "info"
	maxBookmarkGroup = maxTileCategory
)

// InfoWidgetTile is the card key of the info strip's widgets.
const InfoWidgetTile = infoWidgetTile

func (b *HomeBookmark) clean() error {
	b.Group, b.Name, b.URL = strings.TrimSpace(b.Group), strings.TrimSpace(b.Name), strings.TrimSpace(b.URL)
	b.Abbr, b.Icon, b.Description = strings.TrimSpace(b.Abbr), strings.TrimSpace(b.Icon), strings.TrimSpace(b.Description)
	low := strings.ToLower(b.URL)
	switch {
	case b.Group == "" || len([]rune(b.Group)) > maxBookmarkGroup:
		return fmt.Errorf("%w: a bookmark's group is 1 to %d characters", ErrInvalid, maxBookmarkGroup)
	case b.Name == "" || len([]rune(b.Name)) > maxTileName:
		return fmt.Errorf("%w: a bookmark's name is 1 to %d characters", ErrInvalid, maxTileName)
	case !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://"):
		return fmt.Errorf("%w: a bookmark's address starts with http:// or https://", ErrInvalid)
	case len(b.URL) > maxTileURL:
		return fmt.Errorf("%w: the address is too long", ErrInvalid)
	case len([]rune(b.Abbr)) > maxBookmarkAbbr:
		return fmt.Errorf("%w: an abbreviation is at most %d characters", ErrInvalid, maxBookmarkAbbr)
	case len(b.Icon) > maxTileIcon:
		return fmt.Errorf("%w: the icon name is too long", ErrInvalid)
	case len([]rune(b.Description)) > maxTileDesc:
		return fmt.Errorf("%w: the description is longer than %d characters", ErrInvalid, maxTileDesc)
	}
	return nil
}

// HomeBookmarks returns every bookmark, in order.
func (s *Store) HomeBookmarks(ctx context.Context) ([]HomeBookmark, error) {
	out := []HomeBookmark{}
	err := s.each(ctx, "home bookmarks", `SELECT id, grp, name, abbr, icon, url, description, position FROM home_bookmark
		ORDER BY position, id`, func(rows *sql.Rows) error {
		var b HomeBookmark
		if err := rows.Scan(&b.ID, &b.Group, &b.Name, &b.Abbr, &b.Icon, &b.URL, &b.Description, &b.Position); err != nil {
			return err
		}
		out = append(out, b)
		return nil
	})
	return out, err
}

// AddHomeBookmark adds a bookmark at the end and returns its ID.
func (s *Store) AddHomeBookmark(ctx context.Context, b HomeBookmark) (int64, error) {
	if err := b.clean(); err != nil {
		return 0, err
	}
	var id int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM home_bookmark`).Scan(&n); err != nil {
			return err
		}
		if n >= maxBookmarks {
			return fmt.Errorf("%w: at most %d bookmarks", ErrInvalid, maxBookmarks)
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO home_bookmark (grp, name, abbr, icon, url, description, position)
			VALUES (?, ?, ?, ?, ?, ?, (SELECT COALESCE(max(position), 0) + 1 FROM home_bookmark))`,
			b.Group, b.Name, b.Abbr, b.Icon, b.URL, b.Description)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		if errors.Is(err, ErrInvalid) {
			return 0, err
		}
		return 0, fmt.Errorf("store: add bookmark: %w", err)
	}
	return id, nil
}

// UpdateHomeBookmark edits a bookmark (its place is kept).
func (s *Store) UpdateHomeBookmark(ctx context.Context, b HomeBookmark) error {
	if err := b.clean(); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE home_bookmark SET grp = ?, name = ?, abbr = ?, icon = ?, url = ?,
		description = ? WHERE id = ?`, b.Group, b.Name, b.Abbr, b.Icon, b.URL, b.Description, b.ID)
	if err != nil {
		return fmt.Errorf("store: edit bookmark: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteHomeBookmark removes a bookmark.
func (s *Store) DeleteHomeBookmark(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM home_bookmark WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete bookmark: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetHomeBookmarkOrder gives the bookmarks positions 1..n in the order given.
func (s *Store) SetHomeBookmarkOrder(ctx context.Context, ids []int64) error {
	return s.order(ctx, "home_bookmark", ids)
}

// order gives the rows of a table with an id and a position column the
// positions 1..n in the order given.
func (s *Store) order(ctx context.Context, table string, ids []int64) error {
	if len(ids) > maxBookmarks {
		return fmt.Errorf("%w: too many items", ErrInvalid)
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for i, id := range ids {
			//nolint:gosec // table is one of two constants
			if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET position = ? WHERE id = ?`, i+1, id); err != nil {
				return fmt.Errorf("store: order %s: %w", table, err)
			}
		}
		return nil
	})
}

// HomeInfo is one item of the info strip: drawn by the page (greeting,
// datetime, logo, search: Settings are its options) or a widget's values
// (kind "widget": WidgetID, a home_widget on the card InfoWidgetTile).
type HomeInfo struct {
	ID       int64             `json:"id"`
	Kind     string            `json:"kind"`
	Position int               `json:"position"`
	Settings map[string]string `json:"settings"`
	WidgetID int64             `json:"widget_id,omitempty"`
}

// InfoKinds are the info strip's own kinds (the page draws them).
var InfoKinds = []string{"greeting", "datetime", "logo", "search"}

func (h *HomeInfo) clean() (string, error) {
	switch h.Kind {
	case "greeting", "datetime", "logo", "search":
		h.WidgetID = 0
	case "widget":
		if h.WidgetID <= 0 {
			return "", fmt.Errorf("%w: an info widget needs its widget", ErrInvalid)
		}
		// Only its label (Homepage's); the rest is the widget's own.
		for k, v := range h.Settings {
			if k != "label" || len([]rune(v)) > 60 {
				return "", fmt.Errorf("%w: an info widget keeps only a label of up to 60 characters", ErrInvalid)
			}
		}
	default:
		return "", fmt.Errorf("%w: %q isn't an info strip item", ErrInvalid, h.Kind)
	}
	if h.Settings == nil {
		h.Settings = map[string]string{}
	}
	b, err := json.Marshal(h.Settings)
	if err != nil {
		return "", err
	}
	if len(b) > maxInfoSettings {
		return "", fmt.Errorf("%w: too many settings", ErrInvalid)
	}
	return string(b), nil
}

// HomeInfos returns the info strip, in order.
func (s *Store) HomeInfos(ctx context.Context) ([]HomeInfo, error) {
	out := []HomeInfo{}
	err := s.each(ctx, "home info", `SELECT id, kind, position, settings, widget_id FROM home_info ORDER BY position, id`,
		func(rows *sql.Rows) error {
			var h HomeInfo
			var set string
			if err := rows.Scan(&h.ID, &h.Kind, &h.Position, &set, &h.WidgetID); err != nil {
				return err
			}
			_ = json.Unmarshal([]byte(set), &h.Settings)
			if h.Settings == nil {
				h.Settings = map[string]string{}
			}
			out = append(out, h)
			return nil
		})
	return out, err
}

// AddHomeInfo adds an item at the end of the info strip and returns its ID.
func (s *Store) AddHomeInfo(ctx context.Context, h HomeInfo) (int64, error) {
	set, err := h.clean()
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM home_info`).Scan(&n); err != nil {
			return err
		}
		if n >= MaxInfoItems {
			return fmt.Errorf("%w: the info strip holds %d items at most", ErrInvalid, MaxInfoItems)
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO home_info (kind, position, settings, widget_id)
			VALUES (?, (SELECT COALESCE(max(position), 0) + 1 FROM home_info), ?, ?)`, h.Kind, set, h.WidgetID)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		if errors.Is(err, ErrInvalid) {
			return 0, err
		}
		return 0, fmt.Errorf("store: add info item: %w", err)
	}
	return id, nil
}

// UpdateHomeInfo changes an item's settings (its kind and widget are kept).
func (s *Store) UpdateHomeInfo(ctx context.Context, id int64, settings map[string]string) error {
	var kind string
	err := s.db.QueryRowContext(ctx, `SELECT kind FROM home_info WHERE id = ?`, id).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("store: edit info item: %w", err)
	}
	h := HomeInfo{Kind: kind, Settings: settings, WidgetID: 1} // a widget's ID isn't changed here
	set, err := h.clean()
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE home_info SET settings = ? WHERE id = ?`, set, id); err != nil {
		return fmt.Errorf("store: edit info item: %w", err)
	}
	return nil
}

// DeleteHomeInfo removes an item and returns its widget's ID (0 = none),
// which the caller removes through the widget manager.
func (s *Store) DeleteHomeInfo(ctx context.Context, id int64) (int64, error) {
	var wid int64
	err := s.db.QueryRowContext(ctx, `SELECT widget_id FROM home_info WHERE id = ?`, id).Scan(&wid)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("store: delete info item: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM home_info WHERE id = ?`, id); err != nil {
		return 0, fmt.Errorf("store: delete info item: %w", err)
	}
	return wid, nil
}

// DeleteHomeInfoWidget removes the info item that shows a widget (the
// widget was removed); no error when there is none.
func (s *Store) DeleteHomeInfoWidget(ctx context.Context, widgetID int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM home_info WHERE kind = 'widget' AND widget_id = ?`, widgetID); err != nil {
		return fmt.Errorf("store: delete info item: %w", err)
	}
	return nil
}

// SetHomeInfoOrder gives the info strip's items positions 1..n.
func (s *Store) SetHomeInfoOrder(ctx context.Context, ids []int64) error {
	return s.order(ctx, "home_info", ids)
}

// HomeBackground is Home's background image.
type HomeBackground struct {
	Data []byte
	Type string
	Hash string
}

// SetHomeBackground stores Home's background image (raster only, checked by
// content like a floor plan's); nil data removes it.
func (s *Store) SetHomeBackground(ctx context.Context, data []byte) error {
	if data == nil {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM home_background`); err != nil {
			return fmt.Errorf("store: remove background: %w", err)
		}
		return nil
	}
	typ := http.DetectContentType(data)
	switch {
	case len(data) == 0:
		return fmt.Errorf("%w: the image is empty", ErrInvalid)
	case len(data) > MaxHomeBgImage:
		return fmt.Errorf("%w: the image is larger than %d MB", ErrInvalid, MaxHomeBgImage>>20)
	case !slices.Contains(FloorImageTypes, typ):
		return fmt.Errorf("%w: a background is PNG, JPEG, GIF or WebP (this is %s)", ErrInvalid, typ)
	}
	sum := sha256.Sum256(data)
	_, err := s.db.ExecContext(ctx, `INSERT INTO home_background (id, data, type, hash) VALUES (1, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET data = excluded.data, type = excluded.type, hash = excluded.hash`,
		data, typ, hex.EncodeToString(sum[:8]))
	if err != nil {
		return fmt.Errorf("store: save background: %w", err)
	}
	return nil
}

// HomeBackgroundImage returns the background image; ErrNotFound if none.
func (s *Store) HomeBackgroundImage(ctx context.Context) (HomeBackground, error) {
	var b HomeBackground
	err := s.db.QueryRowContext(ctx, `SELECT data, type, hash FROM home_background WHERE id = 1`).Scan(&b.Data, &b.Type, &b.Hash)
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrNotFound
	}
	if err != nil {
		return b, fmt.Errorf("store: background: %w", err)
	}
	return b, nil
}

// HomeBackgroundHash returns the background image's hash, "" if none.
func (s *Store) HomeBackgroundHash(ctx context.Context) (string, error) {
	var h string
	err := s.db.QueryRowContext(ctx, `SELECT hash FROM home_background WHERE id = 1`).Scan(&h)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: background: %w", err)
	}
	return h, nil
}
