package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// Media stack state (M6b, decision 0012). Written only by the media loop
// (SaveMedia), one transaction per round.

// MediaIssue is a health message of a media app.
type MediaIssue struct {
	Level   string `json:"level"`
	Source  string `json:"source,omitempty"`
	Message string `json:"message"`
}

// MediaStat is one figure shown on a stage.
type MediaStat struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Bad   bool   `json:"bad,omitempty"`
}

// MediaApp is one app (a pipeline stage) with its last reading.
type MediaApp struct {
	Name      string
	Kind      string
	URL       string
	Version   string
	Status    string // up | down
	Health    string // ok | degraded | down
	Error     string
	Fails     int // consecutive rounds it didn't answer
	Since     time.Time
	CheckedAt time.Time
	DeviceID  string // the device its address belongs to
	ServiceID int64  // the checked service on that device and port
	// Aliases: other addresses apps reach it at (a router's port forward…),
	// learnt from their settings; AliasServices: checked services at those.
	Aliases       []string
	AliasServices []int64
	Issues        []MediaIssue
	Stats         []MediaStat
	// Torrents: a download client's torrents (SABnzbd: its queue) by state, nil for other apps.
	Torrents *MediaTorrents
	// Folders: where it keeps things, as last read.
	Folders *MediaFolders
	// Scan: a media server's library scan (nil for other apps, and when it doesn't say).
	Scan *MediaScan
	// TakesRequests: people ask for titles in it (Seerr, HolyArrs, or Tofa with requests on; decision 0127).
	TakesRequests bool
	// Unchecked: a custom app of which nothing says whether it is up (decision 0134). Its Status is then "up", so that it
	// counts as no problem anywhere; nobody may call it running.
	Unchecked bool
}

// MediaScan is a media server's library scan (decision 0090): running, or how
// the last one ended.
type MediaScan struct {
	Running bool `json:"running"`
	// Percent: how far it is, as the server says; nil when it doesn't.
	Percent *int `json:"percent,omitempty"`
	// EndedAt and Result are of the last scan that ended: ok | failed | cancelled.
	EndedAt *time.Time `json:"ended_at,omitempty"`
	Result  string     `json:"result,omitempty"`
}

// MediaFolders is where an app keeps things (decision 0046): how the NAS
// storage behind it is found.
type MediaFolders struct {
	Roots     []string       `json:"roots,omitempty"`      // Sonarr / Radarr / Lidarr / Chaptarr root folders
	Disks     []MediaDisk    `json:"disks,omitempty"`      // the filesystems Sonarr / Radarr see
	SavePaths []string       `json:"save_paths,omitempty"` // where the download client saves
	Sections  []MediaSection `json:"sections,omitempty"`   // the libraries of a media server or Audiobookshelf
	Music     []string       `json:"music,omitempty"`      // the folders of a media server's music libraries
}

// MediaTorrents counts a download client's torrents (decision 0046). Each is
// in exactly one of the states; Completed counts those fully downloaded,
// whatever their state.
type MediaTorrents struct {
	Total       int `json:"total"`
	Downloading int `json:"downloading"` // data coming in
	Stalled     int `json:"stalled"`     // wants data, nobody is sending
	Metadata    int `json:"metadata"`    // still fetching what the torrent holds
	Seeding     int `json:"seeding"`
	Queued      int `json:"queued"`
	Stopped     int `json:"stopped"`
	Checking    int `json:"checking"` // checking, allocating, moving
	Errored     int `json:"errored"`  // errors, missing files
	Other       int `json:"other"`
	Completed   int `json:"completed"`
	// Size is what the torrents will take when complete; Done what is
	// downloaded; CompletedSize what the complete ones take.
	Size          int64 `json:"size"`
	Done          int64 `json:"done"`
	CompletedSize int64 `json:"completed_size"`
}

// MediaDisk is a filesystem as Sonarr / Radarr sees it.
type MediaDisk struct {
	Path  string `json:"path"`
	Free  int64  `json:"free"`
	Total int64  `json:"total"`
}

// MediaSection is a library of a media server, or of Audiobookshelf.
type MediaSection struct {
	Key   string   `json:"key"`
	Title string   `json:"title"`
	Type  string   `json:"type"` // movie | show | book | podcast
	Roots []string `json:"roots,omitempty"`
	// Audiobookshelf says with each library how much is in it (decision 0100); Tofa its size (0126).
	Items int   `json:"items,omitempty"`
	Size  int64 `json:"size,omitempty"`
}

// MediaItem is a movie or a series as one app holds it.
type MediaItem struct {
	Section string   `json:"section,omitempty"` // Plex: the library's key
	Type    string   `json:"type"`              // movie | show | artist | author
	Title   string   `json:"title"`
	Year    int      `json:"year,omitempty"`
	IDs     []string `json:"ids,omitempty"` // "tmdb:603", "tvdb:81189", "imdb:tt0133093"
	// Paths are a movie's files, or a series' folders, relative to the root
	// folder or library they are in (Root).
	Paths []string `json:"paths,omitempty"`
	Root  string   `json:"root,omitempty"`
	Size  int64    `json:"size,omitempty"`
	// Files: a movie's files (0 = not downloaded; Plex may hold several
	// versions), a series' episodes or an artist's tracks with a file.
	Files    int  `json:"files"`
	Episodes int  `json:"episodes,omitempty"` // Sonarr: episodes aired and monitored; Lidarr: tracks; Chaptarr: books
	Monitor  bool `json:"monitored,omitempty"`
	Released bool `json:"released,omitempty"`
}

// MediaLibrary is everything one app holds (decision 0046): Radarr's movies,
// Sonarr's series, Plex's libraries. ReadAt is the last successful read (zero:
// never); Error and TriedAt describe the last attempt when it failed.
type MediaLibrary struct {
	App      string         `json:"app"`
	Kind     string         `json:"kind"`
	ReadAt   time.Time      `json:"read_at,omitzero"`
	Sections []MediaSection `json:"sections,omitempty"`
	Items    []MediaItem    `json:"items,omitempty"`
	Error    string         `json:"-"`
	TriedAt  time.Time      `json:"-"`
}

// MediaEdge is a link between two stages, from the apps' own configuration
// (or from files seen by both).
type MediaEdge struct {
	From     string
	To       string
	Role     string
	Detail   string
	LastSeen time.Time
}

// MediaStep is one stage a request went through.
type MediaStep struct {
	Stage string    `json:"stage"`
	App   string    `json:"app,omitempty"`
	At    time.Time `json:"at"`
}

// MediaRequest is a request followed through the pipeline.
type MediaRequest struct {
	App          string // the app it was made in, or the *arr that found it by itself
	ID           int
	Type         string // movie | tv
	Title        string
	Year         int
	Stage        string
	StageApp     string
	Since        time.Time // in this stage since
	Stuck        bool
	Blocked      string // the down app holding it up
	Reason       string
	Progress     float64 // 0..1 while downloading, -1 otherwise
	Detail       string
	Path         string // where its file is in the library, once the app has it (decision 0086)
	DownloadPath string // where the download client has it while it downloads or waits to be moved
	// Manager is the Sonarr / Radarr app that handles it and ManagerPath its page there (decision 0087).
	Manager     string
	ManagerPath string
	// Held: the app says something holds it up, whether or not it has lasted long enough to be stuck.
	Held bool
	// Waits: someone has to add it by hand (decision 0127). Never stuck on time.
	Waits       bool
	RequestedAt time.Time
	AvailableAt time.Time
	Steps       []MediaStep
	UpdatedAt   time.Time
}

// Key is the request's stable key.
func (r MediaRequest) Key() string { return fmt.Sprintf("%s/%d", r.App, r.ID) }

// MediaState is the whole media pipeline.
type MediaState struct {
	At       time.Time
	Apps     []MediaApp
	Edges    []MediaEdge
	Requests []MediaRequest
	// Libraries are the ones read this round, for SaveMedia; LoadMedia leaves
	// them out (LoadMediaLibraries reads them).
	Libraries []MediaLibrary
}

// LoadMedia reads the stored pipeline.
func (s *Store) LoadMedia(ctx context.Context) (*MediaState, error) {
	st := &MediaState{}
	err := s.each(ctx, "media apps", `SELECT name, kind, url, version, status, health, error, fails, since, checked_at,
		COALESCE(device_id,''), COALESCE(service_id,0), aliases, alias_services, issues, stats, torrents, folders, scan, takes_requests, unchecked
		FROM media_app ORDER BY name`,
		func(rows *sql.Rows) error {
			var a MediaApp
			var since, checked, aliases, aliasSvcs, issues, stats, torrents, folders, scan string
			var takes, unchecked int
			if err := rows.Scan(&a.Name, &a.Kind, &a.URL, &a.Version, &a.Status, &a.Health, &a.Error, &a.Fails, &since, &checked,
				&a.DeviceID, &a.ServiceID, &aliases, &aliasSvcs, &issues, &stats, &torrents, &folders, &scan, &takes, &unchecked); err != nil {
				return err
			}
			a.TakesRequests, a.Unchecked = takes == 1, unchecked == 1
			_ = json.Unmarshal([]byte(aliases), &a.Aliases)
			_ = json.Unmarshal([]byte(aliasSvcs), &a.AliasServices)
			a.Since, a.CheckedAt = parseOptTS(since), parseOptTS(checked)
			_ = json.Unmarshal([]byte(issues), &a.Issues)
			_ = json.Unmarshal([]byte(stats), &a.Stats)
			if torrents != "" {
				_ = json.Unmarshal([]byte(torrents), &a.Torrents)
			}
			if folders != "" {
				_ = json.Unmarshal([]byte(folders), &a.Folders)
			}
			if scan != "" {
				_ = json.Unmarshal([]byte(scan), &a.Scan)
			}
			if a.CheckedAt.After(st.At) {
				st.At = a.CheckedAt
			}
			st.Apps = append(st.Apps, a)
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "media edges", `SELECT from_app, to_app, role, detail, last_seen FROM media_edge ORDER BY from_app, to_app, role`,
		func(rows *sql.Rows) error {
			var e MediaEdge
			var seen string
			if err := rows.Scan(&e.From, &e.To, &e.Role, &e.Detail, &seen); err != nil {
				return err
			}
			e.LastSeen = parseOptTS(seen)
			st.Edges = append(st.Edges, e)
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "media requests", `SELECT app, id, type, title, year, stage, stage_app, since, stuck, blocked, reason,
		progress, detail, path, download_path, manager, manager_path, held, waits, requested_at, available_at, steps, updated_at FROM media_request ORDER BY requested_at DESC, id DESC`,
		func(rows *sql.Rows) error {
			var r MediaRequest
			var since, req, avail, steps, upd string
			var stuck, held, waits int
			if err := rows.Scan(&r.App, &r.ID, &r.Type, &r.Title, &r.Year, &r.Stage, &r.StageApp, &since, &stuck, &r.Blocked,
				&r.Reason, &r.Progress, &r.Detail, &r.Path, &r.DownloadPath, &r.Manager, &r.ManagerPath, &held, &waits, &req, &avail, &steps, &upd); err != nil {
				return err
			}
			r.Since, r.RequestedAt, r.AvailableAt, r.UpdatedAt = parseOptTS(since), parseOptTS(req), parseOptTS(avail), parseOptTS(upd)
			r.Stuck, r.Held, r.Waits = stuck == 1, held == 1, waits == 1
			_ = json.Unmarshal([]byte(steps), &r.Steps)
			st.Requests = append(st.Requests, r)
			return nil
		})
	if err != nil {
		return nil, err
	}
	return st, nil
}

// SaveMedia writes a round in one transaction: the pipeline (replacing what
// was stored) and its events. Requests no longer in the state are removed.
func (s *Store) SaveMedia(ctx context.Context, st *MediaState, events []model.Event) ([]model.Event, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{`DELETE FROM media_app`, `DELETE FROM media_edge`, `DELETE FROM media_request`} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return nil, fmt.Errorf("store: media: %w", err)
		}
	}
	for _, a := range st.Apps {
		dev, svc := any(nil), any(nil)
		if a.DeviceID != "" {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM device WHERE id = ?`, a.DeviceID).Scan(&n); err == nil && n > 0 {
				dev = a.DeviceID
			}
		}
		if a.ServiceID != 0 {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM service WHERE id = ?`, a.ServiceID).Scan(&n); err == nil && n > 0 {
				svc = a.ServiceID
			}
		}
		torrents, folders, scan := "", "", ""
		if a.Torrents != nil {
			torrents = js(a.Torrents)
		}
		if a.Folders != nil {
			folders = js(a.Folders)
		}
		if a.Scan != nil {
			scan = js(a.Scan)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO media_app (name, kind, url, version, status, health, error, fails, since,
			checked_at, device_id, service_id, aliases, alias_services, issues, stats, torrents, folders, scan, takes_requests, unchecked)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			a.Name, a.Kind, a.URL, a.Version, a.Status, a.Health, a.Error, a.Fails, optTS(a.Since), optTS(a.CheckedAt),
			dev, svc, js(nonNilSlice(a.Aliases)), js(nonNilSlice(a.AliasServices)), js(nonNilSlice(a.Issues)),
			js(nonNilSlice(a.Stats)), torrents, folders, scan, b2i(a.TakesRequests), b2i(a.Unchecked)); err != nil {
			return nil, fmt.Errorf("store: media app %s: %w", a.Name, err)
		}
	}
	for _, e := range st.Edges {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO media_edge (from_app, to_app, role, detail, last_seen)
			VALUES (?, ?, ?, ?, ?)`, e.From, e.To, e.Role, e.Detail, optTS(e.LastSeen)); err != nil {
			return nil, fmt.Errorf("store: media edge: %w", err)
		}
	}
	for _, r := range st.Requests {
		if _, err := tx.ExecContext(ctx, `INSERT INTO media_request (app, id, type, title, year, stage, stage_app, since, stuck,
			blocked, reason, progress, detail, path, download_path, manager, manager_path, held, waits, requested_at, available_at, steps, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.App, r.ID, r.Type, r.Title, r.Year, r.Stage, r.StageApp, optTS(r.Since), b2i(r.Stuck), r.Blocked, r.Reason,
			r.Progress, r.Detail, r.Path, r.DownloadPath, r.Manager, r.ManagerPath, b2i(r.Held), b2i(r.Waits), optTS(r.RequestedAt), optTS(r.AvailableAt), js(nonNilSlice(r.Steps)), optTS(r.UpdatedAt)); err != nil {
			return nil, fmt.Errorf("store: media request %s: %w", r.Key(), err)
		}
	}
	if err := saveLibraries(ctx, tx, st); err != nil {
		return nil, err
	}
	saved, err := insertEvents(ctx, tx, events)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: commit: %w", err)
	}
	return saved, nil
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// saveLibraries drops the libraries of apps that are gone and writes the ones
// read this round. A failed read keeps the last good one and records why.
func saveLibraries(ctx context.Context, tx *sql.Tx, st *MediaState) error {
	// The apps of this round are already written: the others are gone.
	if _, err := tx.ExecContext(ctx, `DELETE FROM media_library WHERE app NOT IN (SELECT name FROM media_app)`); err != nil {
		return fmt.Errorf("store: media libraries: %w", err)
	}
	keep := map[string]bool{}
	for _, a := range st.Apps {
		keep[a.Name] = true
	}
	for _, l := range st.Libraries {
		if !keep[l.App] {
			continue
		}
		var err error
		if l.Error != "" {
			_, err = tx.ExecContext(ctx, `INSERT INTO media_library (app, error, tried_at) VALUES (?, ?, ?)
				ON CONFLICT (app) DO UPDATE SET error = excluded.error, tried_at = excluded.tried_at`,
				l.App, l.Error, optTS(l.TriedAt))
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO media_library (app, data, error, tried_at) VALUES (?, ?, '', ?)
				ON CONFLICT (app) DO UPDATE SET data = excluded.data, error = '', tried_at = excluded.tried_at`,
				l.App, js(l), optTS(l.TriedAt))
		}
		if err != nil {
			return fmt.Errorf("store: media library %s: %w", l.App, err)
		}
	}
	return nil
}

// LoadMediaLibraries reads what each media app holds (decision 0046).
func (s *Store) LoadMediaLibraries(ctx context.Context) ([]MediaLibrary, error) {
	var out []MediaLibrary
	err := s.each(ctx, "media libraries", `SELECT app, data, error, tried_at FROM media_library ORDER BY app`,
		func(rows *sql.Rows) error {
			var app, data, errText, tried string
			if err := rows.Scan(&app, &data, &errText, &tried); err != nil {
				return err
			}
			var l MediaLibrary
			if err := json.Unmarshal([]byte(data), &l); err != nil {
				return err
			}
			l.App, l.Error, l.TriedAt = app, errText, parseOptTS(tried)
			out = append(out, l)
			return nil
		})
	return out, err
}

// MediaSettings are the Media page's choices (decision 0046), kept as one
// UI setting.
type MediaSettings struct {
	// LibraryOff stops reading what the apps hold; LibraryMinutes is how often
	// it is read otherwise.
	LibraryOff     bool `json:"library_off"`
	LibraryMinutes int  `json:"library_minutes"`
	// SkipSections are Plex libraries left out of the comparison ("<app>/<key>").
	SkipSections []string `json:"skip_sections"`
	// Storage names the NAS areas (model.StorageArea keys) the user chose for
	// a category: "movies", "tv", "downloads". A category left out is found
	// automatically; an empty list means none.
	Storage map[string][]string `json:"storage"`
}

// DefaultLibraryMinutes is how often libraries are read unless set otherwise.
const DefaultLibraryMinutes = 15

const settingMedia = "media"

// MediaSettings returns the Media page's choices, with defaults filled in.
func (s *Store) MediaSettings(ctx context.Context) (MediaSettings, error) {
	var out MediaSettings
	v, err := s.UISetting(ctx, settingMedia)
	if err != nil {
		return out, err
	}
	if v != "" {
		if err := json.Unmarshal([]byte(v), &out); err != nil {
			return out, fmt.Errorf("store: media settings: %w", err)
		}
	}
	if out.LibraryMinutes <= 0 {
		out.LibraryMinutes = DefaultLibraryMinutes
	}
	out.SkipSections = nonNilSlice(out.SkipSections)
	if out.Storage == nil {
		out.Storage = map[string][]string{}
	}
	return out, nil
}

// SetMediaSettings stores the Media page's choices.
func (s *Store) SetMediaSettings(ctx context.Context, m MediaSettings) error {
	return s.SetUISetting(ctx, settingMedia, js(m))
}

// MediaSource is a media app added in the UI. SealedKey is the encrypted
// API key (internal/secret); the store never sees the plain key.
type MediaSource struct {
	Name      string
	Kind      string
	URL       string
	SealedKey string
	Insecure  bool
	Enabled   bool
	UpdatedAt time.Time
	// A custom app's (decision 0134): the device it runs on, and the app it sends requests to.
	RunsOn  string
	SendsTo string
	// Icon: a custom app's (decision 0138): a bundled icon's name, MediaIconUpload, or "". IconHash: the uploaded image's.
	Icon     string
	IconHash string
}

// MediaIconUpload is a custom app's Icon when its image was uploaded (media_icon).
const MediaIconUpload = "upload"

// MediaSources lists the UI-added media apps.
func (s *Store) MediaSources(ctx context.Context) ([]MediaSource, error) {
	var out []MediaSource
	err := s.each(ctx, "media sources", `SELECT name, kind, url, api_key, insecure, enabled, updated_at, runs_on, sends_to, icon,
		COALESCE((SELECT hash FROM media_icon WHERE app = media_source.name), '') FROM media_source ORDER BY name`, func(rows *sql.Rows) error {
		var m MediaSource
		var insecure, enabled int
		var upd string
		if err := rows.Scan(&m.Name, &m.Kind, &m.URL, &m.SealedKey, &insecure, &enabled, &upd, &m.RunsOn, &m.SendsTo, &m.Icon, &m.IconHash); err != nil {
			return err
		}
		m.Insecure, m.Enabled, m.UpdatedAt = insecure == 1, enabled == 1, parseOptTS(upd)
		out = append(out, m)
		return nil
	})
	return out, err
}

// ErrExists: a media app with that name already exists.
var ErrExists = errors.New("store: already exists")

// AddMediaSource stores a new UI-added app.
func (s *Store) AddMediaSource(ctx context.Context, m MediaSource) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO media_source (name, kind, url, api_key, insecure, enabled, runs_on, sends_to, icon)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, m.Name, m.Kind, m.URL, m.SealedKey, b2i(m.Insecure), b2i(m.Enabled), m.RunsOn, m.SendsTo, m.Icon)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrExists
	}
	return err
}

// UpdateMediaSource replaces a UI-added app's settings (and key, if SealedKey
// is set; "" keeps the stored one).
func (s *Store) UpdateMediaSource(ctx context.Context, m MediaSource, keepKey bool) error {
	q := `UPDATE media_source SET url = ?, insecure = ?, enabled = ?, runs_on = ?, sends_to = ?, icon = ?, api_key = ?,
		updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`
	args := []any{m.URL, b2i(m.Insecure), b2i(m.Enabled), m.RunsOn, m.SendsTo, m.Icon, m.SealedKey, m.Name}
	if keepKey {
		q = `UPDATE media_source SET url = ?, insecure = ?, enabled = ?, runs_on = ?, sends_to = ?, icon = ?,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`
		args = []any{m.URL, b2i(m.Insecure), b2i(m.Enabled), m.RunsOn, m.SendsTo, m.Icon, m.Name}
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if m.Icon == MediaIconUpload {
			return nil
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM media_icon WHERE app = ?`, m.Name)
		return err
	})
}

// SetMediaIcon stores the image uploaded for a UI-added custom app, which then wears it (decision 0138).
func (s *Store) SetMediaIcon(ctx context.Context, app string, data []byte, typ, hash string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE media_source SET icon = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			WHERE name = ? AND kind = 'custom'`, MediaIconUpload, app)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO media_icon (app, data, type, hash) VALUES (?, ?, ?, ?)
			ON CONFLICT (app) DO UPDATE SET data = excluded.data, type = excluded.type, hash = excluded.hash`, app, data, typ, hash)
		return err
	})
}

// MediaIcon returns the image uploaded for a custom app and its type; ErrNotFound when there is none.
func (s *Store) MediaIcon(ctx context.Context, app string) (data []byte, typ string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT data, type FROM media_icon WHERE app = ?`, app).Scan(&data, &typ)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return data, typ, err
}

// DeleteMediaSource removes a UI-added app.
func (s *Store) DeleteMediaSource(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM media_source WHERE name = ?`, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
