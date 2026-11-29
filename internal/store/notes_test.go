package store

import (
	"context"
	"errors"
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
