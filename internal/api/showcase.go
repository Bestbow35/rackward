package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/showcase"
	"github.com/Bestbow35/rackward/internal/store"
)

// Showcase (M25, decisions 0041 and 0132): pictures of the real pages with
// every name and address replaced, and public share links that serve a frozen
// copy of them. The pages are drawn by the UI itself, in a frame that only gets
// scrubbed data (showcase_data.go); the stats card is drawn here.

// ShowcaseData is the store's side of the showcase.
type ShowcaseData interface {
	Setting(ctx context.Context, key string) (string, bool, error)
	SetSetting(ctx context.Context, key, value string) error
	Racks(ctx context.Context) ([]store.Rack, error)
	Rooms(ctx context.Context) ([]store.HomeRoom, error)
	Assets(ctx context.Context) ([]store.Asset, error)
	AddShare(ctx context.Context, sh store.Share) (int64, error)
	Shares(ctx context.Context) ([]store.Share, error)
	ShareByID(ctx context.Context, id int64) (store.Share, error)
	ShareByToken(ctx context.Context, token string) (store.Share, error)
	SetShareParts(ctx context.Context, id int64, parts []store.SharePart, now time.Time) error
	ShareImage(ctx context.Context, id int64, n int) ([]byte, error)
	DeleteShare(ctx context.Context, id int64) error
	ShareViewed(ctx context.Context, id int64, at time.Time) error
}

const sharingKey = "showcase.sharing"

func (s *server) showcaseData(w http.ResponseWriter) (ShowcaseData, bool) {
	m, ok := s.data.(ShowcaseData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "this store can't make a showcase")
	}
	return m, ok
}

// ShowSpec is what a share link shows and how, so that Refresh takes the same
// pictures again.
type ShowSpec struct {
	Items     []string `json:"items"`                // card | rack:<id> | a page: map, home, services…
	HideNames bool     `json:"hide_names,omitempty"` // kinds instead of made-up names
	Models    *bool    `json:"models,omitempty"`
	Addresses bool     `json:"addresses,omitempty"`
	Titles    bool     `json:"titles,omitempty"` // real names of films, series, albums and books
	Dark      bool     `json:"dark,omitempty"`
	Size      string   `json:"size,omitempty"`    // desktop | large | phone
	Whole     []string `json:"whole,omitempty"`   // items shown from top to bottom, not one screen of them
	Sidebar   bool     `json:"sidebar,omitempty"` // with the menu
	Title     string   `json:"title,omitempty"`
}

// showPages are the pages the showcase offers, with the title of their picture.
var showPages = map[string]string{
	"home": "Home", "map": "Network map", "racks": "Racks", "media": "Media", "services": "Services", "health": "Health",
	"power": "Power", "backups": "Backups", "updates": "Updates", "ipam": "IP addresses", "exposure": "Exposure",
	"domains": "Domains", "alerts": "Alerts", "assets": "Assets", "models": "Models",
}

// maxPictures bounds a share link.
const maxPictures = 24

func (sp ShowSpec) check() error {
	if len(sp.Items) == 0 {
		return errors.New("choose at least one picture")
	}
	if len(sp.Items) > maxPictures {
		return fmt.Errorf("at most %d pictures", maxPictures)
	}
	if utf8.RuneCountInString(sp.Title) > 80 {
		return errors.New("title: at most 80 characters")
	}
	if sp.Size != "" && sp.Size != "desktop" && sp.Size != "large" && sp.Size != "phone" {
		return errors.New("size: desktop, large or phone")
	}
	for _, it := range append(slices.Clone(sp.Items), sp.Whole...) {
		if _, ok := showPages[it]; ok || it == "card" {
			continue
		}
		if _, ok := rackItem(it); ok {
			continue
		}
		return fmt.Errorf("unknown picture %q", it)
	}
	return nil
}

func rackItem(it string) (int64, bool) {
	id, ok := strings.CutPrefix(it, "rack:")
	n, err := strconv.ParseInt(id, 10, 64)
	return n, ok && err == nil && n > 0
}

// showStats are the stats card's numbers.
func (s *server) showStats(ctx context.Context, st *diff.State, links []showcase.Link) showcase.Stats {
	var out showcase.Stats
	for i := range st.Devices {
		d := &st.Devices[i]
		switch {
		case !d.Present:
		case d.IsGuest():
			out.Guests++
		case d.Kind != model.KindClient:
			out.Devices++
		}
	}
	out.Links, out.FastLinks = showcase.Cables(links)
	if sd, ok := s.data.(ServiceData); ok {
		if svcs, err := sd.Services(ctx); err == nil {
			now := time.Now()
			rolls, rerr := sd.Rollups(ctx, now.Add(-30*24*time.Hour))
			ok, fail := 0, 0
			for _, v := range svcs {
				if !v.Check.Enabled {
					continue
				}
				out.Services++
				if rerr == nil {
					for _, r := range rolls[v.Check.ID] {
						ok, fail = ok+r.OK, fail+r.Fail
					}
				}
			}
			if ok+fail > 0 {
				p := 100 * float64(ok) / float64(ok+fail)
				out.Uptime = &p
			}
		}
	}
	if pd, ok := s.data.(PowerData); ok {
		if rep, err := s.buildPower(ctx, pd, time.Now()); err == nil && rep.Lab.Meters > 0 {
			w := rep.Lab.Watts
			out.Watts = &w
		}
	}
	return out
}

// readStats reads the lab and counts it.
func (s *server) readStats(ctx context.Context) (showcase.Stats, error) {
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return showcase.Stats{}, err
	}
	topo, err := s.buildTopology(ctx, newIndex(st), false)
	if err != nil {
		return showcase.Stats{}, err
	}
	links := make([]showcase.Link, 0, len(topo.Links))
	for _, l := range topo.Links {
		links = append(links, showcase.Link{A: l.A.DeviceID, B: l.B.DeviceID, SpeedMbps: l.SpeedMbps, Down: l.Status == "down"})
	}
	return s.showStats(ctx, st, links), nil
}

func leakError(w http.ResponseWriter, leaks []string) {
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
		"error": "This would still show something that identifies your lab: " + strings.Join(leaks, ", ") + ".",
		"leaks": leaks,
	})
}

// --- GET /api/showcase ---

// ShareDTO is a share link in the list.
type ShareDTO struct {
	store.Share
	Path    string   `json:"path"`
	Show    ShowSpec `json:"show"`
	Expired bool     `json:"expired"`
}

// ShowcaseReport is GET /api/showcase. The rack names are the real ones: only
// the owner's page shows them, to choose from.
type ShowcaseReport struct {
	Sharing bool       `json:"sharing"`
	Racks   []ShowRack `json:"racks"`
	Summary string     `json:"summary"`
	Shares  []ShareDTO `json:"shares"`
	BaseURL string     `json:"base_url,omitempty"`
	Title   string     `json:"title"` // the stats card's heading when none is given
}

// ShowRack is a rack that can be shown on its own.
type ShowRack struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Units int    `json:"units"`
	Form  string `json:"form,omitempty"` // "box": a media box, sized in holes; "din": DIN rails
}

func (s *server) showcasePage(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.showcaseData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	stats, err := s.readStats(ctx)
	var racks []store.Rack
	var sharing bool
	var shares []store.Share
	if err == nil {
		racks, err = sd.Racks(ctx)
	}
	if err == nil {
		sharing, err = s.sharingOn(ctx, sd)
	}
	if err == nil {
		shares, err = sd.Shares(ctx)
	}
	if err != nil {
		s.log.Error("api: showcase", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the lab")
		return
	}
	out := ShowcaseReport{Sharing: sharing, Racks: []ShowRack{}, Summary: showcase.Summary(stats), Shares: []ShareDTO{},
		BaseURL: s.baseURL, Title: showcase.DefaultTitle}
	for _, rk := range racks {
		out.Racks = append(out.Racks, ShowRack{ID: rk.ID, Name: rk.Name, Units: rk.Units, Form: rk.Form})
	}
	now := time.Now()
	for _, sh := range shares {
		d := ShareDTO{Share: sh, Path: "/share/" + sh.Token, Expired: sh.Expires != nil && !now.Before(*sh.Expires)}
		_ = json.Unmarshal([]byte(sh.Spec), &d.Show)
		d.Show.Items = nonNil(d.Show.Items)
		out.Shares = append(out.Shares, d)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) sharingOn(ctx context.Context, sd ShowcaseData) (bool, error) {
	v, _, err := sd.Setting(ctx, sharingKey)
	return v == "on", err
}

// --- the stats card, and the check of a picture ---

// GET /api/showcase/card?theme=dark&title=[&download=1]
func (s *server) showcaseCard(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	svg, ok := s.card(ctx, w, ShowSpec{Items: []string{"card"}, Title: q.Get("title"), Dark: q.Get("theme") == "dark"})
	if !ok {
		return
	}
	if q.Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="rackward-card-%s.svg"`, time.Now().Format(time.DateOnly)))
	}
	serveSVG(w, svg)
}

// card draws the stats card; a title that names the lab is refused.
func (s *server) card(ctx context.Context, w http.ResponseWriter, sp ShowSpec) (string, bool) {
	if err := sp.check(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	if !s.harmless(ctx, w, sp.Title) {
		return "", false
	}
	stats, err := s.readStats(ctx)
	if err != nil {
		s.log.Error("api: showcase card", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the lab")
		return "", false
	}
	return string(showcase.CardSVG(stats, showcase.Options{Dark: sp.Dark, Title: sp.Title})), true
}

// harmless looks for everything the store knows in texts that will be public.
// Something found: the answer is written, and says what.
func (s *server) harmless(ctx context.Context, w http.ResponseWriter, texts ...string) bool {
	names, err := s.showNames(ctx)
	if err != nil {
		s.log.Error("api: showcase", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the lab")
		return false
	}
	var leaks []string
	for _, t := range texts {
		leaks = append(leaks, names.Find(t)...)
	}
	if slices.Sort(leaks); len(leaks) > 0 {
		leakError(w, slices.Compact(leaks))
		return false
	}
	return true
}

// maxShowText bounds the text of one picture.
const maxShowText = 4 << 20

// POST /api/showcase/check: a picture's visible text (plain text) → 204, or
// 422 with what in it identifies the lab. The last look before a download.
func (s *server) checkShowcase(w http.ResponseWriter, r *http.Request) {
	b, err := readBody(w, r, maxShowText)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if s.harmless(ctx, w, string(b)) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func serveSVG(w http.ResponseWriter, svg string) {
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(svg)) //nolint:gosec // G705: our own drawing, every text escaped; image/svg+xml with a sandbox CSP
}

// --- settings and share links ---

// PUT /api/showcase/settings {sharing}
func (s *server) putShowcaseSettings(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.showcaseData(w)
	if !ok {
		return
	}
	var b struct {
		Sharing *bool `json:"sharing"`
	}
	if !decodeStrict(w, r, &b) {
		return
	}
	if b.Sharing == nil {
		writeError(w, http.StatusBadRequest, "sharing: true or false")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	v := "off"
	if *b.Sharing {
		v = "on"
	}
	if err := sd.SetSetting(ctx, sharingKey, v); err != nil {
		s.log.Error("api: showcase settings", "err", err)
		writeError(w, http.StatusInternalServerError, "could not save the setting")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// maxShareBody bounds an upload: every picture of a link together.
const maxShareBody = 96 << 20

// sharePicture describes an uploaded picture; its PNG is the form file "png<n>",
// n being its place in the list.
type sharePicture struct {
	Item  string `json:"item"`
	Text  string `json:"text"`  // everything it shows as text
	Width int    `json:"width"` // CSS pixels; its PNG may have more
}

type shareBody struct {
	ShowSpec
	ExpiresDays int            `json:"expires_days"` // 0 = never; 1, 7 or 30
	Pictures    []sharePicture `json:"pictures"`
}

// readShare reads an upload: multipart/form-data, "share" (JSON, shareBody)
// first, then the pictures.
func (s *server) readShare(w http.ResponseWriter, r *http.Request) (shareBody, map[int][]byte, bool) {
	var b shareBody
	bad := func(msg string) (shareBody, map[int][]byte, bool) {
		writeError(w, http.StatusBadRequest, msg)
		return b, nil, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxShareBody)
	mr, err := r.MultipartReader()
	if err != nil {
		return bad("send the pictures as multipart/form-data")
	}
	pngs := map[int][]byte{}
	for first := true; ; first = false {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) && !first {
			return b, pngs, true
		}
		if err != nil {
			return bad("the upload is too big or incomplete")
		}
		if first {
			dec := json.NewDecoder(io.LimitReader(p, maxPictures*maxShowText))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&b); p.FormName() != "share" || err != nil {
				return bad(`"share" must come first: what the link shows, as JSON`)
			}
			continue
		}
		num, ok := strings.CutPrefix(p.FormName(), "png")
		n, err := strconv.Atoi(num)
		if !ok || err != nil || n < 0 || n >= len(b.Pictures) || pngs[n] != nil {
			return bad("unexpected part in the upload")
		}
		if pngs[n], err = io.ReadAll(p); err != nil {
			return bad("the upload is too big or incomplete")
		}
	}
}

// shareParts turns an upload into what the link serves. Each item has its
// picture (the stats card is drawn here), and no text in any of them, or in the
// title, may identify the lab.
func (s *server) shareParts(ctx context.Context, w http.ResponseWriter, sd ShowcaseData, sp ShowSpec, pics []sharePicture, pngs map[int][]byte) ([]store.SharePart, bool) {
	texts := []string{sp.Title}
	for _, p := range pics {
		texts = append(texts, p.Text)
	}
	if !s.harmless(ctx, w, texts...) {
		return nil, false
	}
	racks, err := sd.Racks(ctx)
	if err != nil {
		s.log.Error("api: share", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the racks")
		return nil, false
	}
	names, err := s.showNames(ctx)
	if err != nil {
		s.log.Error("api: share", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the lab")
		return nil, false
	}
	var parts []store.SharePart
	for _, it := range sp.Items {
		part := store.SharePart{Name: it, Title: showPages[it]}
		if it == "card" {
			svg, ok := s.card(ctx, w, sp)
			if !ok {
				return nil, false
			}
			part.Title, part.SVG = "Stats", svg
			parts = append(parts, part)
			continue
		}
		if id, ok := rackItem(it); ok {
			i := slices.IndexFunc(racks, func(rk store.Rack) bool { return rk.ID == id })
			if i < 0 {
				writeError(w, http.StatusNotFound, "no such rack")
				return nil, false
			}
			part.Name, part.Title = "rack:"+strconv.Itoa(i+1), names.Rack(racks[i].Name) // as in its picture
		}
		i := slices.IndexFunc(pics, func(p sharePicture) bool { return p.Item == it })
		if i < 0 || pngs[i] == nil {
			writeError(w, http.StatusBadRequest, "the picture of "+strconv.Quote(it)+" is missing")
			return nil, false
		}
		b, pw, ph, err := showcase.PNG(pngs[i])
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return nil, false
		}
		part.PNG, part.Width = b, pw
		if cw := pics[i].Width; cw > 0 && cw < pw {
			part.Width = cw
		}
		part.Height = max(1, ph*part.Width/pw)
		parts = append(parts, part)
	}
	return parts, true
}

// POST /api/shares: multipart, see readShare.
func (s *server) addShare(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.showcaseData(w)
	if !ok {
		return
	}
	b, pngs, ok := s.readShare(w, r)
	if !ok {
		return
	}
	b.Title = strings.TrimSpace(b.Title)
	if err := b.check(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	switch b.ExpiresDays {
	case 0, 1, 7, 30:
	default:
		writeError(w, http.StatusBadRequest, "expires_days: 0 (never), 1, 7 or 30")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if on, err := s.sharingOn(ctx, sd); err != nil || !on {
		writeError(w, http.StatusConflict, "Public links are off. Turn them on first.")
		return
	}
	parts, ok := s.shareParts(ctx, w, sd, b.ShowSpec, b.Pictures, pngs)
	if !ok {
		return
	}
	spec, _ := json.Marshal(b.ShowSpec)
	now := time.Now()
	sh := store.Share{Token: newShareToken(), Title: cmp.Or(b.Title, showcase.DefaultTitle), Spec: string(spec),
		Parts: parts, Created: now, CreatedBy: requestUser(r)}
	if b.ExpiresDays > 0 {
		e := now.AddDate(0, 0, b.ExpiresDays)
		sh.Expires = &e
	}
	id, err := sd.AddShare(ctx, sh)
	if err != nil {
		s.log.Error("api: add share", "err", err)
		writeError(w, http.StatusInternalServerError, "could not save the share link")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "token": sh.Token, "path": "/share/" + sh.Token})
}

func newShareToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// POST /api/shares/{id}/refresh: new pictures of the same choice under the same
// link. Multipart, see readShare; what the link shows stays as it was made.
func (s *server) refreshShare(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.showcaseData(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	b, pngs, ok := s.readShare(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	sh, err := sd.ShareByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such share link")
		return
	}
	if err != nil {
		s.log.Error("api: share", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read the share link")
		return
	}
	var sp ShowSpec
	if err := json.Unmarshal([]byte(sh.Spec), &sp); err != nil {
		writeError(w, http.StatusConflict, "this link's choice can't be read; make a new one")
		return
	}
	parts, ok := s.shareParts(ctx, w, sd, sp, b.Pictures, pngs)
	if !ok {
		return
	}
	if err := sd.SetShareParts(ctx, id, parts, time.Now()); err != nil {
		s.log.Error("api: refresh share", "err", err)
		writeError(w, http.StatusInternalServerError, "could not save the share link")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/shares/{id}: revoke.
func (s *server) deleteShare(w http.ResponseWriter, r *http.Request) {
	sd, ok := s.showcaseData(w)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := sd.DeleteShare(ctx, id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such share link")
		return
	} else if err != nil {
		s.log.Error("api: revoke share", "err", err)
		writeError(w, http.StatusInternalServerError, "could not revoke the share link")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- the public page: GET /share/{token}[/{n}.svg|png], no login ---

// publicShare finds a live share; anything else is the same plain 404, so the
// page tells a visitor nothing about links that were or weren't.
func (s *server) publicShare(w http.ResponseWriter, r *http.Request) (ShowcaseData, store.Share, bool) {
	notFound := func() {
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "This link doesn't exist or has been turned off.", http.StatusNotFound)
	}
	sd, ok := s.data.(ShowcaseData)
	token := r.PathValue("token")
	if !ok || len(token) < 32 || len(token) > 64 {
		notFound()
		return nil, store.Share{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if on, err := s.sharingOn(ctx, sd); err != nil || !on {
		notFound()
		return nil, store.Share{}, false
	}
	sh, err := sd.ShareByToken(ctx, token)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			s.log.Error("api: share page", "err", err)
		}
		notFound()
		return nil, store.Share{}, false
	}
	if sh.Expires != nil && !time.Now().Before(*sh.Expires) {
		notFound()
		return nil, store.Share{}, false
	}
	return sd, sh, true
}

func (s *server) sharePage(w http.ResponseWriter, r *http.Request) {
	sd, sh, ok := s.publicShare(w, r)
	if !ok {
		return
	}
	parts := make([]showcase.Part, 0, len(sh.Parts))
	for _, p := range sh.Parts {
		parts = append(parts, showcase.Part{Name: p.Name, Title: p.Title, SVG: p.SVG, Width: p.Width, Height: p.Height})
	}
	page := showcase.Page(sh.Title, parts, sh.Updated, "/share/"+sh.Token)
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", showcase.PageCSP())
	h.Set("Cache-Control", "no-store")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	_, _ = w.Write(page)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer cancel()
	if err := sd.ShareViewed(ctx, sh.ID, time.Now()); err != nil {
		s.log.Warn("api: share view", "err", err)
	}
}

func (s *server) shareFile(w http.ResponseWriter, r *http.Request) {
	sd, sh, ok := s.publicShare(w, r)
	if !ok {
		return
	}
	notFound := func() {
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		http.NotFound(w, r)
	}
	num, ext, _ := strings.Cut(r.PathValue("file"), ".")
	n, err := strconv.Atoi(num)
	if err != nil || n < 1 || n > len(sh.Parts) {
		notFound()
		return
	}
	p := sh.Parts[n-1]
	h := w.Header()
	h.Set("X-Robots-Tag", "noindex, nofollow")
	name := fmt.Sprintf(`attachment; filename="rackward-%s.%s"`, strings.ReplaceAll(p.Name, ":", "-"), ext)
	switch {
	case ext == "svg" && p.SVG != "":
		h.Set("Content-Disposition", name)
		serveSVG(w, p.SVG)
	case ext == "png" && p.Width > 0:
		ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
		defer cancel()
		b, err := sd.ShareImage(ctx, sh.ID, n-1)
		if err != nil {
			s.log.Error("api: share picture", "err", err)
			notFound()
			return
		}
		h.Set("Content-Disposition", name)
		h.Set("Content-Type", "image/png")
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		h.Set("Cache-Control", "no-store")
		_, _ = w.Write(b) //nolint:gosec // G705: a checked PNG (showcase.PNG), sent as image/png with nosniff
	default:
		notFound()
	}
}
