package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/media"
	"github.com/Bestbow35/rackward/internal/store"
)

// MediaData is the slice of the store the media endpoint reads (M6b).
type MediaData interface {
	LoadMedia(ctx context.Context) (*store.MediaState, error)
}

// MediaAppDTO is one stage of the pipeline.
type MediaAppDTO struct {
	Name      string             `json:"name"`
	Kind      string             `json:"kind"`
	Role      string             `json:"role"` // requests | manage | indexers | proxy | download | process | library | asks
	URL       string             `json:"url"`
	Version   string             `json:"version,omitempty"`
	Status    string             `json:"status"`
	Health    string             `json:"health"`
	Error     string             `json:"error,omitempty"`
	Since     *time.Time         `json:"since,omitempty"`
	CheckedAt *time.Time         `json:"checked_at,omitempty"`
	DeviceID  string             `json:"device_id,omitempty"`
	ServiceID int64              `json:"service_id,omitempty"`
	Issues    []store.MediaIssue `json:"issues"`
	Stats     []store.MediaStat  `json:"stats"`
	Requests  int                `json:"requests"` // requests at this stage now (not done)
	Stuck     int                `json:"stuck"`
	// NAS: for a download client, the downloads as the NAS counts them
	// (decision 0046). Absent when no NAS sizes are read.
	NAS *MediaAppNAS `json:"nas,omitempty"`
	// Scan: a media server's library scan (decision 0090).
	Scan *store.MediaScan `json:"scan,omitempty"`
	// Music: a media server with a music library (decision 0098).
	Music bool `json:"music,omitempty"`
	// NoRoot: Radarr, Sonarr, Lidarr or Chaptarr answers and has no library folder yet.
	NoRoot bool `json:"no_root,omitempty"`
	// TakesRequests: people ask for titles in it (decision 0127).
	TakesRequests bool `json:"takes_requests,omitempty"`
	// Unchecked: a custom app of which nothing says whether it is up; its status says "up" (decision 0134).
	Unchecked bool `json:"unchecked,omitempty"`
	// Icon and IconDark: a custom app's own icon (decision 0138); the others wear their Home card's.
	Icon     string `json:"icon,omitempty"`
	IconDark string `json:"icon_dark,omitempty"`
}

// MediaAppNAS is the downloads storage: Areas make up Used; Within hold the
// downloads without giving them a size of their own. Both empty: not found.
type MediaAppNAS struct {
	Areas     []string `json:"areas"`
	Within    []string `json:"within"`
	Used      int64    `json:"used"`
	Snapshots int64    `json:"snapshots"`
}

// MediaEdgeDTO is a link between stages.
type MediaEdgeDTO struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Role   string `json:"role"`
	Detail string `json:"detail"`
}

// MediaRequestDTO is one request and where it is.
type MediaRequestDTO struct {
	Key          string     `json:"key"`
	App          string     `json:"app"`
	ID           int        `json:"id"`
	Type         string     `json:"type"`
	Title        string     `json:"title"`
	Year         int        `json:"year,omitempty"`
	Stage        string     `json:"stage"`
	StageApp     string     `json:"stage_app,omitempty"`
	Since        *time.Time `json:"since,omitempty"`
	Stuck        bool       `json:"stuck,omitempty"`
	Blocked      string     `json:"blocked,omitempty"`
	Reason       string     `json:"reason,omitempty"`
	Progress     *float64   `json:"progress,omitempty"`
	Detail       string     `json:"detail,omitempty"`
	Path         string     `json:"path,omitempty"`          // where its file is in the library (decision 0086)
	DownloadPath string     `json:"download_path,omitempty"` // where the download client has it
	// Manager: the Sonarr / Radarr app that handles it, and its page there (decision 0087).
	Manager     string `json:"manager,omitempty"`
	ManagerPath string `json:"manager_path,omitempty"`
	// Held: the app says something holds it up (Detail), though not for long enough to be stuck.
	Held bool `json:"held,omitempty"`
	// Waits: someone has to add it by hand (Detail says why, decision 0127).
	Waits bool `json:"waits,omitempty"`
	// Monitored: no request behind it, the Sonarr / Radarr app (or HolyArrs) found it itself and App is that app.
	Monitored   bool              `json:"monitored,omitempty"`
	RequestedAt *time.Time        `json:"requested_at,omitempty"`
	AvailableAt *time.Time        `json:"available_at,omitempty"`
	Steps       []store.MediaStep `json:"steps"`
}

// MediaDTO is GET /api/media.
type MediaDTO struct {
	At       *time.Time        `json:"at,omitempty"`
	Every    int               `json:"every_s,omitempty"` // seconds between reads while nobody looks
	Apps     []MediaAppDTO     `json:"apps"`
	Edges    []MediaEdgeDTO    `json:"edges"`
	Requests []MediaRequestDTO `json:"requests"`
	Stages   []string          `json:"stages"` // request stages, in order
}

var mediaRoles = map[string]string{"seerr": "requests", "sonarr": "manage", "radarr": "manage", "prowlarr": "indexers",
	"flaresolverr": "proxy", "qbittorrent": "download", "sabnzbd": "download", "bazarr": "subtitles", "fileflows": "process",
	"lidarr": "manage", "navidrome": "library", "chaptarr": "manage", "audiobookshelf": "library",
	"plex": "library", "emby": "library", "jellyfin": "library", "tofa": "library", "holyarrs": "manage", "custom": "asks"}

// mediaStages mirrors media.Stages (no import: the API only reads the store).
var mediaStages = []string{"pending", "declined", "sending", "unreleased", "searching", "downloading", "importing",
	"processing", "adding", "available"}

func (s *server) media(w http.ResponseWriter, r *http.Request) {
	md, ok := s.data.(MediaData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "no media store")
		return
	}
	every := 0
	if s.mediaSet != nil {
		every = int(s.mediaSet.Interval().Seconds())
		if r.URL.Query().Get("watch") == "1" { // the page is on someone's screen (decision 0121)
			s.mediaSet.Watched()
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	st, err := md.LoadMedia(ctx)
	if err != nil {
		s.log.Error("api: media", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the media pipeline")
		return
	}
	figures, downloads := s.mediaFigures(ctx, st.Apps)
	own := s.mediaIcons(ctx)
	out := MediaDTO{At: optTime(st.At), Every: every, Apps: []MediaAppDTO{}, Edges: []MediaEdgeDTO{}, Requests: []MediaRequestDTO{},
		Stages: mediaStages}
	at := map[string]*MediaAppDTO{}
	for _, a := range st.Apps {
		out.Apps = append(out.Apps, MediaAppDTO{Name: a.Name, Kind: a.Kind, Role: mediaRoles[a.Kind], URL: a.URL,
			Version: a.Version, Status: a.Status, Health: a.Health, Error: a.Error, Since: optTime(a.Since),
			CheckedAt: optTime(a.CheckedAt), DeviceID: a.DeviceID, ServiceID: a.ServiceID, Issues: nonNil(a.Issues),
			Stats: nonNil(append(figures[a.Name], a.Stats...)), Scan: a.Scan,
			Music:  a.Folders != nil && len(a.Folders.Music) > 0,
			NoRoot: (media.IsManager(a.Kind) || a.Kind == "holyarrs") && a.Status == "up" && (a.Folders == nil || len(a.Folders.Roots) == 0), TakesRequests: a.TakesRequests, Unchecked: a.Unchecked,
			Icon: own[a.Name][0], IconDark: own[a.Name][1]})
		// SABnzbd says where it saves; when that is its own machine, the NAS isn't it.
		if media.IsDownloader(a.Kind) && (a.Kind != "sabnzbd" || a.Folders != nil && len(a.Folders.SavePaths) > 0) {
			out.Apps[len(out.Apps)-1].NAS = downloads
		}
	}
	for i := range out.Apps {
		at[out.Apps[i].Name] = &out.Apps[i]
	}
	for _, e := range st.Edges {
		out.Edges = append(out.Edges, MediaEdgeDTO{From: e.From, To: e.To, Role: e.Role, Detail: e.Detail})
	}
	for _, x := range st.Requests {
		d := MediaRequestDTO{Key: x.Key(), App: x.App, ID: x.ID, Type: x.Type, Title: x.Title, Year: x.Year, Stage: x.Stage,
			StageApp: x.StageApp, Since: optTime(x.Since), Stuck: x.Stuck, Blocked: x.Blocked, Reason: x.Reason,
			Detail: x.Detail, Path: x.Path, DownloadPath: x.DownloadPath, Manager: x.Manager,
			ManagerPath: x.ManagerPath, Held: x.Held, Waits: x.Waits, RequestedAt: optTime(x.RequestedAt), AvailableAt: optTime(x.AvailableAt),
			Steps: nonNil(x.Steps)}
		if x.Progress >= 0 {
			p := x.Progress
			d.Progress = &p
		}
		if a := at[x.App]; a != nil && (media.IsManager(a.Kind) || x.ID < 0) {
			d.Monitored = true
		}
		out.Requests = append(out.Requests, d)
		if a := at[x.StageApp]; a != nil && x.Stage != "available" && x.Stage != "declined" {
			a.Requests++
			if x.Stuck {
				a.Stuck++
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// MediaSetup is the media app catalog (decision 0014): list, add, edit,
// remove, test, suggest. Keys go in, never out.
type MediaSetup interface {
	List(ctx context.Context) ([]media.AppInfo, error)
	Add(ctx context.Context, in media.AppInput) error
	Update(ctx context.Context, name string, in media.AppInput) error
	Remove(ctx context.Context, name string) error
	// SetIcon and Icon: the image uploaded for a custom app (decision 0138).
	SetIcon(ctx context.Context, name string, data []byte, typ, hash string) error
	Icon(ctx context.Context, name string) (data []byte, typ string, err error)
	Test(ctx context.Context, in media.AppInput) media.TestResult
	Suggest(ctx context.Context) ([]media.Suggestion, error)
	LookAgain(ctx context.Context) ([]media.Suggestion, error)
	HideSuggestion(ctx context.Context, url string, hide bool) error
	// Refresh has every app read again now, libraries included.
	Refresh()
	// Watched says that someone looks at the page; Interval is the time between reads while nobody does.
	Watched()
	Interval() time.Duration
}

func (s *server) mediaSetup(w http.ResponseWriter) (MediaSetup, bool) {
	if s.mediaSet == nil {
		writeError(w, http.StatusServiceUnavailable, "media setup isn't available")
		return nil, false
	}
	return s.mediaSet, true
}

// mediaApps is GET /api/media/apps.
func (s *server) mediaApps(w http.ResponseWriter, r *http.Request) {
	m, ok := s.mediaSetup(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	list, err := m.List(ctx)
	if err != nil {
		s.log.Error("api: media apps", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the media apps")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": nonNil(list), "kinds": config.MediaKinds})
}

func decodeAppInput(w http.ResponseWriter, r *http.Request) (media.AppInput, bool) {
	var in media.AppInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return in, false
	}
	return in, true
}

// setupError maps catalog errors to HTTP answers.
func (s *server) setupError(w http.ResponseWriter, err error) {
	var inv *media.ErrInvalid
	switch {
	case errors.As(err, &inv):
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": inv.Error(), "problems": inv.Problems})
	case errors.Is(err, media.ErrFromConfig):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrExists):
		writeError(w, http.StatusConflict, "an app with that name exists")
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such app")
	case errors.Is(err, media.ErrNoBox):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	default:
		s.log.Error("api: media setup", "err", err)
		writeError(w, http.StatusInternalServerError, "could not save")
	}
}

// addMediaApp is POST /api/media/apps.
func (s *server) addMediaApp(w http.ResponseWriter, r *http.Request) {
	m, ok := s.mediaSetup(w)
	if !ok {
		return
	}
	in, ok := decodeAppInput(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := m.Add(ctx, in); err != nil {
		s.setupError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"added": in.Name})
}

// putMediaApp is PUT /api/media/apps/{name}: URL, insecure, enabled, and a
// new key if api_key is given (omitted = keep the stored one).
func (s *server) putMediaApp(w http.ResponseWriter, r *http.Request) {
	m, ok := s.mediaSetup(w)
	if !ok {
		return
	}
	in, ok := decodeAppInput(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := m.Update(ctx, r.PathValue("name"), in); err != nil {
		s.setupError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": r.PathValue("name")})
}

// mediaIcons are the addresses of the custom apps' own icons by app: the one for light backgrounds, and the one for dark.
func (s *server) mediaIcons(ctx context.Context) map[string][2]string {
	if s.mediaSet == nil {
		return nil
	}
	list, err := s.mediaSet.List(ctx)
	if err != nil {
		s.log.Error("api: media icons", "err", err)
		return nil
	}
	out := map[string][2]string{}
	for _, a := range list {
		if a.IconHash != "" {
			out[a.Name] = [2]string{"/api/media/apps/" + url.PathEscape(a.Name) + "/icon?v=" + a.IconHash}
		} else if light, dark := bundledURLs(a.Icon); light != "" {
			out[a.Name] = [2]string{light, dark}
		}
	}
	return out
}

// mediaAppIcon is GET /api/media/apps/{name}/icon: the uploaded image, sandboxed.
func (s *server) mediaAppIcon(w http.ResponseWriter, r *http.Request) {
	m, ok := s.mediaSetup(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	data, typ, err := m.Icon(ctx, r.PathValue("name"))
	if err != nil {
		writeError(w, http.StatusNotFound, "no icon")
		return
	}
	writeIcon(w, data, typ, "private, max-age=86400")
}

// putMediaAppIcon is PUT /api/media/apps/{name}/icon: the image itself as the body.
func (s *server) putMediaAppIcon(w http.ResponseWriter, r *http.Request) {
	m, ok := s.mediaSetup(w)
	if !ok {
		return
	}
	data, typ, hash, ok := readIcon(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := m.SetIcon(ctx, r.PathValue("name"), data, typ, hash); err != nil {
		s.setupError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteMediaApp is DELETE /api/media/apps/{name}.
func (s *server) deleteMediaApp(w http.ResponseWriter, r *http.Request) {
	m, ok := s.mediaSetup(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := m.Remove(ctx, r.PathValue("name")); err != nil {
		s.setupError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": r.PathValue("name")})
}

// mediaTestLock: one connection test at a time.
var mediaTestLock sync.Mutex

// testMediaApp is POST /api/media/test: read the app once (GET only).
func (s *server) testMediaApp(w http.ResponseWriter, r *http.Request) {
	m, ok := s.mediaSetup(w)
	if !ok {
		return
	}
	in, ok := decodeAppInput(w, r)
	if !ok {
		return
	}
	if !mediaTestLock.TryLock() {
		writeError(w, http.StatusTooManyRequests, "a test is already running")
		return
	}
	defer mediaTestLock.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, m.Test(ctx, in))
}

// mediaSuggestions is GET /api/media/suggestions; ?again=1 scans the guests' ports first.
func (s *server) mediaSuggestions(w http.ResponseWriter, r *http.Request) {
	m, ok := s.mediaSetup(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	find := m.Suggest
	if r.URL.Query().Get("again") == "1" {
		find = m.LookAgain
	}
	list, err := find(ctx)
	if err != nil {
		s.log.Error("api: media suggestions", "err", err)
		writeError(w, http.StatusInternalServerError, "could not look for media apps")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"suggestions": nonNil(list)})
}

// hideMediaSuggestion is PUT /api/media/suggestions/hidden {"url": "http://…", "hidden": true}: a found app that is set up
// already, or not wanted, isn't offered any more. false offers it again.
func (s *server) hideMediaSuggestion(w http.ResponseWriter, r *http.Request) {
	m, ok := s.mediaSetup(w)
	if !ok {
		return
	}
	var body struct {
		URL    string `json:"url"`
		Hidden bool   `json:"hidden"`
	}
	if !decodeStrict(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second) // it waits for a search that is under way
	defer cancel()
	switch err := m.HideSuggestion(ctx, body.URL, body.Hidden); {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "this app isn't in the list any more")
	case err != nil:
		s.log.Error("api: hide a media suggestion", "err", err)
		writeError(w, http.StatusInternalServerError, "could not save it")
	default:
		writeJSON(w, http.StatusOK, map[string]any{"url": body.URL, "hidden": body.Hidden})
	}
}
