// Package media reads the apps of a media ("arr") stack and turns them into
// a pipeline: each app as a stage with its health, the edges between stages
// (taken from the apps' own configuration), and recent requests followed
// through every stage until they are playable (M6b, decision 0012).
//
// Like a collector, it never writes to the store: Fetch does the I/O (GET
// requests only), Parse is pure, Build combines the result with the previous
// state into the next state and its events. The Loop in loop.go runs it and
// hands the result to internal/store.
package media

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

// App is a configured app as Fetch/Parse see it. KeyID is a short hash of the
// configured API key: it lets Parse recognise a reference to this app inside
// another app's settings (Seerr stores its Sonarr/Radarr keys) without the
// key itself ever being kept or recorded.
type App struct {
	Name  string `json:"name" scrub:"name"` // often the app's host name
	Kind  string `json:"kind"`
	URL   string `json:"url"`
	KeyID string `json:"key_id,omitempty"`
	// A custom app's (decision 0134): what it runs on, and the app it sends requests to.
	RunsOn  string `json:"runs_on,omitempty" scrub:"name"`
	SendsTo string `json:"sends_to,omitempty" scrub:"name"`
}

// KeyID is the short hash used to match API keys across apps.
func KeyID(key string) string {
	if key == "" {
		return ""
	}
	h := sha256.Sum256([]byte("rackward-media-key:" + key))
	return "keyid:" + hex.EncodeToString(h[:8])
}

// Issue is a health message an app reports about itself (or Rackward about it).
type Issue struct {
	Level   string `json:"level"` // error | warning | info
	Source  string `json:"source,omitempty"`
	Message string `json:"message"`
}

// Stat is one key figure shown on a stage.
type Stat struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Bad   bool   `json:"bad,omitempty"`
}

// Ref is a reference from one app's configuration to another app.
type Ref struct {
	Role      string // download | indexer | app | proxy | server | library
	Host      string // lower-case host
	Port      int
	KeyID     string // Seerr → Sonarr/Radarr: the key it uses
	MachineID string // Seerr → Plex / Emby / Jellyfin: the server's own ID
	Detail    string // evidence text
}

// AppState is one app as read in one round.
type AppState struct {
	Name    string
	Kind    string
	URL     string
	Up      bool
	Error   string // why it is down
	Version string
	Issues  []Issue
	Stats   []Stat
	Refs    []Ref
	Roots   []string // root folders (arr) or library paths (FileFlows, Plex)
	// Torrents by state (qBittorrent), or downloads (SABnzbd).
	Torrents *store.MediaTorrents
	// Folders: where it keeps things.
	Folders store.MediaFolders
	// Scan: a media server's library scan; nil when it doesn't say.
	Scan *store.MediaScan
	// TakesRequests: people ask for titles in it: Seerr, HolyArrs, or a media server that does that itself (decision 0127).
	TakesRequests bool
	// RunsOn and SendsTo: a custom app's, as App has them.
	RunsOn  string
	SendsTo string
}

// Request is a media request from Seerr, from HolyArrs, or from a media server that takes them itself.
type Request struct {
	App        string // the app it was made in
	ID         int
	Type       string // movie | tv
	Title      string
	Year       int
	Status     int // Seerr request status: 1 pending, 2 approved, 3 declined, 4 failed, 5 completed
	MediaState int // Seerr media status, of the whole series: 1 unknown, 2 pending, 3 processing, 4 partially available, 5 available
	Created    time.Time
	Updated    time.Time
	ServerID   int // Seerr's Sonarr/Radarr server ID (Seerr numbers them from 0)
	HasServer  bool
	ItemID     int    // the movie/series ID in Sonarr/Radarr
	RatingKey  string // its Plex item
	ServerItem string // its Emby / Jellyfin item (mbItemID)
	TmdbID     int
	Is4K       bool

	// Own: the app it was made in plays it too (Tofa, decision 0127), and doesn't say which Sonarr / Radarr entry it
	// became. Those are asked for it instead: Arr is the one that has it, Unread one that couldn't say.
	Own    bool
	Arr    string
	Unread string
	TvdbID int
	// ArrHost and ArrPort: the Sonarr / Radarr it points at, if it does.
	ArrHost string
	ArrPort int
	// What the app says of it: it is there; it was handed on; it couldn't be, and when that is tried again.
	Ready  bool
	Sent   bool
	Failed string
	Retry  bool
	Next   time.Time

	// Said: the app follows its requests to the end and says where this one is (HolyArrs, decision 0153). Nothing is
	// worked out then. Client is the download client that has it. An ID below 0: a download nobody asked for.
	Said   *placed
	Client Ref
}

// there: Seerr has all that was asked for. A series with seasons nobody asked for stays "partially available";
// Seerr completes the request itself once its own seasons are in (issue 13).
func (r Request) there() bool {
	return r.MediaState == 5 || (r.Type == "tv" && r.Status == 5 && r.MediaState == 4)
}

// ArrItem is a movie (Radarr) or series (Sonarr).
type ArrItem struct {
	ID        int
	Title     string
	Year      int
	HasFile   bool
	Available bool   // released (Radarr); has aired episodes (Sonarr)
	File      string // path relative to its root folder (movie)
	Folder    string // item folder relative to its root folder
	Root      string
	Files     int // episodes with files (Sonarr)
	Wanted    int // aired, monitored episodes (Sonarr)
	Added     time.Time
	Slug      string    // its page in the app (decision 0087)
	Next      time.Time // when the next monitored episode airs (Sonarr)
	ToCome    bool      // a monitored season is announced, but none of it has aired (Sonarr)
}

// QueueItem is one download in Sonarr/Radarr's queue.
type QueueItem struct {
	ItemID     int // movieId / seriesId / albumId / bookId
	DownloadID string
	Status     string // queued | downloading | completed | paused | failed | warning …
	State      string // trackedDownloadState: downloading | importPending | importing | imported | failedPending | failed
	TrackState string // trackedDownloadStatus: ok | warning | error
	Size       float64
	Left       float64
	Added      time.Time
	Message    string
	Protocol   string // torrent | usenet
	// What the queue says it is (decision 0086), for a download no request covers.
	ID      int // the queue record
	Release string
	Title   string // the movie or series, when the app says
	Year    int
	Season  int // 0 for a movie
	Episode int
	Slug    string // the movie's, series', album's or book's page in the app
	By      string // whose album (Lidarr) or book (Chaptarr) it is
}

// Torrent is one download in a download client: a torrent in qBittorrent, a
// Usenet job in SABnzbd.
type Torrent struct {
	App      string
	Hash     string // as Sonarr / Radarr's queue names it, in lower case
	State    string
	Progress float64
	Speed    int64
	ETA      int64
	Path     string // where its files are, as the client names it
	// SABnzbd: what it is doing with it, and whether that keeps it from going on.
	Detail string
	Held   bool
}

// FFFile is one file FileFlows hasn't finished with (waiting, processing, failed).
type FFFile struct {
	App     string
	Rel     string // path relative to its library
	Library string // library path
	Status  int    // 0 waiting, 2 processing, 4 failed
	Since   time.Time
}

// PlexItem is a library item of a media server (Plex, Emby or Jellyfin),
// looked up by the ID Seerr has for it.
type PlexItem struct {
	App      string
	Key      string
	Type     string
	Playable bool
	Files    []string
	Episodes int
}

// Snapshot is everything one round read.
type Snapshot struct {
	At        time.Time
	Apps      []*AppState
	Requests  []Request
	Items     map[string]map[int]ArrItem // arr app → item ID → item
	Queue     map[string][]QueueItem     // arr app → queue
	Torrents  map[string]Torrent         // lower-case hash → torrent
	FFFiles   []FFFile
	PlexItems map[string]PlexItem // Request.itemKey → item
	// Libraries are what apps hold, for the apps whose library was read this
	// round (decision 0046).
	Libraries []store.MediaLibrary

	p *parsed // reference-resolution tables
}

// itemKey is the request's item in Snapshot.PlexItems, "" when Seerr has none yet.
func (r Request) itemKey() string {
	if r.ServerItem != "" {
		return mbKey(r.ServerItem)
	}
	return r.RatingKey
}

// app returns the named app state.
func (s *Snapshot) app(name string) *AppState {
	for _, a := range s.Apps {
		if a.Name == name {
			return a
		}
	}
	return nil
}

// Kind names media recordings for the fixture scrubber (tools/scrub -kind media).
const Kind = "media"
