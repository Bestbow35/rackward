package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/alert"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/drdoc"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/notes"
	"github.com/Bestbow35/rackward/internal/store"
)

// Notes, runbooks, attachments, credentials locations, the blast radius and
// the disaster-recovery document (M22, decision 0037).

// NotesData is the slice of the store the notes need.
type NotesData interface {
	NoteList(ctx context.Context, q store.NoteQuery) ([]store.Note, error)
	NoteByID(ctx context.Context, id int64) (store.Note, error)
	AddNote(ctx context.Context, in store.NoteInput, by string, now time.Time) (int64, error)
	UpdateNote(ctx context.Context, id int64, in store.NoteInput, version int, by string, now time.Time) (int, error)
	DeleteNote(ctx context.Context, id int64) error
	NoteVersions(ctx context.Context, id int64) ([]store.NoteVersion, error)
	NoteVersion(ctx context.Context, id int64, version int) (store.NoteVersion, error)
	AddAttachment(ctx context.Context, noteID int64, name, typ string, data []byte, by string, now time.Time) (store.Attachment, error)
	AttachmentData(ctx context.Context, id int64) (store.Attachment, []byte, error)
	DeleteAttachment(ctx context.Context, id int64) error
	CredentialRefs(ctx context.Context) ([]store.CredentialRef, error)
	SetCredentialRef(ctx context.Context, subject, location, by string, now time.Time) error
	// M29, decision 0057.
	MarkNoteReviewed(ctx context.Context, id int64, now time.Time) error
	NoteRefs(ctx context.Context) ([]store.NoteRef, error)
	NoteBacklinks(ctx context.Context, id int64) ([]store.Note, error)
	NotesMentioning(ctx context.Context, kind string, targets ...string) ([]store.Note, error)
	Events(ctx context.Context, q store.EventQuery) ([]model.Event, error)
}

// ImpactData is what the blast radius needs besides the state.
type ImpactData interface {
	Services(ctx context.Context) ([]store.Service, error)
	LoadMedia(ctx context.Context) (*store.MediaState, error)
	PowerFeeds(ctx context.Context) ([]store.PowerFeed, error)
}

// NoteDTO is a note as listed, with what it's about.
type NoteDTO struct {
	store.Note
	SubjectName   string `json:"subject_name,omitempty"` // "pve-01", "pve-01 · HTTP :8006"; "" = the lab
	SubjectGone   bool   `json:"subject_gone,omitempty"` // no longer in the inventory
	DeviceID      string `json:"device_id,omitempty"`    // the device it's about (a service's device)
	Snippet       string `json:"snippet,omitempty"`      // around the search match
	SecretWarning bool   `json:"secret_warning,omitempty"`
	// Review (M29): DueAt is when it should be read again (absent when it has
	// no schedule); Due says that date has passed.
	DueAt *time.Time `json:"due_at,omitempty"`
	Due   bool       `json:"due,omitempty"`
	// LinkedFrom lists the notes that link here (a single note only, without text).
	LinkedFrom []NoteDTO `json:"linked_from,omitempty"`
}

func (s *server) notesData(w http.ResponseWriter) (NotesData, bool) {
	n, ok := s.data.(NotesData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store has no notes")
	}
	return n, ok
}

func requestUser(r *http.Request) string {
	u, _ := r.Context().Value(sessionKey).(string)
	return u
}

// subjects names what notes are about.
type subjects struct {
	dev  map[string]*diff.Device
	svc  map[int64]store.Service
	name func(id string) string
	now  time.Time
	// assistant: an MCP tool asks, so flagged notes are withheld.
	assistant bool
}

func (s *server) subjects(ctx context.Context) (*subjects, error) {
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	sb := &subjects{dev: map[string]*diff.Device{}, svc: map[int64]store.Service{}, now: time.Now(), assistant: byAssistant(ctx)}
	for i := range st.Devices {
		sb.dev[st.Devices[i].ID] = &st.Devices[i]
	}
	if id, ok := s.data.(ImpactData); ok {
		svcs, err := id.Services(ctx)
		if err != nil {
			return nil, err
		}
		for _, v := range svcs {
			sb.svc[v.ID] = v
		}
	}
	sb.name = func(id string) string {
		d := sb.dev[id]
		if d == nil {
			return ""
		}
		for _, x := range []string{d.Name, d.Hostname, d.MgmtIP} {
			if x != "" {
				return x
			}
		}
		return d.ID
	}
	return sb, nil
}

func (sb *subjects) dto(n store.Note, q string) NoteDTO {
	shown, secret := withhold(n)
	if sb.assistant {
		n = shown
	}
	d := NoteDTO{Note: n, SecretWarning: secret}
	if at, ok := n.DueAt(); ok {
		d.DueAt, d.Due = &at, !at.After(sb.now)
	}
	if q != "" {
		d.Snippet = notes.Snippet(n.Body, q, 160)
	}
	switch {
	case strings.HasPrefix(n.Subject, "device:"):
		d.DeviceID = strings.TrimPrefix(n.Subject, "device:")
		d.SubjectName = sb.name(d.DeviceID)
		if dev := sb.dev[d.DeviceID]; dev == nil || !dev.Present {
			d.SubjectGone = true
		}
		if d.SubjectName == "" {
			d.SubjectName = d.DeviceID
		}
	case strings.HasPrefix(n.Subject, "service:"):
		id, _ := strconv.ParseInt(strings.TrimPrefix(n.Subject, "service:"), 10, 64)
		if v, ok := sb.svc[id]; ok {
			d.DeviceID, d.SubjectName = v.DeviceID, v.Name
			if v.DeviceName != "" {
				d.SubjectName = v.DeviceName + " · " + v.Name
			}
		} else {
			d.SubjectName, d.SubjectGone = n.Subject, true
		}
	}
	return d
}

// GET /api/notes?q=&subject=&lab=1&kind=&device=
// device= lists the notes on a device and on its services.
func (s *server) noteList(w http.ResponseWriter, r *http.Request) {
	nd, ok := s.notesData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	qv := r.URL.Query()
	q := store.NoteQuery{Q: strings.TrimSpace(qv.Get("q")), Subject: qv.Get("subject"), Lab: qv.Get("lab") == "1", Kind: qv.Get("kind")}
	if qv.Get("due") == "1" {
		q.Due = time.Now()
	}
	list, err := nd.NoteList(ctx, q)
	if err != nil {
		s.log.Error("api: notes", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the notes")
		return
	}
	sb, err := s.subjects(ctx)
	if err != nil {
		s.log.Error("api: notes", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the notes")
		return
	}
	dev := qv.Get("device")
	out := make([]NoteDTO, 0, len(list))
	for _, n := range list {
		d := sb.dto(n, q.Q)
		if dev != "" && d.DeviceID != dev || sb.assistant && d.SecretWarning && !findable(d.Note, q.Q) {
			continue
		}
		out = append(out, d)
	}
	creds, err := nd.CredentialRefs(ctx)
	if err != nil {
		s.log.Error("api: credentials", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the notes")
		return
	}
	if dev != "" {
		kept := []store.CredentialRef{}
		for _, c := range creds {
			if c.Subject == "device:"+dev {
				kept = append(kept, c)
			}
		}
		creds = kept
	}
	due := 0
	for _, n := range out {
		if n.Due {
			due++
		}
	}
	res := map[string]any{"notes": out, "credentials": creds, "max_attachment": store.MaxAttachment, "due_count": due}
	if dev != "" {
		// Notes about something else that mention this device or its services.
		res["mentioned"], err = s.mentioning(ctx, nd, sb, dev, out)
		if err != nil {
			s.log.Error("api: notes mentioning", "err", err)
			writeError(w, http.StatusInternalServerError, "could not load the notes")
			return
		}
	}
	writeJSON(w, http.StatusOK, res)
}

// mentioning lists the notes that link to a device or one of its services and
// aren't already about it.
func (s *server) mentioning(ctx context.Context, nd NotesData, sb *subjects, dev string, own []NoteDTO) ([]NoteDTO, error) {
	have := map[int64]bool{}
	for _, n := range own {
		have[n.ID] = true
	}
	out := []NoteDTO{}
	add := func(ns []store.Note) {
		for _, n := range ns {
			if !have[n.ID] {
				have[n.ID] = true
				out = append(out, sb.dto(n, ""))
			}
		}
	}
	ns, err := nd.NotesMentioning(ctx, notes.LinkDevice, dev)
	if err != nil {
		return nil, err
	}
	add(ns)
	var svcs []string
	for id, v := range sb.svc {
		if v.DeviceID == dev {
			svcs = append(svcs, strconv.FormatInt(id, 10))
		}
	}
	if len(svcs) > 0 {
		if ns, err = nd.NotesMentioning(ctx, notes.LinkService, svcs...); err != nil {
			return nil, err
		}
		add(ns)
	}
	return out, nil
}

type noteBody struct {
	Subject string `json:"subject"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	Version int    `json:"version,omitempty"` // PUT: the version it was edited from (0 = don't check)
	// ReviewEvery is months between reviews (0, 3, 6, 12); absent keeps what the note has (M29).
	ReviewEvery *int `json:"review_every,omitempty"`
}

func noteID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "not found")
		return 0, false
	}
	return id, true
}

func (s *server) writeNote(w http.ResponseWriter, ctx context.Context, nd NotesData, id int64, code int) {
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
	d := sb.dto(n, "")
	from, err := nd.NoteBacklinks(ctx, id)
	if err != nil {
		s.manualError(w, "load the note", err)
		return
	}
	for _, f := range from {
		d.LinkedFrom = append(d.LinkedFrom, sb.dto(f, ""))
	}
	writeJSON(w, code, d)
}

// readNoteBody reads a note's JSON: larger than other writes (a body of up
// to MaxNoteBody, escaped).
func readNoteBody(w http.ResponseWriter, r *http.Request, v *noteBody) bool {
	b, err := readBody(w, r, store.MaxNoteBody*2+16<<10)
	if err == nil {
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		err = dec.Decode(v)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad request body: "+err.Error())
		return false
	}
	return true
}

// POST /api/notes {subject, kind, title, body}
func (s *server) addNote(w http.ResponseWriter, r *http.Request) {
	nd, ok := s.notesData(w)
	if !ok {
		return
	}
	var b noteBody
	if !readNoteBody(w, r, &b) {
		return
	}
	if b.Kind == "" {
		b.Kind = store.NoteKindNote
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	id, err := nd.AddNote(ctx, store.NoteInput{Subject: b.Subject, Kind: b.Kind, Title: b.Title, Body: b.Body, ReviewEvery: b.ReviewEvery}, requestUser(r), time.Now())
	if err != nil {
		s.manualError(w, "save the note", err)
		return
	}
	s.writeNote(w, ctx, nd, id, http.StatusCreated)
}

// GET /api/notes/{id}
func (s *server) getNote(w http.ResponseWriter, r *http.Request) {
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
	s.writeNote(w, ctx, nd, id, http.StatusOK)
}

// PUT /api/notes/{id} {subject, kind, title, body, version}
func (s *server) putNote(w http.ResponseWriter, r *http.Request) {
	nd, ok := s.notesData(w)
	if !ok {
		return
	}
	id, ok := noteID(w, r)
	if !ok {
		return
	}
	var b noteBody
	if !readNoteBody(w, r, &b) {
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if _, err := nd.UpdateNote(ctx, id, store.NoteInput{Subject: b.Subject, Kind: b.Kind, Title: b.Title, Body: b.Body, ReviewEvery: b.ReviewEvery},
		b.Version, requestUser(r), time.Now()); err != nil {
		s.manualError(w, "save the note", err)
		return
	}
	s.writeNote(w, ctx, nd, id, http.StatusOK)
}

// DELETE /api/notes/{id}
func (s *server) deleteNote(w http.ResponseWriter, r *http.Request) {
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
	if err := nd.DeleteNote(ctx, id); err != nil {
		s.manualError(w, "remove the note", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/notes/{id}/versions
func (s *server) noteVersions(w http.ResponseWriter, r *http.Request) {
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
	vs, err := nd.NoteVersions(ctx, id)
	if err != nil {
		s.manualError(w, "load the versions", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": vs})
}

// GET /api/notes/{id}/versions/{v}
func (s *server) noteVersion(w http.ResponseWriter, r *http.Request) {
	nd, ok := s.notesData(w)
	if !ok {
		return
	}
	id, ok := noteID(w, r)
	if !ok {
		return
	}
	v, err := strconv.Atoi(r.PathValue("v"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	nv, err := nd.NoteVersion(ctx, id, v)
	if err != nil {
		s.manualError(w, "load the version", err)
		return
	}
	writeJSON(w, http.StatusOK, nv)
}

// POST /api/notes/{id}/attachments (multipart, field "file")
func (s *server) addAttachment(w http.ResponseWriter, r *http.Request) {
	nd, ok := s.notesData(w)
	if !ok {
		return
	}
	id, ok := noteID(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, store.MaxAttachment+1<<20)
	f, hdr, err := r.FormFile("file")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("files can be up to %d MB", store.MaxAttachment>>20))
			return
		}
		writeError(w, http.StatusBadRequest, "send the file as multipart form field \"file\"")
		return
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, store.MaxAttachment+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read the file")
		return
	}
	typ := http.DetectContentType(data)
	if ct := hdr.Header.Get("Content-Type"); ct != "" && ct != "application/octet-stream" {
		if mt, _, err := mime.ParseMediaType(ct); err == nil {
			typ = mt
		}
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	a, err := nd.AddAttachment(ctx, id, path.Base(strings.ReplaceAll(hdr.Filename, `\`, "/")), typ, data, requestUser(r), time.Now())
	if err != nil {
		s.manualError(w, "keep the file", err)
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

// GET /api/attachments/{id}[?inline=1]
func (s *server) attachment(w http.ResponseWriter, r *http.Request) {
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
	a, data, err := nd.AttachmentData(ctx, id)
	if err != nil {
		s.manualError(w, "load the file", err)
		return
	}
	h := w.Header()
	disp := "attachment"
	typ := "application/octet-stream"
	// Only PDFs and raster images, and only when their bytes say so too,
	// may be opened in the browser. Never HTML or SVG on Rackward's origin.
	if notes.Inline(a.Type) && notes.Inline(http.DetectContentType(data)) {
		typ = a.Type
		if r.URL.Query().Get("inline") == "1" {
			disp = "inline"
		}
	}
	h.Set("Content-Type", typ)
	h.Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": a.Name}))
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cache-Control", "private, no-cache")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// DELETE /api/attachments/{id}
func (s *server) deleteAttachment(w http.ResponseWriter, r *http.Request) {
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
	if err := nd.DeleteAttachment(ctx, id); err != nil {
		s.manualError(w, "remove the file", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type credentialBody struct {
	Location string `json:"location"`
}

// PUT /api/credentials/{subject} {location}: where its login is kept.
func (s *server) putCredential(w http.ResponseWriter, r *http.Request) {
	nd, ok := s.notesData(w)
	if !ok {
		return
	}
	var b credentialBody
	if !decodeStrict(w, r, &b) {
		return
	}
	if notes.LooksSecret(b.Location) {
		writeError(w, http.StatusBadRequest, "this looks like a password or key: write where it's kept (a password manager entry, a sticker), not the secret itself")
		return
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	if err := nd.SetCredentialRef(ctx, r.PathValue("subject"), b.Location, requestUser(r), time.Now()); err != nil {
		s.manualError(w, "save the credentials location", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DomainHit is a name (M11 route) that goes dark.
type DomainHit struct {
	Host string `json:"host"`
	URL  string `json:"url"`
}

// ImpactDTO is the blast radius of a device or service.
type ImpactDTO struct {
	alert.Impact
	Domains []DomainHit `json:"domains"`
}

// GET /api/impact?subject=device:<id>|service:<id>
func (s *server) impact(w http.ResponseWriter, r *http.Request) {
	idata, ok := s.data.(ImpactData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store has no services")
		return
	}
	subject := r.URL.Query().Get("subject")
	if !strings.HasPrefix(subject, "device:") && !strings.HasPrefix(subject, "service:") {
		writeError(w, http.StatusBadRequest, "subject must be device:<id> or service:<id>")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	im, err := s.buildImpact(ctx, idata, subject, time.Now())
	if err != nil {
		s.log.Error("api: impact", "err", err)
		writeError(w, http.StatusInternalServerError, "could not work out the blast radius")
		return
	}
	writeJSON(w, http.StatusOK, im)
}

func (s *server) buildImpact(ctx context.Context, idata ImpactData, subject string, now time.Time) (*ImpactDTO, error) {
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return nil, err
	}
	svcs, err := idata.Services(ctx)
	if err != nil {
		return nil, err
	}
	med, err := idata.LoadMedia(ctx)
	if err != nil {
		return nil, err
	}
	feeds, err := idata.PowerFeeds(ctx)
	if err != nil {
		return nil, err
	}
	g := alert.NewGraph(st, svcs, med, now)
	var rows [][2]string
	for _, f := range feeds {
		rows = append(rows, [2]string{f.Feed, f.DeviceID})
	}
	g.SetPower(alert.PowerFeeders(rows))
	im := g.Impact(subject)
	out := &ImpactDTO{Impact: im, Domains: []DomainHit{}}
	deadDev := map[string]bool{}
	for _, id := range im.DeadIDs {
		deadDev[id] = true
	}
	deadSvc := map[int64]bool{}
	for _, v := range im.Services {
		deadSvc[v.ID] = true
	}
	if id, ok := strings.CutPrefix(subject, "service:"); ok {
		n, _ := strconv.ParseInt(id, 10, 64)
		deadSvc[n] = true
	}
	seen := map[string]bool{}
	for _, rt := range buildRoutes(st, svcs, now) {
		if !rt.Enabled || seen[rt.URL] {
			continue
		}
		if deadDev[rt.DeviceID] || deadDev[rt.ProxyID] || rt.ServiceID != 0 && deadSvc[rt.ServiceID] {
			seen[rt.URL] = true
			out.Domains = append(out.Domains, DomainHit{Host: rt.Host + rt.Path, URL: rt.URL})
		}
	}
	return out, nil
}

// DRDoc is the disaster-recovery document as the page shows it.
type DRDoc struct {
	*drdoc.Doc
}

func (s *server) buildDR(ctx context.Context) (*drdoc.Doc, error) {
	src, ok := s.data.(drdoc.Source)
	if !ok {
		return nil, errors.New("this store can't build the document")
	}
	in, err := drdoc.Load(ctx, src, drdoc.Options{Now: time.Now(), Version: s.build.Version, BackupMaxAge: s.rules.BackupMaxAge})
	if err != nil {
		return nil, err
	}
	if byAssistant(ctx) {
		for i, n := range in.Notes {
			if n, secret := withhold(n); secret {
				n.Body = "*Withheld: Rackward flagged this note as possibly holding a password or key. Read it in Rackward.*"
				in.Notes[i] = n
			}
		}
	}
	return drdoc.Build(in), nil
}

// GET /api/dr | /api/dr.md | /api/dr.pdf
func (s *server) drDoc(format string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
		defer cancel()
		doc, err := s.buildDR(ctx)
		if err != nil {
			s.log.Error("api: dr doc", "err", err)
			writeError(w, http.StatusInternalServerError, "could not build the document")
			return
		}
		name := "disaster-recovery-" + doc.GeneratedAt.Format("2006-01-02")
		switch format {
		case "md":
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + ".md"}))
			_, _ = io.WriteString(w, doc.Markdown)
		case "pdf":
			pdf, err := drdoc.PDF(doc.Markdown, doc.Title, doc.GeneratedAt)
			if err != nil {
				s.log.Error("api: dr pdf", "err", err)
				writeError(w, http.StatusInternalServerError, "could not build the PDF")
				return
			}
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + ".pdf"}))
			_, _ = w.Write(pdf)
		default:
			writeJSON(w, http.StatusOK, DRDoc{Doc: doc})
		}
	}
}
