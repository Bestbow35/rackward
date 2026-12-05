package api

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func TestNoteLinksBacklinksAndTargetsAPI(t *testing.T) {
	st, state := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	var sw string
	for _, d := range state.Devices {
		if d.Kind == model.KindSwitch && sw == "" {
			sw = d.ID
		}
	}
	post := func(body string) NoteDTO {
		t.Helper()
		resp, b := do(t, nil, http.MethodPost, srv.URL+"/api/notes", body)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("add: %d %s", resp.StatusCode, b)
		}
		return decode[NoteDTO](t, b)
	}
	power := post(`{"kind":"runbook","title":"Power cut","body":"Start the NAS first."}`)
	rb := post(`{"kind":"runbook","title":"Replace the switch","body":"After the [[power CUT]] ([[note:` + fmt.Sprint(power.ID) +
		`|again]]) see [[device:` + sw + `|the switch]] and [[device:gone-device|old box]]."}`)

	if rb.SecretWarning {
		t.Error("a device ID inside a [[link]] was taken for a secret")
	}

	// Linked from: by title and by ID count once.
	_, body := do(t, nil, http.MethodGet, srv.URL+fmt.Sprintf("/api/notes/%d", power.ID), "")
	got := decode[NoteDTO](t, body)
	if len(got.LinkedFrom) != 1 || got.LinkedFrom[0].ID != rb.ID || got.LinkedFrom[0].Body != "" {
		t.Errorf("linked from %+v", got.LinkedFrom)
	}
	_, body = do(t, nil, http.MethodGet, srv.URL+fmt.Sprintf("/api/notes/%d", rb.ID), "")
	if got := decode[NoteDTO](t, body); len(got.LinkedFrom) != 0 {
		t.Errorf("nothing links to the runbook: %+v", got.LinkedFrom)
	}

	// The device's notes: its own, and the ones that only mention it.
	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/notes?device="+url.QueryEscape(sw), "")
	dl := decode[struct {
		Notes     []NoteDTO
		Mentioned []NoteDTO
	}](t, body)
	if len(dl.Notes) != 0 || len(dl.Mentioned) != 1 || dl.Mentioned[0].ID != rb.ID {
		t.Errorf("device notes %+v", dl)
	}
	// ...but not twice when the note is about the device itself.
	about := post(`{"subject":"device:` + sw + `","title":"Switch notes","body":"[[device:` + sw + `]]"}`)
	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/notes?device="+url.QueryEscape(sw), "")
	dl = decode[struct {
		Notes     []NoteDTO
		Mentioned []NoteDTO
	}](t, body)
	if len(dl.Notes) != 1 || dl.Notes[0].ID != about.ID || len(dl.Mentioned) != 1 {
		t.Errorf("device notes %+v", dl)
	}

	// The recovery plan is read without Rackward: no [[…]] in it, names instead.
	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/dr.md", "")
	if strings.Contains(body, "[[") || !strings.Contains(body, "After the power CUT (again) see the switch and old box.") {
		t.Errorf("dr doc keeps links:\n%.1500s", body)
	}

	// Editing moves the backlink in the same save.
	resp, b := do(t, nil, http.MethodPut, srv.URL+fmt.Sprintf("/api/notes/%d", rb.ID),
		`{"kind":"runbook","title":"Replace the switch","body":"No links now."}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("edit: %d %s", resp.StatusCode, b)
	}
	_, body = do(t, nil, http.MethodGet, srv.URL+fmt.Sprintf("/api/notes/%d", power.ID), "")
	if got := decode[NoteDTO](t, body); len(got.LinkedFrom) != 0 {
		t.Errorf("link removed, still %+v", got.LinkedFrom)
	}

	// The picker's list names everything a link can point at.
	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/notes/targets", "")
	tg := decode[LinkTargets](t, body)
	if len(tg.Notes) != 3 || tg.Notes[0].Title != "Power cut" || tg.Notes[0].Kind != "runbook" || tg.Notes[0].About != "" {
		t.Errorf("note targets %+v", tg.Notes)
	}
	found := false
	for _, d := range tg.Devices {
		if d.ID == sw && d.Name != "" && d.Present {
			found = true
		}
	}
	if !found || tg.Services == nil {
		t.Errorf("targets: switch %v, services %v", found, tg.Services)
	}
}

func TestNoteReviewAPI(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	ctx := context.Background()
	old := time.Now().AddDate(0, -4, 0)
	three := 3
	due, _ := st.AddNote(ctx, store.NoteInput{Kind: "note", Title: "Old rack notes", Body: "x", ReviewEvery: &three}, "ana", old)
	fresh, _ := st.AddNote(ctx, store.NoteInput{Kind: "note", Title: "New rack notes", Body: "x", ReviewEvery: &three}, "ana", time.Now())
	_, _ = st.AddNote(ctx, store.NoteInput{Kind: "note", Title: "No schedule", Body: "x"}, "ana", old)

	_, body := do(t, nil, http.MethodGet, srv.URL+"/api/notes", "")
	all := decode[struct {
		Notes    []NoteDTO
		DueCount int `json:"due_count"`
	}](t, body)
	if len(all.Notes) != 3 || all.DueCount != 1 {
		t.Errorf("all: %d notes, %d due", len(all.Notes), all.DueCount)
	}
	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/notes?due=1", "")
	d := decode[struct {
		Notes    []NoteDTO
		DueCount int `json:"due_count"`
	}](t, body)
	if len(d.Notes) != 1 || d.Notes[0].ID != due || !d.Notes[0].Due || d.Notes[0].DueAt == nil || d.DueCount != 1 {
		t.Errorf("due list %+v", d)
	}
	_, body = do(t, nil, http.MethodGet, srv.URL+fmt.Sprintf("/api/notes/%d", fresh), "")
	if f := decode[NoteDTO](t, body); f.Due || f.DueAt == nil || f.ReviewEvery != 3 {
		t.Errorf("fresh %+v", f)
	}

	// A bad interval is refused; a missing one keeps the schedule.
	if resp, _ := do(t, nil, http.MethodPut, srv.URL+fmt.Sprintf("/api/notes/%d", due), `{"kind":"note","title":"Old rack notes","body":"x","review_every":5}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("5 months: %d", resp.StatusCode)
	}
	resp, body := do(t, nil, http.MethodPost, srv.URL+fmt.Sprintf("/api/notes/%d/reviewed", due), "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reviewed: %d %s", resp.StatusCode, body)
	}
	if n := decode[NoteDTO](t, body); n.Due || n.Version != 1 || n.ReviewEvery != 3 {
		t.Errorf("after review %+v", n)
	}
	_, body = do(t, nil, http.MethodGet, srv.URL+"/api/notes?due=1", "")
	if d := decode[struct{ Notes []NoteDTO }](t, body); len(d.Notes) != 0 {
		t.Errorf("still due: %+v", d.Notes)
	}
	if resp, _ := do(t, nil, http.MethodPost, srv.URL+"/api/notes/999/reviewed", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown: %d", resp.StatusCode)
	}
	// Saving a change starts the clock again too.
	if resp, _ := do(t, nil, http.MethodPut, srv.URL+fmt.Sprintf("/api/notes/%d", due), `{"kind":"note","title":"Old rack notes","body":"y","review_every":6}`); resp.StatusCode != http.StatusOK {
		t.Errorf("edit: %d", resp.StatusCode)
	}
	_, body = do(t, nil, http.MethodGet, srv.URL+fmt.Sprintf("/api/notes/%d", due), "")
	if n := decode[NoteDTO](t, body); n.ReviewEvery != 6 || n.Due {
		t.Errorf("after edit %+v", n)
	}
}

func TestNoteChangesSinceWritten(t *testing.T) {
	st, state := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	ctx := context.Background()
	var host, guest, other string
	for _, d := range state.Devices {
		if d.IsGuest() && host == "" {
			host, guest = d.ParentID, d.ID
		}
	}
	for _, d := range state.Devices {
		if !d.IsGuest() && d.ID != host && other == "" {
			other = d.ID
		}
	}
	if host == "" || other == "" {
		t.Fatal("the lab fixtures need a host with a guest and another device")
	}
	written := time.Now().Add(-72 * time.Hour)
	id, err := st.AddNote(ctx, store.NoteInput{Subject: "device:" + host, Kind: "runbook", Title: "Host runbook", Body: "x"}, "ana", written)
	if err != nil {
		t.Fatal(err)
	}
	lab, _ := st.AddNote(ctx, store.NoteInput{Kind: "note", Title: "Lab note", Body: "x"}, "ana", written)

	ev := func(h float64, kind model.EventKind, dev string) model.Event {
		return model.Event{TS: time.Now().Add(-time.Duration(h * float64(time.Hour))), Kind: kind, DeviceID: dev, Summary: string(kind) + " on " + dev}
	}
	evs := []model.Event{
		ev(100, model.EventConfigChanged, host), // before the note was written
		ev(48, model.EventConfigChanged, host),  // counts
		ev(30, model.EventVersionChanged, host), // counts
		ev(20, model.EventLinkMoved, host),      // counts
		ev(10, model.EventDeviceNew, guest),     // a guest of the host: counts
		ev(9, model.EventConfigChanged, other),  // another device
		ev(8, model.EventGuestStarted, guest),   // power state, not a change
		ev(7, model.EventConfigChanged, guest),  // a guest's own config isn't the host's
	}
	if _, err := st.SaveCycle(ctx, state, evs, nil); err != nil {
		t.Fatal(err)
	}

	_, body := do(t, nil, http.MethodGet, srv.URL+fmt.Sprintf("/api/notes/%d/changes", id), "")
	c := decode[NoteChanges](t, body)
	if c.DeviceID != host || c.Total != 4 || c.Counts["config"] != 1 || c.Counts["version"] != 1 || c.Counts["link"] != 1 || c.Counts["guest"] != 1 {
		t.Errorf("changes %+v", c)
	}
	if len(c.Items) != 4 || c.Items[0].Kind != "device_new" || c.Items[3].Kind != "config_changed" || !c.Since.Before(time.Now().Add(-71*time.Hour)) {
		t.Errorf("items %+v since %v", c.Items, c.Since)
	}

	// Marking the note reviewed starts the count again.
	if resp, _ := do(t, nil, http.MethodPost, srv.URL+fmt.Sprintf("/api/notes/%d/reviewed", id), ""); resp.StatusCode != http.StatusOK {
		t.Fatal("review")
	}
	_, body = do(t, nil, http.MethodGet, srv.URL+fmt.Sprintf("/api/notes/%d/changes", id), "")
	if c := decode[NoteChanges](t, body); c.Total != 0 || len(c.Items) != 0 {
		t.Errorf("after review %+v", c)
	}
	// A lab-wide note has no device to compare with.
	if resp, _ := do(t, nil, http.MethodGet, srv.URL+fmt.Sprintf("/api/notes/%d/changes", lab), ""); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("lab note: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, http.MethodGet, srv.URL+"/api/notes/999/changes", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown: %d", resp.StatusCode)
	}
}

func TestNotesExportAPI(t *testing.T) {
	st, state := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	var sw string
	for _, d := range state.Devices {
		if d.Kind == model.KindSwitch && sw == "" {
			sw = d.ID
		}
	}
	resp, b := do(t, nil, http.MethodPost, srv.URL+"/api/notes", `{"subject":"device:`+sw+`","kind":"runbook","title":"Replace the switch","body":"See [[Power cut]]."}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatal(b)
	}
	id := decode[NoteDTO](t, b).ID
	do(t, nil, http.MethodPost, srv.URL+"/api/notes", `{"title":"Power cut","body":"Start the NAS."}`)
	if resp, b := upload(t, srv.URL+fmt.Sprintf("/api/notes/%d/attachments", id), "manual.pdf", "application/pdf", []byte("%PDF-1.4\n")); resp.StatusCode != http.StatusCreated {
		t.Fatal(b)
	}

	resp, body := do(t, nil, http.MethodGet, srv.URL+"/api/notes/export.zip", "")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/zip" ||
		!strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment; filename=rackward-notes-") {
		t.Fatalf("export: %d %v", resp.StatusCode, resp.Header)
	}
	zr, err := zip.NewReader(bytes.NewReader([]byte(body)), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	for _, want := range []string{"rackward-notes/README.md", fmt.Sprintf("rackward-notes/notes/replace-the-switch-%d.md", id), fmt.Sprintf("rackward-notes/files/%d/manual.pdf", id)} {
		if !names[want] {
			t.Errorf("zip lacks %s: %v", want, names)
		}
	}
}
