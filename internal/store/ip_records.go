package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Bestbow35/rackward/internal/model"
)

// IP address records (decision 0199): what someone wrote down about an
// address. Written only by the API: discovery never reads or writes them, and
// removing a device leaves its records.

// Record statuses.
const (
	IPInUse   = "in_use"
	IPPlanned = "planned"
)

// Limits.
const (
	MaxIPRecordText        = 200
	MaxIPRecordDescription = 2000
)

// ErrNoIPRecord: the record doesn't exist.
var ErrNoIPRecord = fmt.Errorf("%w: no such address record", ErrNotFound)

// IPRecord is what someone wrote down about one address.
type IPRecord struct {
	ID          int64     `json:"id"`
	IP          string    `json:"ip"`
	Name        string    `json:"name,omitempty"`
	Description string    `json:"description,omitempty"`
	Contact     string    `json:"contact,omitempty"` // who to ask about it
	Status      string    `json:"status"`
	DeviceID    string    `json:"device_id,omitempty"`   // "" = no device
	DeviceName  string    `json:"device_name,omitempty"` // when the record was last saved
	Interface   string    `json:"interface,omitempty"`
	MAC         string    `json:"mac,omitempty"`
	Virtual     bool      `json:"virtual,omitempty"` // moves between devices (decision 0208)
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	UpdatedBy   string    `json:"updated_by,omitempty"`
	// LeftAt is when the change log last saw the device's main address change
	// from this one to another, after the record was made (zero = never). Read
	// with the record, not kept in it.
	LeftAt time.Time `json:"-"`
}

// IPRecordInput is what the API writes.
type IPRecordInput struct {
	IP          string `json:"ip"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Contact     string `json:"contact"`
	Status      string `json:"status"`
	DeviceID    string `json:"device_id"`
	Interface   string `json:"interface"`
	MAC         string `json:"mac"`
	Virtual     bool   `json:"virtual"`
}

func (in *IPRecordInput) check() error {
	for _, p := range []*string{&in.IP, &in.Name, &in.Description, &in.Contact, &in.Status, &in.DeviceID, &in.Interface, &in.MAC} {
		*p = strings.TrimSpace(*p)
	}
	if in.Status == "" {
		in.Status = IPInUse
	}
	ip, err := netip.ParseAddr(in.IP)
	switch {
	case in.IP == "":
		return fmt.Errorf("%w: give the address, like 10.0.0.20", ErrInvalid)
	case err != nil || ip.Zone() != "":
		return fmt.Errorf("%w: %q is not an IP address", ErrInvalid, in.IP)
	case !model.CountableIP(ip, ""):
		return fmt.Errorf("%w: %s can't be a device's address on a network", ErrInvalid, in.IP)
	case in.Name == "" && in.Description == "" && in.DeviceID == "" && !in.Virtual:
		return fmt.Errorf("%w: give it a name or a description", ErrInvalid)
	case in.Status != IPInUse && in.Status != IPPlanned:
		return fmt.Errorf("%w: status must be in_use or planned", ErrInvalid)
	case in.DeviceID != "" && !ValidSubject("device:"+in.DeviceID):
		return fmt.Errorf("%w: not a device ID", ErrInvalid)
	case in.Interface != "" && in.DeviceID == "":
		return fmt.Errorf("%w: an interface belongs to a device: choose the device too", ErrInvalid)
	case utf8.RuneCountInString(in.Description) > MaxIPRecordDescription:
		return fmt.Errorf("%w: the description is longer than %d characters (use Notes for more)", ErrInvalid, MaxIPRecordDescription)
	case !utf8.ValidString(in.Description):
		return fmt.Errorf("%w: not valid UTF-8 text", ErrInvalid)
	}
	in.IP = ip.Unmap().String()
	if in.MAC != "" {
		mac, ok := model.NormalizeMAC(in.MAC)
		if !ok {
			return fmt.Errorf("%w: %q is not a MAC address, like 02:00:00:00:00:01", ErrInvalid, in.MAC)
		}
		in.MAC = mac
	}
	for _, f := range []struct{ name, v string }{{"name", in.Name}, {"contact", in.Contact}, {"interface", in.Interface}} {
		switch {
		case utf8.RuneCountInString(f.v) > MaxIPRecordText:
			return fmt.Errorf("%w: the %s is longer than %d characters", ErrInvalid, f.name, MaxIPRecordText)
		case strings.ContainsAny(f.v, "\n\r\t"):
			return fmt.Errorf("%w: the %s is one line", ErrInvalid, f.name)
		case !utf8.ValidString(f.v):
			return fmt.Errorf("%w: not valid UTF-8 text", ErrInvalid)
		}
	}
	return nil
}

// IPRecords lists every address record, oldest first.
func (s *Store) IPRecords(ctx context.Context) ([]IPRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, ip, name, description, contact, status, COALESCE(device_id, ''), device_name,
		interface, mac, virtual, created_at, updated_at, updated_by,
		COALESCE((SELECT max(e.ts) FROM event e WHERE e.device_id = r.device_id AND e.ts > r.created_at AND e.kind = 'ip_changed'
			AND json_extract(e.before, '$.mgmt_ip') = r.ip), '')
		FROM ip_record r ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: address records: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []IPRecord{}
	for rows.Next() {
		var r IPRecord
		var created, updated, left string
		if err := rows.Scan(&r.ID, &r.IP, &r.Name, &r.Description, &r.Contact, &r.Status, &r.DeviceID, &r.DeviceName,
			&r.Interface, &r.MAC, &r.Virtual, &created, &updated, &r.UpdatedBy, &left); err != nil {
			return nil, fmt.Errorf("store: address records: %w", err)
		}
		r.CreatedAt, r.UpdatedAt = parseTS(created), parseTS(updated)
		if left != "" {
			r.LeftAt = parseTS(left)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ipFree refuses an address that another record has.
func ipFree(ctx context.Context, tx *sql.Tx, ip string, self int64) error {
	var name string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(name, ''), device_name) FROM ip_record WHERE ip = ? AND id != ?`, ip, self).Scan(&name)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return fmt.Errorf("store: address record: %w", err)
	case name == "":
		return fmt.Errorf("%w: %s already has a record", ErrConflict, ip)
	}
	return fmt.Errorf("%w: %s already has a record (%s)", ErrConflict, ip, name)
}

// recordDevice is the name to keep for a record's device. A device that was
// deleted keeps the name it had in the record that already names it.
func recordDevice(ctx context.Context, tx *sql.Tx, id string, self int64) (string, error) {
	if id == "" {
		return "", nil
	}
	var name string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(name, ''), NULLIF(hostname, ''), NULLIF(mgmt_ip, ''), id) FROM device WHERE id = ?`, id).
		Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `SELECT device_name FROM ip_record WHERE id = ? AND device_id = ?`, self, id).Scan(&name)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: no such device", ErrInvalid)
	}
	if err != nil {
		return "", fmt.Errorf("store: address record: %w", err)
	}
	return name, nil
}

// AddIPRecord writes down an address.
func (s *Store) AddIPRecord(ctx context.Context, in IPRecordInput, by string, now time.Time) (int64, error) {
	if err := in.check(); err != nil {
		return 0, err
	}
	var id int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := ipFree(ctx, tx, in.IP, 0); err != nil {
			return err
		}
		device, err := recordDevice(ctx, tx, in.DeviceID, 0)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO ip_record (ip, name, description, contact, status, device_id, device_name, interface,
			mac, virtual, created_at, updated_at, updated_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			in.IP, in.Name, in.Description, in.Contact, in.Status, deviceArg(in.DeviceID), device, in.Interface, in.MAC, in.Virtual, ts(now), ts(now), by)
		if err != nil {
			return fmt.Errorf("store: add address record: %w", err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// UpdateIPRecord replaces a record's fields.
func (s *Store) UpdateIPRecord(ctx context.Context, id int64, in IPRecordInput, by string, now time.Time) error {
	if err := in.check(); err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM ip_record WHERE id = ?`, id).Scan(&n); err != nil {
			return fmt.Errorf("store: update address record: %w", err)
		}
		if n == 0 {
			return ErrNoIPRecord
		}
		if err := ipFree(ctx, tx, in.IP, id); err != nil {
			return err
		}
		device, err := recordDevice(ctx, tx, in.DeviceID, id)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE ip_record SET ip = ?, name = ?, description = ?, contact = ?, status = ?, device_id = ?,
			device_name = ?, interface = ?, mac = ?, virtual = ?, updated_at = ?, updated_by = ? WHERE id = ?`,
			in.IP, in.Name, in.Description, in.Contact, in.Status, deviceArg(in.DeviceID), device, in.Interface, in.MAC, in.Virtual, ts(now), by, id); err != nil {
			return fmt.Errorf("store: update address record: %w", err)
		}
		return nil
	})
}

// DeleteIPRecord removes a record. A device that has the address stays as it is.
func (s *Store) DeleteIPRecord(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM ip_record WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete address record: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoIPRecord
	}
	return nil
}
