package media

import (
	"encoding/json"
	"path"
	"slices"
	"strings"
	"time"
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
		MovieID               int       `json:"movieId,omitempty"`
		SeriesID              int       `json:"seriesId,omitempty"`
		DownloadID            string    `json:"downloadId" scrub:"serial"`
		Status                string    `json:"status"`
		TrackedDownloadState  string    `json:"trackedDownloadState"`
		TrackedDownloadStatus string    `json:"trackedDownloadStatus"`
		Size                  float64   `json:"size"`
		Sizeleft              float64   `json:"sizeleft"`
		Added                 time.Time `json:"added"`
		ErrorMessage          string    `json:"errorMessage,omitempty" scrub:"label"`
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
	MovieFile      *struct {
		RelativePath string `json:"relativePath" scrub:"path"`
	} `json:"movieFile,omitempty"`
}

type sonarrSeries struct {
	ID             int       `json:"id"`
	Title          string    `json:"title" scrub:"label"`
	Year           int       `json:"year"`
	Path           string    `json:"path" scrub:"path"`
	RootFolderPath string    `json:"rootFolderPath" scrub:"root"`
	Added          time.Time `json:"added"`
	Statistics     struct {
		EpisodeFileCount int `json:"episodeFileCount"`
		EpisodeCount     int `json:"episodeCount"`
	} `json:"statistics"`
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
			Status              int     `json:"status"`
			Status4k            int     `json:"status4k"`
			ServiceID           *int    `json:"serviceId,omitempty"`
			ServiceID4k         *int    `json:"serviceId4k,omitempty"`
			ExternalServiceID   *int    `json:"externalServiceId,omitempty"`
			ExternalServiceID4k *int    `json:"externalServiceId4k,omitempty"`
			RatingKey           *string `json:"ratingKey,omitempty"`
			RatingKey4k         *string `json:"ratingKey4k,omitempty"`
		} `json:"media"`
	} `json:"results"`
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
			Key      string `json:"key"`
			Type     string `json:"type"`
			Title    string `json:"title" scrub:"label"`
			Location []struct {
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
		case "request.json":
			return &seerrRequests{}
		}
	case "sonarr", "radarr", "prowlarr":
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
		}
	case "qbittorrent":
		switch {
		case file == "transfer/info.json":
			return &qbitTransfer{}
		case strings.HasPrefix(file, "torrents/"):
			return &qbitTorrents{}
		}
	case "flaresolverr":
		if file == "status.json" {
			return &flareStatus{}
		}
	case "fileflows":
		switch {
		case file == "web.json":
			return &ffWeb{}
		case file == "status.json":
			return &ffStatus{}
		case file == "library.json":
			return &ffLibraries{}
		case file == "library-file/status.json":
			return &ffCounts{}
		case strings.HasPrefix(file, "library-file/list-"):
			return &ffFiles{}
		}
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
		}
	}
	return nil
}

// textFiles are recorded as plain text (not JSON).
func textFile(kind, file string) bool {
	return (kind == "qbittorrent" && file == "app/version.txt") || path.Base(file) == "error.txt"
}
