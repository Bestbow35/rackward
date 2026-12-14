package api

import (
	"context"
	"mime"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/noteexport"
	"github.com/Bestbow35/rackward/internal/store"
)

// Linked notes, review dates, "changed since written" and the Markdown
// export (M29, decision 0057).

// LinkTargets is everything a [[link]] can point at, named: it fills the
// picker and lets the page show a link as what it is, missing or removed.
type LinkTargets struct {
	Notes    []NoteTarget    `json:"notes"`
	Devices  []DeviceTarget  `json:"devices"`
	Services []ServiceTarget `json:"services"`
}

// NoteTarget is a note a link can point at.
type NoteTarget struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
	About string `json:"about,omitempty"` // "pve-01"; "" = the whole lab
}

// DeviceTarget is a device a link can point at; Present false = no longer in the inventory.
type DeviceTarget struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Guest   bool   `json:"guest,omitempty"`
	Present bool   `json:"present"`
}

// ServiceTarget is a service a link can point at.
type ServiceTarget struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
}

// GET /api/notes/targets
func (s *server) noteTargets(w http.ResponseWriter, r *http.Request) {
	nd, ok := s.notesData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	refs, err := nd.NoteRefs(ctx)
	if err != nil {
		s.manualError(w, "load the notes", err)
		return
	}
	sb, err := s.subjects(ctx)
	if err != nil {
		s.manualError(w, "load the notes", err)
		return
	}
	out := LinkTargets{Notes: make([]NoteTarget, 0, len(refs)), Devices: []DeviceTarget{}, Services: []ServiceTarget{}}
	for _, n := range refs {
		d := sb.dto(store.Note{Subject: n.Subject}, "")
		out.Notes = append(out.Notes, NoteTarget{ID: n.ID, Title: n.Title, Kind: n.Kind, About: d.SubjectName})
	}
	for id, d := range sb.dev {
		out.Devices = append(out.Devices, DeviceTarget{ID: id, Name: sb.name(id), Kind: string(d.Kind), Guest: d.IsGuest(), Present: d.Present})
	}
	sort.Slice(out.Devices, func(i, j int) bool {
		a, b := out.Devices[i], out.Devices[j]
		if la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name); la != lb {
			return la < lb
		}
		return a.ID < b.ID
	})
	for _, v := range sb.svc {
		out.Services = append(out.Services, ServiceTarget{ID: v.ID, Name: v.Name, DeviceID: v.DeviceID, DeviceName: v.DeviceName})
	}
	sort.Slice(out.Services, func(i, j int) bool { return out.Services[i].ID < out.Services[j].ID })
	writeJSON(w, http.StatusOK, out)
}

// POST /api/notes/{id}/reviewed: read again, still right.
func (s *server) noteReviewed(w http.ResponseWriter, r *http.Request) {
	nd, ok := s.notesData(w)
	if !ok {
		return
	}
	id, ok := noteID(w, r)
	if !ok {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := nd.MarkNoteReviewed(ctx, id, time.Now()); err != nil {
		s.manualError(w, "mark the note reviewed", err)
		return
	}
	s.writeNote(w, ctx, nd, id, http.StatusOK)
}

// What counts as a change to a device since its note was written. The first
// group is the device's own events, the second its guests'.
var (
	changeOwn = map[model.EventKind]string{
		model.EventConfigChanged:  "config",
		model.EventVersionChanged: "version",
		model.EventLinkAdded:      "link",
		model.EventLinkRemoved:    "link",
		model.EventLinkMoved:      "link",
		model.EventIPChanged:      "address",
	}
	changeGuest = map[model.EventKind]string{
		model.EventDeviceNew:     "guest",
		model.EventDeviceGone:    "guest",
		model.EventDeviceAdded:   "guest",
		model.EventDeviceRemoved: "guest",
	}
)

// NoteChange is one change since a note was last edited.
type NoteChange struct {
	TS         time.Time `json:"ts"`
	Category   string    `json:"category"` // config | version | link | address | guest
	Kind       string    `json:"kind"`
	Summary    string    `json:"summary"`
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
}

// NoteChanges is what changed on a note's device since the note was edited or reviewed.
type NoteChanges struct {
	Since      time.Time      `json:"since"`
	DeviceID   string         `json:"device_id"`
	DeviceName string         `json:"device_name"`
	Total      int            `json:"total"`
	Counts     map[string]int `json:"counts"`
	Items      []NoteChange   `json:"items"` // newest first, at most 8
}

const changeItems = 8

// GET /api/notes/{id}/changes
func (s *server) noteChanges(w http.ResponseWriter, r *http.Request) {
	nd, ok := s.notesData(w)
	if !ok {
		return
	}
	id, ok := noteID(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	n, err := nd.NoteByID(ctx, id)
	if err != nil {
		s.manualError(w, "load the note", err)
		return
	}
	sb, err := s.subjects(ctx)
	if err != nil {
		s.manualError(w, "load the note", err)
		return
	}
	dev := sb.dto(n, "").DeviceID
	if dev == "" {
		writeError(w, http.StatusBadRequest, "this note isn't about a device or a service")
		return
	}
	// The clock starts at the later of the last edit and the last review: a
	// note someone read and called right isn't stale for what came before.
	since := n.UpdatedAt
	if n.ReviewedAt.After(since) {
		since = n.ReviewedAt
	}
	ids := []string{dev}
	for gid, d := range sb.dev {
		if d.IsGuest() && d.ParentID == dev {
			ids = append(ids, gid)
		}
	}
	var kinds []string
	for k := range changeOwn {
		kinds = append(kinds, string(k))
	}
	for k := range changeGuest {
		kinds = append(kinds, string(k))
	}
	evs, err := nd.Events(ctx, store.EventQuery{DeviceIDs: ids, Since: since, Kinds: kinds, Limit: 1000})
	if err != nil {
		s.log.Error("api: note changes", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the changes")
		return
	}
	out := NoteChanges{Since: since, DeviceID: dev, DeviceName: sb.name(dev), Counts: map[string]int{}, Items: []NoteChange{}}
	for _, e := range evs {
		var cat string
		var ok bool
		if e.DeviceID == dev {
			cat, ok = changeOwn[e.Kind]
		} else {
			cat, ok = changeGuest[e.Kind]
		}
		if !ok {
			continue
		}
		out.Total++
		out.Counts[cat]++
		if len(out.Items) < changeItems {
			out.Items = append(out.Items, NoteChange{TS: e.TS, Category: cat, Kind: string(e.Kind), Summary: e.Summary,
				DeviceID: e.DeviceID, DeviceName: sb.name(e.DeviceID)})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// GET /api/notes/export.zip: every note as Markdown, attachments beside them.
func (s *server) noteExport(w http.ResponseWriter, r *http.Request) {
	nd, ok := s.notesData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	sb, err := s.subjects(ctx)
	if err != nil {
		s.manualError(w, "export the notes", err)
		return
	}
	now := time.Now()
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "rackward-notes-" + now.UTC().Format("2006-01-02") + ".zip"}))
	h.Set("Cache-Control", "private, no-store")
	names := func(subject string) (string, bool) {
		d := sb.dto(store.Note{Subject: subject}, "")
		return d.SubjectName, d.SubjectGone
	}
	if err := noteexport.Write(ctx, w, nd, names, now); err != nil {
		// The status is sent; the client gets a broken zip, the log the reason.
		s.log.Error("api: notes export", "err", err)
	}
}
