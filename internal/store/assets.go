package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Bestbow35/rackward/internal/model"
)

// Assets (M24, decision 0039): what the lab owns, with its purchase, warranty
// and end-of-life dates, where it is and which spare-parts bin it's in.
// Written only by the API (and SaveWarrantyEvents, which marks a warranty as
// announced); discovery never touches them.

// Asset statuses.
const (
	AssetInUse   = "in_use"
	AssetSpare   = "spare"
	AssetRetired = "retired"
)

// Limits.
const (
	MaxAssetText     = 200
	MaxAssetNote     = 2000
	MaxAssetQuantity = 100000
	MaxAssetCents    = 100_000_000_00 // 100 million per unit
)

// ErrNoAsset: the asset doesn't exist.
var ErrNoAsset = fmt.Errorf("%w: no such asset", ErrNotFound)

// Asset is one owned thing.
type Asset struct {
	ID            int64     `json:"id"`
	DeviceID      string    `json:"device_id,omitempty"` // "" = not an inventory device
	Name          string    `json:"name"`
	Status        string    `json:"status"`
	Vendor        string    `json:"vendor,omitempty"`
	Model         string    `json:"model,omitempty"`
	Serial        string    `json:"serial,omitempty"`
	Quantity      int       `json:"quantity"`
	Purchased     string    `json:"purchased,omitempty"`   // YYYY-MM-DD
	PriceCents    *int64    `json:"price_cents,omitempty"` // per unit; nil = not recorded
	Seller        string    `json:"seller,omitempty"`
	WarrantyUntil string    `json:"warranty_until,omitempty"`
	EOL           string    `json:"eol,omitempty"`
	Location      string    `json:"location,omitempty"`
	Bin           string    `json:"bin,omitempty"`
	Note          string    `json:"note,omitempty"`
	WarnedFor     string    `json:"warned_for,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	UpdatedBy     string    `json:"updated_by,omitempty"`
	// EOLAccepted: it is used past its end of life on purpose (decision 0163). Changing the asset leaves it as it is.
	EOLAccepted *EOLAccepted `json:"eol_accepted,omitempty"`
}

// EOLAccepted is the user's word that an asset's end of life is fine, when and why.
type EOLAccepted struct {
	For    string    `json:"for"` // the end-of-life date it was said about
	Note   string    `json:"note,omitempty"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at"`
	Review string    `json:"review,omitempty"` // YYYY-MM-DD: from that day on it is asked again
}

// AssetInput is what the API writes.
type AssetInput struct {
	DeviceID      string `json:"device_id"`
	Name          string `json:"name"`
	Status        string `json:"status"`
	Vendor        string `json:"vendor"`
	Model         string `json:"model"`
	Serial        string `json:"serial"`
	Quantity      int    `json:"quantity"`
	Purchased     string `json:"purchased"`
	PriceCents    *int64 `json:"price_cents"`
	Seller        string `json:"seller"`
	WarrantyUntil string `json:"warranty_until"`
	EOL           string `json:"eol"`
	Location      string `json:"location"`
	Bin           string `json:"bin"`
	Note          string `json:"note"`
}

// ValidDate: "" or a real YYYY-MM-DD day.
func ValidDate(s string) bool {
	if s == "" {
		return true
	}
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}

func (in *AssetInput) check() error {
	for _, p := range []*string{&in.DeviceID, &in.Name, &in.Status, &in.Vendor, &in.Model, &in.Serial, &in.Purchased,
		&in.Seller, &in.WarrantyUntil, &in.EOL, &in.Location, &in.Bin} {
		*p = strings.TrimSpace(*p)
	}
	in.Note = strings.TrimSpace(in.Note)
	if in.Status == "" {
		in.Status = AssetInUse
	}
	if in.Quantity == 0 {
		in.Quantity = 1
	}
	switch {
	case in.Name == "":
		return fmt.Errorf("%w: give it a name", ErrInvalid)
	case in.Status != AssetInUse && in.Status != AssetSpare && in.Status != AssetRetired:
		return fmt.Errorf("%w: status must be in_use, spare or retired", ErrInvalid)
	case in.DeviceID != "" && !ValidSubject("device:"+in.DeviceID):
		return fmt.Errorf("%w: not a device ID", ErrInvalid)
	case in.Quantity < 1 || in.Quantity > MaxAssetQuantity:
		return fmt.Errorf("%w: quantity must be between 1 and %d", ErrInvalid, MaxAssetQuantity)
	case in.DeviceID != "" && in.Quantity != 1:
		return fmt.Errorf("%w: a device is one thing (quantity 1)", ErrInvalid)
	case in.PriceCents != nil && (*in.PriceCents < 0 || *in.PriceCents > MaxAssetCents):
		return fmt.Errorf("%w: the price must be between 0 and 100 million", ErrInvalid)
	case !ValidDate(in.Purchased) || !ValidDate(in.WarrantyUntil) || !ValidDate(in.EOL):
		return fmt.Errorf("%w: dates are YYYY-MM-DD", ErrInvalid)
	case in.Purchased != "" && in.WarrantyUntil != "" && in.WarrantyUntil < in.Purchased:
		return fmt.Errorf("%w: the warranty ends before the purchase date", ErrInvalid)
	case utf8.RuneCountInString(in.Note) > MaxAssetNote:
		return fmt.Errorf("%w: the note is longer than %d characters (use Notes for more)", ErrInvalid, MaxAssetNote)
	}
	for _, f := range []struct{ name, v string }{{"name", in.Name}, {"vendor", in.Vendor}, {"model", in.Model},
		{"serial", in.Serial}, {"seller", in.Seller}, {"location", in.Location}, {"bin", in.Bin}} {
		if utf8.RuneCountInString(f.v) > MaxAssetText {
			return fmt.Errorf("%w: the %s is longer than %d characters", ErrInvalid, f.name, MaxAssetText)
		}
		if strings.ContainsAny(f.v, "\n\r\t") {
			return fmt.Errorf("%w: the %s is one line", ErrInvalid, f.name)
		}
	}
	if !utf8.ValidString(in.Note) || !utf8.ValidString(in.Name) {
		return fmt.Errorf("%w: not valid UTF-8 text", ErrInvalid)
	}
	return nil
}

const assetCols = `id, COALESCE(device_id, ''), name, status, vendor, model, serial, quantity, purchased, price_cents, seller,
	warranty_until, eol, location, bin, note, warned_for, created_at, updated_at, updated_by,
	eol_accepted_for, eol_accepted_note, eol_accepted_by, eol_accepted_at, eol_review`

func scanAsset(rows interface{ Scan(...any) error }) (Asset, error) {
	var a Asset
	var price sql.NullInt64
	var created, updated, acceptedAt string
	var acc EOLAccepted
	err := rows.Scan(&a.ID, &a.DeviceID, &a.Name, &a.Status, &a.Vendor, &a.Model, &a.Serial, &a.Quantity, &a.Purchased, &price,
		&a.Seller, &a.WarrantyUntil, &a.EOL, &a.Location, &a.Bin, &a.Note, &a.WarnedFor, &created, &updated, &a.UpdatedBy,
		&acc.For, &acc.Note, &acc.By, &acceptedAt, &acc.Review)
	if acc.For != "" {
		acc.At = parseTS(acceptedAt)
		a.EOLAccepted = &acc
	}
	if price.Valid {
		v := price.Int64
		a.PriceCents = &v
	}
	a.CreatedAt, a.UpdatedAt = parseTS(created), parseTS(updated)
	return a, err
}

// Assets lists every asset, by name.
func (s *Store) Assets(ctx context.Context) ([]Asset, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+assetCols+` FROM asset ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, fmt.Errorf("store: assets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Asset{}
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, fmt.Errorf("store: assets: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AssetByID returns one asset.
func (s *Store) AssetByID(ctx context.Context, id int64) (Asset, error) {
	a, err := scanAsset(s.db.QueryRowContext(ctx, `SELECT `+assetCols+` FROM asset WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Asset{}, ErrNoAsset
	}
	if err != nil {
		return Asset{}, fmt.Errorf("store: asset: %w", err)
	}
	return a, nil
}

func priceArg(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func deviceArg(id string) any {
	if id == "" {
		return nil
	}
	return id
}

func (s *Store) assetTaken(ctx context.Context, tx *sql.Tx, device string, self int64) error {
	if device == "" {
		return nil
	}
	var other string
	err := tx.QueryRowContext(ctx, `SELECT name FROM asset WHERE device_id = ? AND id != ?`, device, self).Scan(&other)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: asset: %w", err)
	}
	return fmt.Errorf("%w: this device already has an asset record (%q)", ErrConflict, other)
}

// AddAsset records an asset.
func (s *Store) AddAsset(ctx context.Context, in AssetInput, by string, now time.Time) (int64, error) {
	if err := in.check(); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: add asset: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.assetTaken(ctx, tx, in.DeviceID, 0); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO asset (device_id, name, status, vendor, model, serial, quantity, purchased,
		price_cents, seller, warranty_until, eol, location, bin, note, created_at, updated_at, updated_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		deviceArg(in.DeviceID), in.Name, in.Status, in.Vendor, in.Model, in.Serial, in.Quantity, in.Purchased, priceArg(in.PriceCents),
		in.Seller, in.WarrantyUntil, in.EOL, in.Location, in.Bin, in.Note, ts(now), ts(now), by)
	if err != nil {
		return 0, fmt.Errorf("store: add asset: %w", err)
	}
	id, _ := res.LastInsertId()
	return id, tx.Commit()
}

// UpdateAsset replaces an asset's fields. A new warranty date re-arms its
// warranty_ending event.
func (s *Store) UpdateAsset(ctx context.Context, id int64, in AssetInput, by string, now time.Time) error {
	if err := in.check(); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: update asset: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.assetTaken(ctx, tx, in.DeviceID, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE asset SET device_id = ?, name = ?, status = ?, vendor = ?, model = ?, serial = ?,
		quantity = ?, purchased = ?, price_cents = ?, seller = ?, warranty_until = ?, eol = ?, location = ?, bin = ?, note = ?,
		updated_at = ?, updated_by = ? WHERE id = ?`,
		deviceArg(in.DeviceID), in.Name, in.Status, in.Vendor, in.Model, in.Serial, in.Quantity, in.Purchased, priceArg(in.PriceCents),
		in.Seller, in.WarrantyUntil, in.EOL, in.Location, in.Bin, in.Note, ts(now), by, id)
	if err != nil {
		return fmt.Errorf("store: update asset: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoAsset
	}
	return tx.Commit()
}

// AcceptEOL stores that the asset's end of life, as recorded now, is fine; nil = it isn't any more.
func (s *Store) AcceptEOL(ctx context.Context, id int64, acc *EOLAccepted) error {
	a, err := s.AssetByID(ctx, id)
	if err != nil {
		return err
	}
	date, at := a.EOL, ""
	switch {
	case acc == nil:
		acc, date = &EOLAccepted{}, ""
	case date == "":
		return fmt.Errorf("%w: it has no end-of-life date", ErrInvalid)
	default:
		at = ts(acc.At)
	}
	if _, err = s.db.ExecContext(ctx, `UPDATE asset SET eol_accepted_for = ?, eol_accepted_note = ?, eol_accepted_by = ?, eol_accepted_at = ?,
		eol_review = ? WHERE id = ?`, date, acc.Note, acc.By, at, acc.Review, id); err != nil {
		return fmt.Errorf("store: accept end of life: %w", err)
	}
	return nil
}

// DeleteAsset removes an asset record.
func (s *Store) DeleteAsset(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM asset WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete asset: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoAsset
	}
	return nil
}

// WarrantyMark is one warranty_ending event to raise: the asset, the
// warranty date it announces, and the event.
type WarrantyMark struct {
	AssetID int64
	Until   string
	Event   model.Event
}

// SaveWarrantyEvents marks each asset's warranty date as announced and
// inserts its event, in one transaction. A mark whose asset no longer has that
// date (edited in between) or was already announced is skipped. Returns the
// stored events.
func (s *Store) SaveWarrantyEvents(ctx context.Context, marks []WarrantyMark) ([]model.Event, error) {
	if len(marks) == 0 {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: warranty events: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var evs []model.Event
	for _, m := range marks {
		res, err := tx.ExecContext(ctx, `UPDATE asset SET warned_for = ? WHERE id = ? AND warranty_until = ? AND warned_for != ?`,
			m.Until, m.AssetID, m.Until, m.Until)
		if err != nil {
			return nil, fmt.Errorf("store: warranty mark: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 1 {
			evs = append(evs, m.Event)
		}
	}
	out, err := insertEvents(ctx, tx, evs)
	if err != nil {
		return nil, err
	}
	return out, tx.Commit()
}
