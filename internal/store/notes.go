package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Bestbow35/rackward/internal/notes"
)

// Notes (M22, decision 0037): Markdown notes and runbooks about a device, a
// service or the whole lab, every save kept as a version; attachments; where
// each device's credentials are kept. Written only by the API.

// Note kinds.
const (
	NoteKindNote    = "note"
	NoteKindRunbook = "runbook"
)

// Limits.
const (
	MaxNoteTitle      = 200
	MaxNoteBody       = 256 << 10 // 256 KiB of Markdown
	MaxAttachment     = 25 << 20  // 25 MB per file
	MaxCredentialText = 500
)

// ErrNoNote: the note (or version, attachment) doesn't exist.
var ErrNoNote = fmt.Errorf("%w: no such note", ErrNotFound)

// Note is a note or runbook as stored (its latest version).
type Note struct {
	ID          int64        `json:"id"`
	Subject     string       `json:"subject"` // device:<id> | service:<id> | "" (the lab)
	Kind        string       `json:"kind"`
	Title       string       `json:"title"`
	Body        string       `json:"body"`
	Version     int          `json:"version"`
	CreatedAt   time.Time    `json:"created_at"`
	CreatedBy   string       `json:"created_by,omitempty"`
	UpdatedAt   time.Time    `json:"updated_at"`
	UpdatedBy   string       `json:"updated_by,omitempty"`
	Attachments []Attachment `json:"attachments"`
	// ReviewEvery is how often the note should be read again, in months (0 =
	// never); ReviewedAt is the last save that changed it or "Mark reviewed" (M29).
	ReviewEvery int       `json:"review_every"`
	ReviewedAt  time.Time `json:"reviewed_at"`
}

// ReviewOptions are the intervals a note can be set to (months; 0 = off).
var ReviewOptions = []int{0, 3, 6, 12}

// DueAt is when the note is due for review; false when it isn't set to be.
func (n Note) DueAt() (time.Time, bool) {
	if n.ReviewEvery <= 0 || n.ReviewedAt.IsZero() {
		return time.Time{}, false
	}
	return n.ReviewedAt.AddDate(0, n.ReviewEvery, 0), true
}

// Due says whether the note's review date has passed.
func (n Note) Due(now time.Time) bool {
	at, ok := n.DueAt()
	return ok && !at.After(now)
}

// NoteVersion is one saved version.
type NoteVersion struct {
	Version int       `json:"version"`
	Kind    string    `json:"kind"`
	Title   string    `json:"title"`
	Body    string    `json:"body,omitempty"`
	At      time.Time `json:"at"`
	Author  string    `json:"author,omitempty"`
	Size    int       `json:"size"`
}

// Attachment is a file kept with a note (without its bytes).
type Attachment struct {
	ID        int64     `json:"id"`
	NoteID    int64     `json:"note_id"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by,omitempty"`
}

// NoteInput is what the API writes.
type NoteInput struct {
	Subject string
	Kind    string
	Title   string
	Body    string
	// ReviewEvery is months (0, 3, 6 or 12); nil keeps what the note has (a
	// new note: 0). The schedule isn't part of a version.
	ReviewEvery *int
}

// NoteQuery filters NoteList. Subject "" with Lab false = every subject.
type NoteQuery struct {
	Q       string // case-insensitive, in title, body and attachment names
	Subject string // one subject ("device:<id>")
	Lab     bool   // only lab-wide notes
	Kind    string
	Due     time.Time // not zero: only notes whose review date has passed by then (M29)
}

// ValidSubject: "", device:<id>, service:<number>.
func ValidSubject(s string) bool {
	if s == "" {
		return true
	}
	if id, ok := strings.CutPrefix(s, "device:"); ok {
		return id != "" && len(id) <= 128 && !strings.ContainsAny(id, " /\t\n")
	}
	if id, ok := strings.CutPrefix(s, "service:"); ok {
		n, err := strconv.ParseInt(id, 10, 64)
		return err == nil && n > 0
	}
	return false
}

func (in *NoteInput) check() error {
	in.Title = strings.TrimSpace(in.Title)
	switch {
	case !ValidSubject(in.Subject):
		return fmt.Errorf("%w: a note is about a device, a service or the whole lab", ErrInvalid)
	case in.Kind != NoteKindNote && in.Kind != NoteKindRunbook:
		return fmt.Errorf("%w: kind must be note or runbook", ErrInvalid)
	case in.Title == "":
		return fmt.Errorf("%w: give it a title", ErrInvalid)
	case utf8.RuneCountInString(in.Title) > MaxNoteTitle:
		return fmt.Errorf("%w: the title is longer than %d characters", ErrInvalid, MaxNoteTitle)
	case len(in.Body) > MaxNoteBody:
		return fmt.Errorf("%w: the text is longer than %d KiB", ErrInvalid, MaxNoteBody>>10)
	case !utf8.ValidString(in.Title) || !utf8.ValidString(in.Body):
		return fmt.Errorf("%w: not valid UTF-8 text", ErrInvalid)
	case in.ReviewEvery != nil && !slices.Contains(ReviewOptions, *in.ReviewEvery):
		return fmt.Errorf("%w: review every 3, 6 or 12 months, or never", ErrInvalid)
	}
	return nil
}

// AddNote saves a new note as its version 1.
func (s *Store) AddNote(ctx context.Context, in NoteInput, by string, now time.Time) (int64, error) {
	if err := in.check(); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: add note: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	every := 0
	if in.ReviewEvery != nil {
		every = *in.ReviewEvery
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO note (subject, kind, title, body, version, created_at, created_by, updated_at, updated_by, review_every, reviewed_at)
		VALUES (?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?)`, in.Subject, in.Kind, in.Title, in.Body, ts(now), by, ts(now), by, every, ts(now))
	if err != nil {
		return 0, fmt.Errorf("store: add note: %w", err)
	}
	id, _ := res.LastInsertId()
	if _, err := tx.ExecContext(ctx, `INSERT INTO note_version (note_id, version, kind, title, body, at, author)
		VALUES (?, 1, ?, ?, ?, ?, ?)`, id, in.Kind, in.Title, in.Body, ts(now), by); err != nil {
		return 0, fmt.Errorf("store: add note version: %w", err)
	}
	if err := replaceNoteLinks(ctx, tx, id, in.Body); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// UpdateNote saves a new version. Saving the same text again changes
// nothing (no new version). version > 0 must be the note's current version
// (someone else saved in between: ErrConflict).
func (s *Store) UpdateNote(ctx context.Context, id int64, in NoteInput, version int, by string, now time.Time) (int, error) {
	if err := in.check(); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: update note: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var cur, every int
	var subject, kind, title, body string
	err = tx.QueryRowContext(ctx, `SELECT version, subject, kind, title, body, review_every FROM note WHERE id = ?`, id).
		Scan(&cur, &subject, &kind, &title, &body, &every)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNoNote
	}
	if err != nil {
		return 0, fmt.Errorf("store: update note: %w", err)
	}
	if version > 0 && version != cur {
		return 0, fmt.Errorf("%w: this note was changed since you opened it (now version %d); reload it first", ErrConflict, cur)
	}
	newEvery := every
	if in.ReviewEvery != nil {
		newEvery = *in.ReviewEvery
	}
	if subject == in.Subject && kind == in.Kind && title == in.Title && body == in.Body {
		// Only the schedule may have changed: not a version, not a review.
		if newEvery != every {
			if _, err := tx.ExecContext(ctx, `UPDATE note SET review_every = ? WHERE id = ?`, newEvery, id); err != nil {
				return 0, fmt.Errorf("store: update note: %w", err)
			}
			return cur, tx.Commit()
		}
		return cur, nil
	}
	next := cur + 1
	// Saving a change counts as having read it again.
	if _, err := tx.ExecContext(ctx, `UPDATE note SET subject = ?, kind = ?, title = ?, body = ?, version = ?, updated_at = ?, updated_by = ?,
		review_every = ?, reviewed_at = ? WHERE id = ?`, in.Subject, in.Kind, in.Title, in.Body, next, ts(now), by, newEvery, ts(now), id); err != nil {
		return 0, fmt.Errorf("store: update note: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO note_version (note_id, version, kind, title, body, at, author)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, id, next, in.Kind, in.Title, in.Body, ts(now), by); err != nil {
		return 0, fmt.Errorf("store: note version: %w", err)
	}
	if err := replaceNoteLinks(ctx, tx, id, in.Body); err != nil {
		return 0, err
	}
	return next, tx.Commit()
}

// MarkNoteReviewed says the note was read again and is still right (M29).
func (s *Store) MarkNoteReviewed(ctx context.Context, id int64, now time.Time) error {
	res, err := s.db.ExecContext(ctx, `UPDATE note SET reviewed_at = ? WHERE id = ?`, ts(now), id)
	if err != nil {
		return fmt.Errorf("store: note reviewed: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoNote
	}
	return nil
}

// DeleteNote removes a note, its versions and attachments.
func (s *Store) DeleteNote(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM note WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete note: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoNote
	}
	return nil
}

const noteSelect = `SELECT id, subject, kind, title, body, version, created_at, created_by, updated_at, updated_by, review_every, reviewed_at FROM note`

// noteSelectLight is noteSelect without the text, for lists of what links
// to what.
const noteSelectLight = `SELECT id, subject, kind, title, '', version, created_at, created_by, updated_at, updated_by, review_every, reviewed_at FROM note`

func scanNote(rows interface{ Scan(...any) error }) (Note, error) {
	var n Note
	var created, updated, reviewed string
	err := rows.Scan(&n.ID, &n.Subject, &n.Kind, &n.Title, &n.Body, &n.Version, &created, &n.CreatedBy, &updated, &n.UpdatedBy, &n.ReviewEvery, &reviewed)
	n.CreatedAt, n.UpdatedAt, n.ReviewedAt = parseTS(created), parseTS(updated), parseTS(reviewed)
	n.Attachments = []Attachment{}
	return n, err
}

// NoteByID returns a note with its attachments.
func (s *Store) NoteByID(ctx context.Context, id int64) (Note, error) {
	n, err := scanNote(s.db.QueryRowContext(ctx, noteSelect+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Note{}, ErrNoNote
	}
	if err != nil {
		return Note{}, fmt.Errorf("store: note: %w", err)
	}
	atts, err := s.attachments(ctx, `WHERE note_id = ?`, id)
	if err != nil {
		return Note{}, err
	}
	n.Attachments = atts
	return n, nil
}

// NoteList lists notes (newest change first), with their attachments.
func (s *Store) NoteList(ctx context.Context, q NoteQuery) ([]Note, error) {
	var where []string
	var args []any
	switch {
	case q.Lab:
		where = append(where, `subject = ''`)
	case q.Subject != "":
		where = append(where, `subject = ?`)
		args = append(args, q.Subject)
	}
	if q.Kind != "" {
		where = append(where, `kind = ?`)
		args = append(args, q.Kind)
	}
	for _, word := range strings.Fields(q.Q) {
		p := likeEscape(word) // %word%, wildcards escaped
		where = append(where, `(title LIKE ? ESCAPE '\' OR body LIKE ? ESCAPE '\' OR id IN
			(SELECT note_id FROM attachment WHERE name LIKE ? ESCAPE '\'))`)
		args = append(args, p, p, p)
	}
	query := noteSelect
	if len(where) > 0 {
		query += ` WHERE ` + strings.Join(where, ` AND `)
	}
	query += ` ORDER BY updated_at DESC, id DESC`
	out := []Note{}
	idx := map[int64]int{}
	err := s.each(ctx, "notes", query, func(rows *sql.Rows) error {
		n, err := scanNote(rows)
		if err != nil {
			return err
		}
		if !q.Due.IsZero() && !n.Due(q.Due) {
			return nil
		}
		idx[n.ID] = len(out)
		out = append(out, n)
		return nil
	}, args...)
	if err != nil || len(out) == 0 {
		return out, err
	}
	atts, err := s.attachments(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, a := range atts {
		if i, ok := idx[a.NoteID]; ok {
			out[i].Attachments = append(out[i].Attachments, a)
		}
	}
	return out, nil
}

// NoteVersions lists a note's versions, newest first (without bodies).
func (s *Store) NoteVersions(ctx context.Context, id int64) ([]NoteVersion, error) {
	out := []NoteVersion{}
	err := s.each(ctx, "note versions", `SELECT version, kind, title, length(body), at, author FROM note_version
		WHERE note_id = ? ORDER BY version DESC`, func(rows *sql.Rows) error {
		var v NoteVersion
		var at string
		if err := rows.Scan(&v.Version, &v.Kind, &v.Title, &v.Size, &at, &v.Author); err != nil {
			return err
		}
		v.At = parseTS(at)
		out = append(out, v)
		return nil
	}, id)
	if err == nil && len(out) == 0 {
		return nil, ErrNoNote
	}
	return out, err
}

// NoteVersion returns one version with its body.
func (s *Store) NoteVersion(ctx context.Context, id int64, version int) (NoteVersion, error) {
	var v NoteVersion
	var at string
	err := s.db.QueryRowContext(ctx, `SELECT version, kind, title, body, at, author FROM note_version
		WHERE note_id = ? AND version = ?`, id, version).Scan(&v.Version, &v.Kind, &v.Title, &v.Body, &at, &v.Author)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNoNote
	}
	if err != nil {
		return v, fmt.Errorf("store: note version: %w", err)
	}
	v.At, v.Size = parseTS(at), len(v.Body)
	return v, nil
}

func (s *Store) attachments(ctx context.Context, where string, args ...any) ([]Attachment, error) {
	out := []Attachment{}
	err := s.each(ctx, "attachments", `SELECT id, note_id, name, type, size, sha256, created_at, created_by FROM attachment `+
		where+` ORDER BY note_id, id`, func(rows *sql.Rows) error {
		var a Attachment
		var at string
		if err := rows.Scan(&a.ID, &a.NoteID, &a.Name, &a.Type, &a.Size, &a.SHA256, &at, &a.CreatedBy); err != nil {
			return err
		}
		a.CreatedAt = parseTS(at)
		out = append(out, a)
		return nil
	}, args...)
	return out, err
}

// AddAttachment keeps a file with a note. The same file twice on one note
// returns the existing one.
func (s *Store) AddAttachment(ctx context.Context, noteID int64, name, typ string, data []byte, by string, now time.Time) (Attachment, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "" || utf8.RuneCountInString(name) > 255 || !utf8.ValidString(name):
		return Attachment{}, fmt.Errorf("%w: the file needs a name (up to 255 characters)", ErrInvalid)
	case len(data) == 0:
		return Attachment{}, fmt.Errorf("%w: the file is empty", ErrInvalid)
	case len(data) > MaxAttachment:
		return Attachment{}, fmt.Errorf("%w: files can be up to %d MB", ErrInvalid, MaxAttachment>>20)
	}
	sum := sha256.Sum256(data)
	h := hex.EncodeToString(sum[:])
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM note WHERE id = ?`, noteID).Scan(&exists); err != nil {
		return Attachment{}, fmt.Errorf("store: attachment: %w", err)
	}
	if exists == 0 {
		return Attachment{}, ErrNoNote
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO attachment (note_id, name, type, size, sha256, data, created_at, created_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (note_id, sha256) DO NOTHING`,
		noteID, name, typ, len(data), h, data, ts(now), by); err != nil {
		return Attachment{}, fmt.Errorf("store: attachment: %w", err)
	}
	atts, err := s.attachments(ctx, `WHERE note_id = ? AND sha256 = ?`, noteID, h)
	if err != nil {
		return Attachment{}, err
	}
	if len(atts) == 0 {
		return Attachment{}, ErrNoNote
	}
	return atts[0], nil
}

// AttachmentData returns a file and its bytes.
func (s *Store) AttachmentData(ctx context.Context, id int64) (Attachment, []byte, error) {
	var a Attachment
	var at string
	var data []byte
	err := s.db.QueryRowContext(ctx, `SELECT id, note_id, name, type, size, sha256, created_at, created_by, data
		FROM attachment WHERE id = ?`, id).Scan(&a.ID, &a.NoteID, &a.Name, &a.Type, &a.Size, &a.SHA256, &at, &a.CreatedBy, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return a, nil, ErrNoNote
	}
	if err != nil {
		return a, nil, fmt.Errorf("store: attachment: %w", err)
	}
	a.CreatedAt = parseTS(at)
	return a, data, nil
}

// DeleteAttachment removes a file.
func (s *Store) DeleteAttachment(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM attachment WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete attachment: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoNote
	}
	return nil
}

// CredentialRef is where a device's login is kept.
type CredentialRef struct {
	Subject   string    `json:"subject"`
	Location  string    `json:"location"`
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by,omitempty"`
}

// CredentialRefs lists every credentials location.
func (s *Store) CredentialRefs(ctx context.Context) ([]CredentialRef, error) {
	out := []CredentialRef{}
	err := s.each(ctx, "credential refs", `SELECT subject, location, updated_at, updated_by FROM credential_ref ORDER BY subject`,
		func(rows *sql.Rows) error {
			var c CredentialRef
			var at string
			if err := rows.Scan(&c.Subject, &c.Location, &at, &c.UpdatedBy); err != nil {
				return err
			}
			c.UpdatedAt = parseTS(at)
			out = append(out, c)
			return nil
		})
	return out, err
}

// SetCredentialRef saves (or with an empty location, removes) where a
// subject's login is kept. The caller checks it isn't a secret.
func (s *Store) SetCredentialRef(ctx context.Context, subject, location, by string, now time.Time) error {
	location = strings.TrimSpace(location)
	switch {
	case subject == "" || !ValidSubject(subject):
		return fmt.Errorf("%w: credentials belong to a device or a service", ErrInvalid)
	case utf8.RuneCountInString(location) > MaxCredentialText || !utf8.ValidString(location):
		return fmt.Errorf("%w: keep it under %d characters", ErrInvalid, MaxCredentialText)
	}
	if location == "" {
		_, err := s.db.ExecContext(ctx, `DELETE FROM credential_ref WHERE subject = ?`, subject)
		if err != nil {
			return fmt.Errorf("store: credential ref: %w", err)
		}
		return nil
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO credential_ref (subject, location, updated_at, updated_by) VALUES (?, ?, ?, ?)
		ON CONFLICT (subject) DO UPDATE SET location = excluded.location, updated_at = excluded.updated_at,
		updated_by = excluded.updated_by`, subject, location, ts(now), by); err != nil {
		return fmt.Errorf("store: credential ref: %w", err)
	}
	return nil
}

// --- links (M29, decision 0057) ---

// replaceNoteLinks makes note_link match the links in body.
func replaceNoteLinks(ctx context.Context, tx *sql.Tx, id int64, body string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM note_link WHERE note_id = ?`, id); err != nil {
		return fmt.Errorf("store: note links: %w", err)
	}
	for _, l := range notes.ParseLinks(body) {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO note_link (note_id, kind, target) VALUES (?, ?, ?)`, id, l.Kind, l.Key()); err != nil {
			return fmt.Errorf("store: note links: %w", err)
		}
	}
	return nil
}

// ReindexNoteLinks rebuilds every note's links from its text. Open runs it
// once for notes written before links existed; it's safe to run any time.
func (s *Store) ReindexNoteLinks(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: note links: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	todo, err := notesWithLinks(ctx, tx)
	if err != nil {
		return err
	}
	for id, body := range todo {
		if err := replaceNoteLinks(ctx, tx, id, body); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// notesWithLinks reads the text of every note that may hold a link, all
// before any write (the database has one connection).
func notesWithLinks(ctx context.Context, tx *sql.Tx) (map[int64]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, body FROM note WHERE body LIKE '%[[%'`)
	if err != nil {
		return nil, fmt.Errorf("store: note links: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var body string
		if err := rows.Scan(&id, &body); err != nil {
			return nil, fmt.Errorf("store: note links: %w", err)
		}
		out[id] = body
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: note links: %w", err)
	}
	return out, nil
}

// indexLegacyNoteLinks indexes the notes of a database that has links in
// notes but no index yet (written before M29).
func (s *Store) indexLegacyNoteLinks(ctx context.Context) error {
	var links, linked int
	if err := s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM note_link), (SELECT COUNT(*) FROM note WHERE body LIKE '%[[%')`).
		Scan(&links, &linked); err != nil {
		return fmt.Errorf("store: note links: %w", err)
	}
	if links > 0 || linked == 0 {
		return nil
	}
	return s.ReindexNoteLinks(ctx)
}

// NoteRef is a note named without its text: what lists of links need.
type NoteRef struct {
	ID      int64  `json:"id"`
	Subject string `json:"subject"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
}

// NoteRefs lists every note by title (for the link picker and to resolve links).
func (s *Store) NoteRefs(ctx context.Context) ([]NoteRef, error) {
	out := []NoteRef{}
	err := s.each(ctx, "note refs", `SELECT id, subject, kind, title FROM note ORDER BY title COLLATE NOCASE, id`, func(rows *sql.Rows) error {
		var r NoteRef
		if err := rows.Scan(&r.ID, &r.Subject, &r.Kind, &r.Title); err != nil {
			return err
		}
		out = append(out, r)
		return nil
	})
	return out, err
}

// NoteBacklinks lists the notes that link to this one, by its ID or by its
// title (when it's the oldest note of that title: a title link goes to the
// first), newest change first, without their text.
func (s *Store) NoteBacklinks(ctx context.Context, id int64) ([]Note, error) {
	refs, err := s.NoteRefs(ctx)
	if err != nil {
		return nil, err
	}
	var title string
	first := map[string]int64{}
	found := false
	for _, r := range refs {
		k := notes.LowerTitle(r.Title)
		if f, ok := first[k]; !ok || r.ID < f {
			first[k] = r.ID
		}
		if r.ID == id {
			title, found = k, true
		}
	}
	if !found {
		return nil, ErrNoNote
	}
	byTitle := ""
	if first[title] == id {
		byTitle = title
	}
	return s.noteLight(ctx, `WHERE id != ? AND id IN (SELECT note_id FROM note_link
		WHERE (kind = 'note' AND target = ?) OR (kind = 'title' AND target = ? AND ? != ''))`,
		id, strconv.FormatInt(id, 10), byTitle, byTitle)
}

// NotesMentioning lists the notes that link to a device or a service (kind
// "device" or "service"; targets are IDs or numbers), without their text.
func (s *Store) NotesMentioning(ctx context.Context, kind string, targets ...string) ([]Note, error) {
	if len(targets) == 0 {
		return []Note{}, nil
	}
	args := []any{kind}
	for _, t := range targets {
		args = append(args, t)
	}
	return s.noteLight(ctx, `WHERE id IN (SELECT note_id FROM note_link WHERE kind = ? AND target IN (`+
		strings.TrimSuffix(strings.Repeat("?, ", len(targets)), ", ")+`))`, args...)
}

func (s *Store) noteLight(ctx context.Context, where string, args ...any) ([]Note, error) {
	out := []Note{}
	err := s.each(ctx, "notes", noteSelectLight+` `+where+` ORDER BY updated_at DESC, id DESC`, func(rows *sql.Rows) error {
		n, err := scanNote(rows)
		if err != nil {
			return err
		}
		out = append(out, n)
		return nil
	}, args...)
	return out, err
}
