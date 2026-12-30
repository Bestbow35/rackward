package media

import (
	"encoding/json"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/fileflows"
)

// Wire types: only the fields Rackward reads. Every response is decoded into
// its wire type and re-encoded at fetch time, so secrets in the apps' settings
// (download-client passwords, indexer keys, Seerr's copies of the arr keys)
// never reach a recording. scrub tags mark identifying strings for fixtures.

// --- shared: *arr "fields" lists, filtered to the addressing fields ---

// arrField is one entry of an *arr "fields" list.
type arrField struct {
	Name  string          `json:"name"`
	Value json.RawMessage `json:"value,omitempty"`
}

// keptFields are the only *arr settings fields read (addresses, not secrets).
var keptFields = []string{"host", "port", "useSsl", "urlBase", "baseUrl", "tvCategory", "movieCategory"}

// arrFields drops every field but the addressing ones while decoding.
type arrFields []arrField

func (f *arrFields) UnmarshalJSON(b []byte) error {
	var all []arrField
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	*f = (*f)[:0]
	for _, x := range all {
		if slices.Contains(keptFields, x.Name) {
			*f = append(*f, x)
		}
	}
	return nil
}

func (f arrFields) str(name string) string {
	for _, x := range f {
		if x.Name == name {
			var s string
			if json.Unmarshal(x.Value, &s) == nil {
				return s
			}
		}
	}
	return ""
}

func (f arrFields) num(name string) int {
	for _, x := range f {
		if x.Name == name {
			var n int
			if json.Unmarshal(x.Value, &n) == nil {
				return n
			}
		}
	}
	return 0
}

type arrStatus struct {
	Version string `json:"version"`
	AppName string `json:"appName"`
}

type arrHealth []struct {
	Source  string `json:"source"`
	Type    string `json:"type"`                  // ok | notice | warning | error
	Message string `json:"message" scrub:"label"` // can name titles
}

type arrConfigured []struct {
	Name           string `json:"name" scrub:"label"`
	Implementation string `json:"implementation"`
	Enable         bool   `json:"enable"`
	// Indexers have no "enable": one flag per kind of search.
	EnableRss               bool      `json:"enableRss,omitempty"`
	EnableAutomaticSearch   bool      `json:"enableAutomaticSearch,omitempty"`
	EnableInteractiveSearch bool      `json:"enableInteractiveSearch,omitempty"`
	Fields                  arrFields `json:"fields"`
}

type arrQueue struct {
	TotalRecords int `json:"totalRecords"`
	Records      []struct {
		ID    int    `json:"id"`
		Title string `json:"title,omitempty" scrub:"label"` // the release's name
		Movie *struct {
			Title     string `json:"title" scrub:"label"`
			Year      int    `json:"year"`
			TitleSlug string `json:"titleSlug,omitempty" scrub:"label"`
		} `json:"movie,omitempty"`
		Series *struct {
			Title     string `json:"title" scrub:"label"`
			Year      int    `json:"year"`
			TitleSlug string `json:"titleSlug,omitempty" scrub:"label"`
		} `json:"series,omitempty"`
		// Lidarr: one record per album (decision 0098).
		Artist *struct {
			Name string `json:"artistName" scrub:"label"`
		} `json:"artist,omitempty"`
		Album *struct {
			Title       string `json:"title" scrub:"label"`
			ReleaseDate string `json:"releaseDate,omitempty"`
			ForeignID   string `json:"foreignAlbumId,omitempty" scrub:"guid"` // its page in Lidarr: /album/<id>
		} `json:"album,omitempty"`
		AlbumID int `json:"albumId,omitempty"`
		// Chaptarr: one record per book (decision 0100).
		Author *struct {
			Name string `json:"authorName" scrub:"label"`
		} `json:"author,omitempty"`
		Book *struct {
			Title       string `json:"title" scrub:"label"`
			ReleaseDate string `json:"releaseDate,omitempty"`
		} `json:"book,omitempty"`
		BookID  int `json:"bookId,omitempty"` // its page in Chaptarr: /book/<id>
		Episode *struct {
			SeasonNumber  int `json:"seasonNumber"`
			EpisodeNumber int `json:"episodeNumber"`
		} `json:"episode,omitempty"`
		MovieID               int       `json:"movieId,omitempty"`
		SeriesID              int       `json:"seriesId,omitempty"`
		DownloadID            string    `json:"downloadId" scrub:"serial"`
		Protocol              string    `json:"protocol,omitempty"` // torrent | usenet
		Status                string    `json:"status"`
		TrackedDownloadState  string    `json:"trackedDownloadState"`
		TrackedDownloadStatus string    `json:"trackedDownloadStatus"`
		Size                  float64   `json:"size"`
		Sizeleft              float64   `json:"sizeleft"`
		Added                 time.Time `json:"added"`
		ErrorMessage          string    `json:"errorMessage,omitempty" scrub:"label"`
		// Why it isn't imported, in the app's own words (decision 0087).
		StatusMessages []struct {
			Messages []string `json:"messages" scrub:"label"`
		} `json:"statusMessages,omitempty"`
	} `json:"records"`
}

type arrDisk []struct {
	Path       string `json:"path" scrub:"root"`
	FreeSpace  int64  `json:"freeSpace"`
	TotalSpace int64  `json:"totalSpace"`
}

type arrRoots []struct {
	Path       string `json:"path" scrub:"root"`
	Accessible bool   `json:"accessible"`
}

type radarrMovie struct {
	ID             int       `json:"id"`
	Title          string    `json:"title" scrub:"label"`
	Year           int       `json:"year"`
	HasFile        bool      `json:"hasFile"`
	IsAvailable    bool      `json:"isAvailable"`
	Path           string    `json:"path" scrub:"path"`
	RootFolderPath string    `json:"rootFolderPath" scrub:"root"`
	Added          time.Time `json:"added"`
	TitleSlug      string    `json:"titleSlug,omitempty" scrub:"label"` // its page in Radarr: /movie/<slug>
	MovieFile      *struct {
		RelativePath string `json:"relativePath" scrub:"path"`
	} `json:"movieFile,omitempty"`
}

type radarrMovies []radarrMovie

type sonarrSeriesList []sonarrSeries

type sonarrSeries struct {
	ID             int       `json:"id"`
	Title          string    `json:"title" scrub:"label"`
	Year           int       `json:"year"`
	Path           string    `json:"path" scrub:"path"`
	RootFolderPath string    `json:"rootFolderPath" scrub:"root"`
	Added          time.Time `json:"added"`
	TitleSlug      string    `json:"titleSlug,omitempty" scrub:"label"` // its page in Sonarr: /series/<slug>
	// NextAiring is when the next monitored episode airs (issue 39); nil = none is dated.
	NextAiring *time.Time `json:"nextAiring,omitempty"`
	// Seasons tell an announced one, without any air date yet, from one that is over (issue 95).
	Seasons    []arrSeason `json:"seasons,omitempty"`
	Statistics struct {
		EpisodeFileCount int `json:"episodeFileCount"`
		EpisodeCount     int `json:"episodeCount"`
	} `json:"statistics"`
}

type arrSeason struct {
	Number     int  `json:"seasonNumber"`
	Monitored  bool `json:"monitored"`
	Statistics struct {
		PreviousAiring *time.Time `json:"previousAiring,omitempty"`
		EpisodeCount   int        `json:"episodeCount"` // monitored and aired
		Total          int        `json:"totalEpisodeCount"`
	} `json:"statistics"`
}

// toCome: Sonarr watches the season and knows its episodes, but none has aired. Specials don't count.
func (s arrSeason) toCome() bool {
	return s.Number > 0 && s.Monitored && s.Statistics.Total > 0 && s.Statistics.EpisodeCount == 0 && s.Statistics.PreviousAiring == nil
}

// --- Prowlarr ---

type prowlarrIndexerStatus []struct {
	IndexerID    int        `json:"indexerId"`
	DisabledTill *time.Time `json:"disabledTill,omitempty"`
}

type prowlarrIndexers []struct {
	ID     int    `json:"id"`
	Name   string `json:"name" scrub:"label"`
	Enable bool   `json:"enable"`
}

// --- Seerr ---

type seerrStatus struct {
	Version string `json:"version"`
}

type seerrServers []struct {
	ID              int    `json:"id"`
	Hostname        string `json:"hostname" scrub:"host"`
	Port            int    `json:"port"`
	UseSsl          bool   `json:"useSsl"`
	APIKey          string `json:"apiKey"` // replaced by its KeyID before anything keeps it
	ActiveDirectory string `json:"activeDirectory" scrub:"root"`
	Is4k            bool   `json:"is4k"`
}

type seerrPlex struct {
	IP        string `json:"ip" scrub:"host"`
	Port      int    `json:"port"`
	MachineID string `json:"machineId" scrub:"serial"`
}

// seerrMediaBrowser is GET /api/v1/settings/jellyfin: the Emby or Jellyfin
// Seerr uses. The answer also holds that server's API key, which isn't read.
type seerrMediaBrowser struct {
	IP       string `json:"ip" scrub:"host"`
	Port     int    `json:"port"`
	ServerID string `json:"serverId" scrub:"serial"`
}

type seerrRequests struct {
	PageInfo struct {
		Results int `json:"results"`
	} `json:"pageInfo"`
	Results []struct {
		ID        int       `json:"id"`
		Status    int       `json:"status"`
		Type      string    `json:"type"`
		Is4k      bool      `json:"is4k"`
		ServerID  *int      `json:"serverId,omitempty"`
		CreatedAt time.Time `json:"createdAt"`
		UpdatedAt time.Time `json:"updatedAt"`
		Media     struct {
			TmdbID              int     `json:"tmdbId,omitempty" scrub:"id"`
			Status              int     `json:"status"`
			Status4k            int     `json:"status4k"`
			ServiceID           *int    `json:"serviceId,omitempty"`
			ServiceID4k         *int    `json:"serviceId4k,omitempty"`
			ExternalServiceID   *int    `json:"externalServiceId,omitempty"`
			ExternalServiceID4k *int    `json:"externalServiceId4k,omitempty"`
			RatingKey           *string `json:"ratingKey,omitempty"`
			RatingKey4k         *string `json:"ratingKey4k,omitempty"`
			JellyfinMediaID     *string `json:"jellyfinMediaId,omitempty"` // Emby's too
			JellyfinMediaID4k   *string `json:"jellyfinMediaId4k,omitempty"`
		} `json:"media"`
	} `json:"results"`
}

// seerrTitle is GET /api/v1/movie/{tmdbId} or /tv/{tmdbId}: the request list names nothing.
type seerrTitle struct {
	Title        string `json:"title,omitempty" scrub:"label"` // a movie
	Name         string `json:"name,omitempty" scrub:"label"`  // a series
	ReleaseDate  string `json:"releaseDate,omitempty"`
	FirstAirDate string `json:"firstAirDate,omitempty"`
}

// --- qBittorrent ---

type qbitTransfer struct {
	ConnectionStatus string `json:"connection_status"`
	DlInfoSpeed      int64  `json:"dl_info_speed"`
	UpInfoSpeed      int64  `json:"up_info_speed"`
}

type qbitTorrents []struct {
	Hash     string  `json:"hash" scrub:"serial"`
	State    string  `json:"state"`
	Progress float64 `json:"progress"`
	Dlspeed  int64   `json:"dlspeed"`
	Eta      int64   `json:"eta"`
	// For the counts and sizes (decision 0046). Names aren't read.
	Size      int64  `json:"size,omitempty"`
	Completed int64  `json:"completed,omitempty"`
	SavePath  string `json:"save_path,omitempty" scrub:"root"`
	// Where the torrent's files are, as the client names it (decision 0086).
	ContentPath string `json:"content_path,omitempty" scrub:"path"`
}

// --- libraries (decision 0046) ---

// radarrLibrary is GET /api/v3/movie: every movie.
type radarrLibrary []struct {
	Title       string `json:"title" scrub:"label"`
	Year        int    `json:"year"`
	TmdbID      int    `json:"tmdbId,omitempty" scrub:"id"`
	ImdbID      string `json:"imdbId,omitempty" scrub:"guid"`
	Monitored   bool   `json:"monitored"`
	HasFile     bool   `json:"hasFile"`
	IsAvailable bool   `json:"isAvailable"`
	SizeOnDisk  int64  `json:"sizeOnDisk"`
	Statistics  *struct {
		SizeOnDisk int64 `json:"sizeOnDisk"`
	} `json:"statistics,omitempty"`
	Path           string `json:"path" scrub:"path"`
	RootFolderPath string `json:"rootFolderPath" scrub:"root"`
	MovieFile      *struct {
		RelativePath string `json:"relativePath" scrub:"path"`
	} `json:"movieFile,omitempty"`
}

// sonarrLibrary is GET /api/v3/series: every series.
type sonarrLibrary []struct {
	Title          string `json:"title" scrub:"label"`
	Year           int    `json:"year"`
	TvdbID         int    `json:"tvdbId,omitempty" scrub:"id"`
	TmdbID         int    `json:"tmdbId,omitempty" scrub:"id"`
	ImdbID         string `json:"imdbId,omitempty" scrub:"guid"`
	Monitored      bool   `json:"monitored"`
	Path           string `json:"path" scrub:"path"`
	RootFolderPath string `json:"rootFolderPath" scrub:"root"`
	Statistics     struct {
		EpisodeFileCount int   `json:"episodeFileCount"`
		EpisodeCount     int   `json:"episodeCount"`
		SizeOnDisk       int64 `json:"sizeOnDisk"`
	} `json:"statistics"`
}

// chaptarrLibrary is GET /api/v1/author: every author. A book held as an
// audiobook and as an ebook is two books to Chaptarr.
type chaptarrLibrary []struct {
	AuthorName      string `json:"authorName" scrub:"label"`
	ForeignAuthorID string `json:"foreignAuthorId,omitempty" scrub:"guid"`
	Monitored       bool   `json:"monitored"`
	RootFolderPath  string `json:"rootFolderPath,omitempty" scrub:"root"`
	Statistics      struct {
		BookCount          int   `json:"bookCount"`          // monitored and out, or with a file
		AvailableBookCount int   `json:"availableBookCount"` // of those, with a file
		SizeOnDisk         int64 `json:"sizeOnDisk"`
	} `json:"statistics"`
}

// lidarrLibrary is GET /api/v1/artist: every artist.
type lidarrLibrary []struct {
	ArtistName      string `json:"artistName" scrub:"label"`
	ForeignArtistID string `json:"foreignArtistId,omitempty" scrub:"guid"`
	Monitored       bool   `json:"monitored"`
	Path            string `json:"path" scrub:"path"`
	RootFolderPath  string `json:"rootFolderPath,omitempty" scrub:"root"`
	Statistics      struct {
		TrackFileCount int   `json:"trackFileCount"`
		TrackCount     int   `json:"trackCount"` // monitored and released, or with a file
		SizeOnDisk     int64 `json:"sizeOnDisk"`
	} `json:"statistics"`
}

// ignored drops a value. Plex sends "guid" (a string) beside "Guid" (the
// list): JSON field names match case-insensitively, so the first needs a
// field of its own to stay out of the second.
type ignored bool

// UnmarshalJSON reads nothing.
func (*ignored) UnmarshalJSON([]byte) error { return nil }

// plexList is a page of GET /library/sections/{key}/all.
type plexList struct {
	MediaContainer struct {
		Size      int `json:"size"`
		TotalSize int `json:"totalSize"`
		Metadata  []struct {
			RatingKey            string  `json:"ratingKey"`
			GrandparentRatingKey string  `json:"grandparentRatingKey,omitempty"`
			Title                string  `json:"title" scrub:"label"`
			Year                 int     `json:"year,omitempty"`
			LegacyGUID           ignored `json:"guid,omitempty"`
			GUIDs                []struct {
				ID string `json:"id" scrub:"guid"`
			} `json:"Guid,omitempty"`
			Media []struct {
				Part []struct {
					File string `json:"file" scrub:"path"`
					Size int64  `json:"size,omitempty"`
				} `json:"Part"`
			} `json:"Media,omitempty"`
		} `json:"Metadata"`
	} `json:"MediaContainer"`
}

// --- FlareSolverr / Byparr ---

type flareStatus struct {
	Msg     string `json:"msg,omitempty"`
	Status  string `json:"status,omitempty"`
	Version string `json:"version,omitempty"`
}

// --- FileFlows ---

// ffWeb is what FileFlows' public web page says when its API isn't available
// (newer versions keep the API behind a FileFlows subscription).
type ffWeb struct {
	Version string `json:"version,omitempty"`
	API     bool   `json:"api"` // false: only the web page answered
	// Fenrus: how reading its dashboard endpoint went: "" (no token set),
	// ffOK, ffOff, ffRefused, or the error.
	Fenrus string `json:"fenrus,omitempty"`
	// Counts are the figures on the page itself (decision 0121): what someone who opens FileFlows sees.
	Counts *fileflows.Counts `json:"counts,omitempty"`
}

const (
	ffOK      = "ok"
	ffOff     = "off"
	ffRefused = "refused"
)

// ffFenrus is GET /webhook/fenrus (decision 0088): counts, no file names.
// Processed is a pointer to tell this answer from any other JSON.
type ffFenrus struct {
	Processing    int  `json:"Processing"`
	Failed        int  `json:"Failed"`
	OutOfSchedule int  `json:"OutOfSchedule"`
	Processed     *int `json:"Processed"`
	Unprocessed   int  `json:"Unprocessed"`
	Libraries     []struct {
		OriginalSize int64 `json:"OriginalSize"`
		FinalSize    int64 `json:"FinalSize"`
	} `json:"Libraries"`
}

type ffStatus struct {
	Queue      int `json:"queue"`
	Processing int `json:"processing"`
	Processed  int `json:"processed"`
}

type ffLibraries []struct {
	UID     string `json:"Uid"`
	Name    string `json:"Name" scrub:"label"`
	Path    string `json:"Path" scrub:"root"`
	Enabled bool   `json:"Enabled"`
}

type ffCounts []struct {
	Status int `json:"Status"`
	Count  int `json:"StatusCount"`
}

type ffFiles []struct {
	Rel     string    `json:"dn" scrub:"path"`
	Library string    `json:"lu"`
	Status  int       `json:"s"`
	Date    time.Time `json:"dt"`
}

// --- Plex (JSON with Accept: application/json) ---

type plexIdentity struct {
	MediaContainer struct {
		MachineIdentifier string `json:"machineIdentifier" scrub:"serial"`
		Version           string `json:"version"`
	} `json:"MediaContainer"`
}

type plexSections struct {
	MediaContainer struct {
		Directory []struct {
			Key   string `json:"key"`
			Type  string `json:"type"`
			Title string `json:"title" scrub:"label"`
			// Refreshing: being scanned now. ScannedAt: when it last was (Unix seconds).
			Refreshing bool  `json:"refreshing,omitempty"`
			ScannedAt  int64 `json:"scannedAt,omitempty"`
			Location   []struct {
				Path string `json:"path" scrub:"root"`
			} `json:"Location"`
		} `json:"Directory"`
	} `json:"MediaContainer"`
}

type plexSessions struct {
	MediaContainer struct {
		Size int `json:"size"`
	} `json:"MediaContainer"`
}

type plexMetadata struct {
	MediaContainer struct {
		Metadata []struct {
			RatingKey string `json:"ratingKey"`
			Type      string `json:"type"`
			Title     string `json:"title" scrub:"label"`
			LeafCount int    `json:"leafCount,omitempty"`
			Media     []struct {
				Part []struct {
					File string `json:"file" scrub:"path"`
				} `json:"Part"`
			} `json:"Media,omitempty"`
		} `json:"Metadata"`
	} `json:"MediaContainer"`
}

// WireType returns the wire type of a recorded media file ("<app>/<endpoint>"),
// given the kind of the app, or nil for files that aren't read.
func WireType(kind, file string) any {
	switch kind {
	case "seerr":
		switch file {
		case "status.json":
			return &seerrStatus{}
		case "settings/sonarr.json", "settings/radarr.json":
			return &seerrServers{}
		case "settings/plex.json":
			return &seerrPlex{}
		case "settings/jellyfin.json":
			return &seerrMediaBrowser{}
		case "request.json":
			return &seerrRequests{}
		}
		if strings.HasPrefix(file, "movie/") || strings.HasPrefix(file, "tv/") {
			return &seerrTitle{}
		}
	case "sonarr", "radarr", "lidarr", "chaptarr", "prowlarr":
		switch {
		case file == "system/status.json":
			return &arrStatus{}
		case file == "health.json":
			return &arrHealth{}
		case file == "downloadclient.json", file == "indexer.json" && kind != "prowlarr",
			file == "applications.json", file == "indexerproxy.json":
			return &arrConfigured{}
		case file == "queue.json":
			return &arrQueue{}
		case file == "diskspace.json":
			return &arrDisk{}
		case file == "rootfolder.json":
			return &arrRoots{}
		case file == "indexerstatus.json":
			return &prowlarrIndexerStatus{}
		case file == "indexer.json":
			return &prowlarrIndexers{}
		case strings.HasPrefix(file, "movie/"):
			return &radarrMovie{}
		case strings.HasPrefix(file, "series/"):
			return &sonarrSeries{}
		case strings.HasPrefix(file, findMovieDir):
			return &radarrMovies{}
		case strings.HasPrefix(file, findSeriesDir):
			return &sonarrSeriesList{}
		case file == "library/movie.json":
			return &radarrLibrary{}
		case file == "library/series.json":
			return &sonarrLibrary{}
		case file == "library/artist.json":
			return &lidarrLibrary{}
		case file == "library/author.json":
			return &chaptarrLibrary{}
		}
	case "qbittorrent":
		switch {
		case file == "transfer/info.json":
			return &qbitTransfer{}
		case strings.HasPrefix(file, "torrents/"):
			return &qbitTorrents{}
		}
	case "sabnzbd":
		return sabWireType(file)
	case "bazarr":
		return bazWireType(file)
	case "navidrome":
		return naviWireType(file)
	case "audiobookshelf":
		return absWireType(file)
	case "flaresolverr":
		if file == "status.json" {
			return &flareStatus{}
		}
	case "fileflows":
		switch {
		case file == "web.json":
			return &ffWeb{}
		case file == "fenrus.json":
			return &ffFenrus{}
		case file == "status.json":
			return &ffStatus{}
		case file == "library.json":
			return &ffLibraries{}
		case file == "library-file/status.json":
			return &ffCounts{}
		case strings.HasPrefix(file, "library-file/list-"):
			return &ffFiles{}
		}
	case "emby", "jellyfin":
		return mbWireType(file)
	case "tofa":
		return tofaWireType(file)
	case "holyarrs":
		return holyWireType(file)
	case "plex":
		switch {
		case file == "identity.json":
			return &plexIdentity{}
		case file == "sections.json":
			return &plexSections{}
		case file == "sessions.json":
			return &plexSessions{}
		case strings.HasPrefix(file, "metadata/"):
			return &plexMetadata{}
		case strings.HasPrefix(file, "library/section-"):
			return &plexList{}
		}
	}
	return nil
}

// textFiles are recorded as plain text (not JSON).
func textFile(kind, file string) bool {
	return (kind == "qbittorrent" && file == "app/version.txt") || path.Base(file) == "error.txt"
}
