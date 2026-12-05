package noteexport

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

type fake struct {
	notes []store.Note
	data  map[int64][]byte
}

func (f fake) NoteList(context.Context, store.NoteQuery) ([]store.Note, error) {
	return append([]store.Note(nil), f.notes...), nil
}
func (f fake) AttachmentData(_ context.Context, id int64) (store.Attachment, []byte, error) {
	return store.Attachment{ID: id}, f.data[id], nil
}

func TestWriteLinksFilesAndNames(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	f := fake{
		notes: []store.Note{
			{ID: 2, Title: "Replace the disk", Kind: "runbook", Subject: "device:d1", Version: 2, UpdatedAt: at, UpdatedBy: "ana", ReviewEvery: 3, ReviewedAt: at,
				Body:        "After the [[power cut!]] see [[device:d1|the NAS]], [[service:4]], [[note:1|first]] and [[Missing one]].\n```\n[[in code]]\n```",
				Attachments: []store.Attachment{{ID: 10, NoteID: 2, Name: "../../etc/passwd", CreatedAt: at}, {ID: 11, NoteID: 2, Name: "a/b.pdf", CreatedAt: at}, {ID: 12, NoteID: 2, Name: "a_b.pdf", CreatedAt: at}}},
			{ID: 1, Title: "Power cut!", Kind: "note", Version: 1, UpdatedAt: at, Body: "Start the NAS first."},
			{ID: 3, Title: "Power Cut!", Kind: "note", Version: 1, UpdatedAt: at, Body: "Same title, later: title links go to the first."},
		},
		data: map[int64][]byte{10: []byte("x"), 11: []byte("pdf"), 12: []byte("pdf2")},
	}
	names := func(s string) (string, bool) {
		switch s {
		case "device:d1":
			return "nas-01", false
		case "service:4":
			return "nas-01 · HTTP", false
		}
		return "", false
	}
	var buf bytes.Buffer
	if err := Write(context.Background(), &buf, f, names, at); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, e := range zr.File {
		rc, _ := e.Open()
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		if slices.Contains(strings.Split(e.Name, "/"), "..") || strings.HasPrefix(e.Name, "/") || !strings.HasPrefix(e.Name, "rackward-notes/") {
			t.Errorf("unsafe path %q", e.Name)
		}
		files[strings.TrimPrefix(e.Name, "rackward-notes/")] = string(b)
	}
	rb := files["notes/replace-the-disk-2.md"]
	for _, want := range []string{
		"# Replace the disk", "Runbook · about nas-01 · version 2, 2026-12-01 by ana · review every 3 months (next 2027-03-01)",
		"[Power cut!](power-cut-1.md)", "**the NAS**", "**nas-01 · HTTP**", "[first](power-cut-1.md)", "Missing one (note not found)",
		"[[in code]]", "## Files", "(../files/2/_.._etc_passwd)", "(../files/2/a_b.pdf)", "(../files/2/a_b%20%282%29.pdf)",
	} {
		if !strings.Contains(rb, want) {
			t.Errorf("runbook lacks %q:\n%s", want, rb)
		}
	}
	if strings.Contains(rb, "[[power cut!]]") || strings.Contains(rb, "[[device") {
		t.Errorf("links left in:\n%s", rb)
	}
	if first := files["notes/power-cut-1.md"]; !strings.Contains(first, "## Linked from\n\n- [Replace the disk](replace-the-disk-2.md)") {
		t.Errorf("backlink missing:\n%s", first)
	}
	if second := files["notes/power-cut-3.md"]; strings.Contains(second, "Linked from") {
		t.Errorf("the later note of the same title got the title link:\n%s", second)
	}
	for _, p := range []string{"files/2/_.._etc_passwd", "files/2/a_b.pdf", "files/2/a_b (2).pdf"} {
		if _, ok := files[p]; !ok {
			t.Errorf("missing %s in %v", p, keys(files))
		}
	}
	idx := files["README.md"]
	if !strings.Contains(idx, "## The whole lab") || !strings.Contains(idx, "## nas-01") || !strings.Contains(idx, "(notes/replace-the-disk-2.md) (runbook)") {
		t.Errorf("index:\n%s", idx)
	}
}

func keys(m map[string]string) []string {
	var k []string
	for x := range m {
		k = append(k, x)
	}
	return k
}

func TestSlugAndSafeName(t *testing.T) {
	for in, want := range map[string]string{"Power cut: bringing the lab back": "power-cut-bringing-the-lab-back", "日本語": "note", "  --  ": "note", "A/B C": "a-b-c"} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"../x": "_x", ".hidden": "hidden", "a\x00b": "ab", "": "file", "c:\\d.txt": "c__d.txt"} {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := SafeName(strings.Repeat("é", 200) + ".pdf"); len(got) > 160 || !strings.HasSuffix(got, ".pdf") {
		t.Errorf("long name: %d %q", len(got), got[len(got)-8:])
	}
}
