package api

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

func upload(t *testing.T, u, name, typ string, data []byte) (*http.Response, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := make(map[string][]string)
	h["Content-Disposition"] = []string{fmt.Sprintf(`form-data; name="file"; filename="%s"`, name)}
	h["Content-Type"] = []string{typ}
	part, err := mw.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(data)
	_ = mw.Close()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, u, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestNotesAPI(t *testing.T) {
	st, state := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	var sw string
	for _, d := range state.Devices {
		if d.Kind == model.KindSwitch && sw == "" {
			sw = d.ID
		}
	}
	if sw == "" {
		t.Fatal("no switch in the lab fixtures")
	}

	// Add, list, search, edit (versions, stale edit), restore.
	resp, body := do(t, nil, http.MethodPost, srv.URL+"/api/notes",
		`{"subject":"device:`+sw+`","kind":"runbook","title":"Replace the switch","body":"1. Restore the **config**\n2. password: hunter2"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add: %d %s", resp.StatusCode, body)
	}
	n := decode[NoteDTO](t, body)
	if n.Version != 1 || n.SubjectName == "" || n.DeviceID != sw || !n.SecretWarning {
		t.Errorf("added %+v", n)
	}
	resp, _ = do(t, nil, http.MethodPost, srv.URL+"/api/notes", `{"subject":"router:1","title":"x"}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad subject: %d", resp.StatusCode)
	}
	big := strings.Repeat("x", 200<<10) // above the usual 64 KiB body limit
	resp, body = do(t, nil, http.MethodPost, srv.URL+"/api/notes", `{"title":"Lab","body":"`+big+`"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("large lab note: %d %.200s", resp.StatusCode, body)
	}

	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/notes?q=CONFIG", "")
	list := decode[struct{ Notes []NoteDTO }](t, body)
	if len(list.Notes) != 1 || !strings.Contains(list.Notes[0].Snippet, "config") {
		t.Errorf("search %+v", list.Notes)
	}
	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/notes?device="+url.QueryEscape(sw), "")
	if l := decode[struct{ Notes []NoteDTO }](t, body); len(l.Notes) != 1 {
		t.Errorf("device notes %d", len(l.Notes))
	}

	id := fmt.Sprint(n.ID)
	resp, body = do(t, nil, http.MethodPut, srv.URL+"/api/notes/"+id,
		`{"subject":"device:`+sw+`","kind":"runbook","title":"Replace the switch","body":"1. Restore the **config**","version":1}`)
	if resp.StatusCode != http.StatusOK || decode[NoteDTO](t, body).Version != 2 || decode[NoteDTO](t, body).SecretWarning {
		t.Errorf("edit: %d %s", resp.StatusCode, body)
	}
	resp, _ = do(t, nil, http.MethodPut, srv.URL+"/api/notes/"+id, `{"subject":"","kind":"note","title":"x","version":1}`)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("stale edit: %d", resp.StatusCode)
	}
	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/notes/"+id+"/versions", "")
	if !strings.Contains(body, `"version":2`) || !strings.Contains(body, `"version":1`) {
		t.Errorf("versions %s", body)
	}
	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/notes/"+id+"/versions/1", "")
	if !strings.Contains(body, "hunter2") {
		t.Errorf("version 1 %s", body)
	}

	// Attachments: a PDF may open inline, HTML never.
	resp, body = upload(t, srv.URL+"/api/notes/"+id+"/attachments", "manual.pdf", "application/pdf", []byte("%PDF-1.4\n%x\n"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload: %d %s", resp.StatusCode, body)
	}
	pdfID := fmt.Sprint(decode[struct{ ID int64 }](t, body).ID)
	resp, body = upload(t, srv.URL+"/api/notes/"+id+"/attachments", `..\..\evil.html`, "text/html", []byte("<script>alert(1)</script>"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload html: %d %s", resp.StatusCode, body)
	}
	html := decode[struct {
		ID   int64
		Name string
	}](t, body)
	if html.Name != "evil.html" {
		t.Errorf("name %q", html.Name)
	}
	resp, _ = do(t, nil, http.MethodGet, srv.URL+"/api/attachments/"+pdfID+"?inline=1", "")
	if resp.Header.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "inline") ||
		!strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("pdf headers %v", resp.Header)
	}
	resp, body = do(t, nil, http.MethodGet, srv.URL+fmt.Sprintf("/api/attachments/%d?inline=1", html.ID), "")
	if resp.Header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") ||
		body != "<script>alert(1)</script>" {
		t.Errorf("html headers %v", resp.Header)
	}
	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/notes/"+id, "")
	if len(decode[NoteDTO](t, body).Attachments) != 2 {
		t.Errorf("attachments %s", body)
	}
	if resp, _ := do(t, nil, http.MethodDelete, srv.URL+"/api/attachments/"+pdfID, ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("delete attachment %d", resp.StatusCode)
	}

	// Credentials: a place yes, a secret no.
	cu := srv.URL + "/api/credentials/" + url.PathEscape("device:"+sw)
	if resp, body := do(t, nil, http.MethodPut, cu, `{"location":"root / Xk9#mQ2!vLp7"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("secret accepted: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, http.MethodPut, cu, `{"location":"Password manager › Lab › switches"}`); resp.StatusCode != http.StatusNoContent {
		t.Errorf("location: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/notes?device="+url.QueryEscape(sw), "")
	if !strings.Contains(body, "Password manager › Lab › switches") {
		t.Errorf("credentials not listed %s", body)
	}

	// Blast radius of a switch, and the DR document naming the location.
	resp, body = do(t, nil, http.MethodGet, srv.URL+"/api/impact?subject="+url.QueryEscape("device:"+sw), "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("impact %d %s", resp.StatusCode, body)
	}
	im := decode[ImpactDTO](t, body)
	if im.Name == "" || im.Devices == nil || im.Services == nil || im.Domains == nil {
		t.Errorf("impact %+v", im)
	}
	if resp, _ := do(t, nil, http.MethodGet, srv.URL+"/api/impact?subject=x", ""); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad subject %d", resp.StatusCode)
	}
	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/dr", "")
	doc := decode[struct {
		Markdown string
		Gaps     []struct{ Kind string }
	}](t, body)
	if !strings.Contains(doc.Markdown, "Password manager › Lab › switches") || !strings.Contains(doc.Markdown, "Runbook: Replace the switch") ||
		strings.Contains(doc.Markdown, "hunter2") || len(doc.Gaps) == 0 {
		t.Errorf("dr doc %.600s", doc.Markdown)
	}
	resp, body = do(t, nil, http.MethodGet, srv.URL+"/api/dr.md", "")
	if !strings.HasPrefix(resp.Header.Get("Content-Disposition"), `attachment; filename=disaster-recovery-`) || !strings.HasPrefix(body, "# Disaster recovery plan") {
		t.Errorf("md %v %.80s", resp.Header, body)
	}
	resp, body = do(t, nil, http.MethodGet, srv.URL+"/api/dr.pdf", "")
	if resp.Header.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(body, "%PDF-1.4") {
		t.Errorf("pdf %v %.20q", resp.Header, body)
	}

	if resp, _ := do(t, nil, http.MethodDelete, srv.URL+"/api/notes/"+id, ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("delete %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, http.MethodGet, srv.URL+fmt.Sprintf("/api/attachments/%d", html.ID), ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("attachment after delete %d", resp.StatusCode)
	}
}
