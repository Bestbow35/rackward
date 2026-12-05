package store

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"
)

func TestNotesVersionsSearchAttachments(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)

	if _, err := s.AddNote(ctx, NoteInput{Subject: "device:", Kind: "note", Title: "x"}, "", now); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad subject: %v", err)
	}
	if _, err := s.AddNote(ctx, NoteInput{Kind: "memo", Title: "x"}, "", now); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad kind: %v", err)
	}
	if _, err := s.AddNote(ctx, NoteInput{Kind: "note", Title: "  "}, "", now); !errors.Is(err, ErrInvalid) {
		t.Errorf("no title: %v", err)
	}

	id, err := s.AddNote(ctx, NoteInput{Subject: "device:dev_1", Kind: NoteKindRunbook, Title: "Replace a disk",
		Body: "1. Pull the **failed** disk\n2. Resilver"}, "admin", now)
	if err != nil {
		t.Fatal(err)
	}
	lab, err := s.AddNote(ctx, NoteInput{Kind: NoteKindNote, Title: "ISP", Body: "Fibre, 100% of the time"}, "admin", now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	// Same text: no new version. New text: version 2. A stale version: conflict.
	in := NoteInput{Subject: "device:dev_1", Kind: NoteKindRunbook, Title: "Replace a disk", Body: "1. Pull the **failed** disk\n2. Resilver"}
	if v, err := s.UpdateNote(ctx, id, in, 1, "admin", now.Add(2*time.Minute)); err != nil || v != 1 {
		t.Fatalf("same text: v%d %v", v, err)
	}
	in.Body += "\n3. Check SMART"
	if v, err := s.UpdateNote(ctx, id, in, 1, "bob", now.Add(3*time.Minute)); err != nil || v != 2 {
		t.Fatalf("update: v%d %v", v, err)
	}
	if _, err := s.UpdateNote(ctx, id, in, 1, "bob", now); !errors.Is(err, ErrConflict) {
		t.Errorf("stale version: %v", err)
	}
	if _, err := s.UpdateNote(ctx, 999, in, 0, "", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown note: %v", err)
	}
	vs, err := s.NoteVersions(ctx, id)
	if err != nil || len(vs) != 2 || vs[0].Version != 2 || vs[1].Author != "admin" {
		t.Fatalf("versions %+v %v", vs, err)
	}
	v1, err := s.NoteVersion(ctx, id, 1)
	if err != nil || v1.Body != "1. Pull the **failed** disk\n2. Resilver" {
		t.Errorf("v1 %+v %v", v1, err)
	}

	// Search: words anywhere, case-insensitive, LIKE wildcards literal.
	for q, want := range map[string]int{"smart": 1, "DISK resilver": 1, "100%": 1, "%": 1, "_": 0, "nothing": 0, "": 2} {
		got, err := s.NoteList(ctx, NoteQuery{Q: q})
		if err != nil || len(got) != want {
			t.Errorf("q=%q: %d notes %v, want %d", q, len(got), err, want)
		}
	}
	if got, _ := s.NoteList(ctx, NoteQuery{Lab: true}); len(got) != 1 || got[0].ID != lab {
		t.Errorf("lab notes %+v", got)
	}
	if got, _ := s.NoteList(ctx, NoteQuery{Subject: "device:dev_1", Kind: NoteKindRunbook}); len(got) != 1 || got[0].ID != id {
		t.Errorf("device runbooks %+v", got)
	}

	// Attachments: once per note by content, found by name, gone with the note.
	a, err := s.AddAttachment(ctx, id, "manual.pdf", "application/pdf", []byte("%PDF-1.4 x"), "admin", now)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.AddAttachment(ctx, id, "copy.pdf", "application/pdf", []byte("%PDF-1.4 x"), "admin", now)
	if err != nil || again.ID != a.ID {
		t.Errorf("duplicate file: %+v %v", again, err)
	}
	if _, err := s.AddAttachment(ctx, id, "empty", "", nil, "", now); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty file: %v", err)
	}
	if _, err := s.AddAttachment(ctx, 999, "x", "", []byte("x"), "", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("no note: %v", err)
	}
	if got, _ := s.NoteList(ctx, NoteQuery{Q: "manual.pdf"}); len(got) != 1 || len(got[0].Attachments) != 1 {
		t.Errorf("by attachment name %+v", got)
	}
	_, data, err := s.AttachmentData(ctx, a.ID)
	if err != nil || string(data) != "%PDF-1.4 x" {
		t.Errorf("data %q %v", data, err)
	}
	if err := s.DeleteNote(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AttachmentData(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("attachment after delete: %v", err)
	}
	if _, err := s.NoteVersions(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("versions after delete: %v", err)
	}

	// Credentials locations: set, replace, clear.
	if err := s.SetCredentialRef(ctx, "", "x", "", now); !errors.Is(err, ErrInvalid) {
		t.Errorf("lab credential: %v", err)
	}
	if err := s.SetCredentialRef(ctx, "device:dev_1", "Vault › lab", "admin", now); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCredentialRef(ctx, "device:dev_1", "Vault › lab › root", "admin", now); err != nil {
		t.Fatal(err)
	}
	refs, _ := s.CredentialRefs(ctx)
	if len(refs) != 1 || refs[0].Location != "Vault › lab › root" {
		t.Errorf("refs %+v", refs)
	}
	if err := s.SetCredentialRef(ctx, "device:dev_1", " ", "admin", now); err != nil {
		t.Fatal(err)
	}
	if refs, _ := s.CredentialRefs(ctx); len(refs) != 0 {
		t.Errorf("cleared refs %+v", refs)
	}
}

func TestNoteLinksBacklinksAndReindex(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	ids := func(ns []Note) []int64 {
		out := []int64{}
		for _, n := range ns {
			out = append(out, n.ID)
		}
		return out
	}
	same := func(got, want []int64) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range got {
			if got[i] != want[i] {
				return false
			}
		}
		return true
	}

	power, _ := s.AddNote(ctx, NoteInput{Kind: NoteKindRunbook, Title: "Power cut", Body: "Start the NAS first."}, "a", now)
	other, _ := s.AddNote(ctx, NoteInput{Kind: NoteKindNote, Title: "power CUT", Body: "A second note, same title."}, "a", now.Add(time.Minute))
	rb, err := s.AddNote(ctx, NoteInput{Subject: "device:d1", Kind: NoteKindRunbook, Title: "Replace the disk",
		Body: "After the [[Power  cut]], see [[device:d1|nas]] and [[service:7]].\n`[[Not a link]]`"}, "a", now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	byID, _ := s.AddNote(ctx, NoteInput{Kind: NoteKindNote, Title: "By ID", Body: "Back to [[note:" + strconv.FormatInt(other, 10) + "|the second]]"}, "a", now.Add(3*time.Minute))

	// A title link goes to the oldest note of that title; an ID link to its note.
	if got, _ := s.NoteBacklinks(ctx, power); !same(ids(got), []int64{rb}) {
		t.Errorf("backlinks of the oldest: %v", ids(got))
	}
	if got, _ := s.NoteBacklinks(ctx, other); !same(ids(got), []int64{byID}) {
		t.Errorf("backlinks of the second (by ID only): %v", ids(got))
	}
	if _, err := s.NoteBacklinks(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown note: %v", err)
	}
	// What mentions a device or a service.
	if got, _ := s.NotesMentioning(ctx, "device", "d1"); !same(ids(got), []int64{rb}) {
		t.Errorf("mentioning d1: %v", ids(got))
	}
	if got, _ := s.NotesMentioning(ctx, "service", "7", "8"); !same(ids(got), []int64{rb}) {
		t.Errorf("mentioning service 7: %v", ids(got))
	}
	if got, _ := s.NotesMentioning(ctx, "device", "d2"); len(got) != 0 {
		t.Errorf("mentioning d2: %v", ids(got))
	}

	// Editing rewrites the links in the same save; the old ones go.
	in := NoteInput{Subject: "device:d1", Kind: NoteKindRunbook, Title: "Replace the disk", Body: "Only [[device:d2]] now."}
	if _, err := s.UpdateNote(ctx, rb, in, 0, "a", now.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.NoteBacklinks(ctx, power); len(got) != 0 {
		t.Errorf("link removed, backlinks %v", ids(got))
	}
	if got, _ := s.NotesMentioning(ctx, "device", "d1"); len(got) != 0 {
		t.Errorf("d1 after edit: %v", ids(got))
	}
	if got, _ := s.NotesMentioning(ctx, "device", "d2"); !same(ids(got), []int64{rb}) {
		t.Errorf("d2 after edit: %v", ids(got))
	}

	// Deleting a note takes its links with it.
	if err := s.DeleteNote(ctx, rb); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.NotesMentioning(ctx, "device", "d2"); len(got) != 0 {
		t.Errorf("after delete: %v", ids(got))
	}

	// A database from before links: the text has them, the index doesn't.
	if _, err := s.db.ExecContext(ctx, `DELETE FROM note_link`); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.NoteBacklinks(ctx, other); len(got) != 0 {
		t.Fatalf("index not empty: %v", ids(got))
	}
	if err := s.indexLegacyNoteLinks(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.NoteBacklinks(ctx, other); !same(ids(got), []int64{byID}) {
		t.Errorf("after reindex: %v", ids(got))
	}
}

func TestNoteRefsAreByTitle(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	_, _ = s.AddNote(ctx, NoteInput{Kind: "note", Title: "b note"}, "", now)
	_, _ = s.AddNote(ctx, NoteInput{Kind: "runbook", Title: "A runbook", Subject: "device:x"}, "", now)
	refs, err := s.NoteRefs(ctx)
	if err != nil || len(refs) != 2 || refs[0].Title != "A runbook" || refs[0].Kind != "runbook" {
		t.Errorf("refs %+v %v", refs, err)
	}
}

func TestNoteReviewDates(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	three, six := 3, 6
	bad := 5

	if _, err := s.AddNote(ctx, NoteInput{Kind: "note", Title: "x", ReviewEvery: &bad}, "", now); !errors.Is(err, ErrInvalid) {
		t.Errorf("5 months: %v", err)
	}
	id, err := s.AddNote(ctx, NoteInput{Kind: "note", Title: "Rack layout", Body: "v1", ReviewEvery: &three}, "", now)
	if err != nil {
		t.Fatal(err)
	}
	off, _ := s.AddNote(ctx, NoteInput{Kind: "note", Title: "Never reviewed", Body: "v1"}, "", now)

	n, _ := s.NoteByID(ctx, id)
	if at, ok := n.DueAt(); !ok || !at.Equal(time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("due at %v %v", at, ok)
	}
	if n.Due(now.AddDate(0, 3, -1)) || !n.Due(now.AddDate(0, 3, 0)) {
		t.Errorf("due edge")
	}
	if o, _ := s.NoteByID(ctx, off); o.ReviewEvery != 0 || o.Due(now.AddDate(5, 0, 0)) {
		t.Errorf("a note with no schedule is never due: %+v", o)
	}

	// The list can keep only the notes that are due by a time.
	later := now.AddDate(0, 4, 0)
	if l, _ := s.NoteList(ctx, NoteQuery{Due: later}); len(l) != 1 || l[0].ID != id {
		t.Errorf("due list %+v", l)
	}
	if l, _ := s.NoteList(ctx, NoteQuery{Due: now.AddDate(0, 2, 0)}); len(l) != 0 {
		t.Errorf("nothing due yet: %+v", l)
	}

	// Mark reviewed starts the clock again; no version is made.
	if err := s.MarkNoteReviewed(ctx, id, later); err != nil {
		t.Fatal(err)
	}
	n, _ = s.NoteByID(ctx, id)
	if n.Version != 1 || n.Due(later.AddDate(0, 2, 0)) || !n.Due(later.AddDate(0, 3, 0)) {
		t.Errorf("after review: %+v", n)
	}
	if err := s.MarkNoteReviewed(ctx, 999, later); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}

	// Saving a change resets it; saving the same text doesn't; a new interval
	// alone is not a version and not a review.
	in := NoteInput{Kind: "note", Title: "Rack layout", Body: "v1"}
	t2 := later.AddDate(0, 1, 0)
	if v, _ := s.UpdateNote(ctx, id, in, 0, "", t2); v != 1 {
		t.Errorf("same text made version %d", v)
	}
	if n, _ = s.NoteByID(ctx, id); !n.ReviewedAt.Equal(later) {
		t.Errorf("same text reset the date: %v", n.ReviewedAt)
	}
	in.ReviewEvery = &six
	if v, _ := s.UpdateNote(ctx, id, in, 0, "", t2); v != 1 {
		t.Errorf("interval alone made version %d", v)
	}
	if n, _ = s.NoteByID(ctx, id); n.ReviewEvery != 6 || !n.ReviewedAt.Equal(later) {
		t.Errorf("interval alone: %+v", n)
	}
	in.Body, in.ReviewEvery = "v2", nil // nil keeps the interval
	if v, _ := s.UpdateNote(ctx, id, in, 0, "", t2); v != 2 {
		t.Errorf("edit made version %d", v)
	}
	if n, _ = s.NoteByID(ctx, id); n.ReviewEvery != 6 || !n.ReviewedAt.Equal(t2) {
		t.Errorf("after edit: %+v", n)
	}
}
