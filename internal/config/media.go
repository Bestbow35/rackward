package config

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/icons"
)

// Media is the media-stack section (M6b, decision 0012): one entry per app,
// read by its own loop. Every app is read with GET requests only.
type Media struct {
	Apps     []MediaApp    `yaml:"apps"`
	Interval time.Duration `yaml:"interval"` // how often the apps are read (default 60s)
	Timeout  time.Duration `yaml:"timeout"`  // per request (default 15s)
	// Requests: how many of the newest requests are followed (default 50).
	Requests int `yaml:"requests"`
	// StuckAfter: how long a request may sit at a stage before it is flagged
	// stuck. Waiting for approval or for a release is never "stuck".
	StuckAfter MediaStuck `yaml:"stuck_after"`
}

// MediaStuck holds the per-stage stuck thresholds.
type MediaStuck struct {
	Sending     time.Duration `yaml:"sending"`     // approved, not yet in Sonarr/Radarr
	Searching   time.Duration `yaml:"searching"`   // released, no download found
	Downloading time.Duration `yaml:"downloading"` // in the download client
	Importing   time.Duration `yaml:"importing"`   // downloaded, not imported
	Processing  time.Duration `yaml:"processing"`  // in FileFlows
	Adding      time.Duration `yaml:"adding"`      // file in place, not playable in the media server yet
	// Blocked: a request held up because an app it waits on is down counts
	// as stuck once that app has been down this long (any stage).
	Blocked time.Duration `yaml:"blocked"`
}

// MediaApp is one app of the media stack.
type MediaApp struct {
	Name     string `yaml:"name"`
	Kind     string `yaml:"kind"`
	URL      string `yaml:"url"`
	APIKey   string `yaml:"api_key"` // API key (Seerr, Sonarr, Radarr, Prowlarr, SABnzbd, Bazarr, Lidarr, Chaptarr, Audiobookshelf, Emby, Jellyfin, Tofa, HolyArrs), Plex token, or Navidrome's "user:password" or API key
	Insecure bool   `yaml:"insecure"`
	Enabled  *bool  `yaml:"enabled"` // default true
	// A custom app only (decision 0134). RunsOn: the container, VM or machine it runs on, by name or ID. SendsTo: the app
	// it sends requests to; empty = the only one that takes any.
	RunsOn  string `yaml:"runs_on"`
	SendsTo string `yaml:"sends_to"`
	// Icon: a bundled icon's name, for a custom app only (decision 0138); empty = the letters of its name.
	Icon string `yaml:"icon"`
}

// On reports whether the app is enabled.
func (a MediaApp) On() bool { return a.Enabled == nil || *a.Enabled }

// Media app kinds.
const (
	MediaSeerr          = "seerr" // Seerr, Overseerr or Jellyseerr (same API)
	MediaSonarr         = "sonarr"
	MediaRadarr         = "radarr"
	MediaProwlarr       = "prowlarr"
	MediaQBittorrent    = "qbittorrent"
	MediaSABnzbd        = "sabnzbd"
	MediaBazarr         = "bazarr"
	MediaLidarr         = "lidarr"
	MediaNavidrome      = "navidrome"
	MediaChaptarr       = "chaptarr"
	MediaAudiobookshelf = "audiobookshelf"
	MediaFlareSolverr   = "flaresolverr" // FlareSolverr or Byparr
	MediaFileFlows      = "fileflows"
	MediaPlex           = "plex"
	MediaEmby           = "emby"
	MediaJellyfin       = "jellyfin"
	MediaTofa           = "tofa"
	MediaHolyArrs       = "holyarrs"
	MediaCustom         = "custom" // an app Rackward has no reader for (decision 0134)
)

// MediaKinds lists every media app kind.
var MediaKinds = []string{MediaSeerr, MediaSonarr, MediaRadarr, MediaProwlarr, MediaQBittorrent, MediaSABnzbd, MediaBazarr,
	MediaFlareSolverr, MediaFileFlows, MediaPlex, MediaEmby, MediaJellyfin, MediaTofa, MediaLidarr, MediaNavidrome, MediaChaptarr, MediaAudiobookshelf, MediaHolyArrs, MediaCustom}

// mediaNeedsKey: kinds whose API needs a key.
var mediaNeedsKey = []string{MediaSeerr, MediaSonarr, MediaRadarr, MediaProwlarr, MediaSABnzbd, MediaBazarr, MediaPlex, MediaEmby, MediaJellyfin, MediaTofa,
	MediaLidarr, MediaNavidrome, MediaChaptarr, MediaAudiobookshelf, MediaHolyArrs}

func (c *Config) mediaDefaults() {
	m := &c.Media
	if m.Interval == 0 {
		m.Interval = time.Minute
	}
	if m.Timeout == 0 {
		m.Timeout = 15 * time.Second
	}
	if m.Requests == 0 {
		m.Requests = 50
	}
	s := &m.StuckAfter
	for _, d := range []struct {
		p *time.Duration
		v time.Duration
	}{{&s.Sending, 30 * time.Minute}, {&s.Searching, 24 * time.Hour}, {&s.Downloading, 6 * time.Hour},
		{&s.Importing, time.Hour}, {&s.Processing, 2 * time.Hour}, {&s.Adding, time.Hour}, {&s.Blocked, 15 * time.Minute}} {
		if *d.p == 0 {
			*d.p = d.v
		}
	}
}

func (c *Config) validateMedia(v *validator) {
	m := c.Media
	if m.Interval < 10*time.Second {
		v.bad("media.interval", "must be at least 10s, got %s", m.Interval)
	}
	if m.Timeout <= 0 || m.Timeout >= m.Interval {
		v.bad("media.timeout", "must be positive and shorter than media.interval (%s)", m.Interval)
	}
	if m.Requests < 1 || m.Requests > 500 {
		v.bad("media.requests", "must be between 1 and 500, got %d", m.Requests)
	}
	names := map[string]bool{}
	for i, a := range m.Apps {
		p := fmt.Sprintf("media.apps[%d]", i)
		if names[strings.ToLower(a.Name)] {
			v.bad(p+".name", "duplicate app name %q", a.Name)
		}
		names[strings.ToLower(a.Name)] = true
		probs, warns := CheckMediaApp(a)
		for _, x := range probs {
			v.bad(p+"."+x.Field, "%s", x.Message)
		}
		for _, x := range warns {
			v.warn(p+"."+x.Field, "%s", x.Message)
		}
	}
}

// FieldProblem is a problem with one field of a media app.
type FieldProblem struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// CheckMediaApp validates one media app, from the config or the UI.
func CheckMediaApp(a MediaApp) (problems, warnings []FieldProblem) {
	bad := func(f, format string, args ...any) {
		problems = append(problems, FieldProblem{f, fmt.Sprintf(format, args...)})
	}
	switch {
	case strings.TrimSpace(a.Name) == "":
		bad("name", "required")
	case len(a.Name) > 64 || strings.ContainsAny(a.Name, "/\\:"):
		bad("name", "use up to 64 characters, without '/', '\\' or ':'")
	}
	if !slices.Contains(MediaKinds, a.Kind) {
		bad("kind", "must be one of %s, got %q", strings.Join(MediaKinds, " | "), a.Kind)
	}
	custom := a.Kind == MediaCustom
	if !custom && a.RunsOn != "" {
		bad("runs_on", "only for a custom app")
	}
	if !custom && a.SendsTo != "" {
		bad("sends_to", "only for a custom app")
	}
	if !custom && a.Icon != "" {
		bad("icon", "only for a custom app: the others wear the icon of their Home card")
	}
	if _, ok := icons.ForApp(a.Icon); custom && a.Icon != "" && !ok {
		bad("icon", "no bundled icon is called %q", a.Icon)
	}
	if custom && a.SendsTo != "" && strings.EqualFold(a.SendsTo, a.Name) {
		bad("sends_to", "must be another app")
	}
	if custom && a.APIKey != "" {
		bad("api_key", "a custom app has no key")
	}
	u, err := url.Parse(a.URL)
	switch {
	case a.URL == "" && custom: // most bots have no web page
	case a.URL == "":
		bad("url", "required")
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
		bad("url", "must be an http(s) URL, got %q", a.URL)
	case u.User != nil && custom:
		bad("url", "must not contain a username or password")
	case u.User != nil:
		bad("url", "must not contain credentials (use api_key)")
	}
	if a.On() && slices.Contains(mediaNeedsKey, a.Kind) && strings.TrimSpace(a.APIKey) == "" {
		bad("api_key", "required for %s", a.Kind)
	}
	if a.Insecure {
		warnings = append(warnings, FieldProblem{"insecure", "TLS certificate verification is disabled"})
	}
	if err == nil && u != nil && u.Scheme == "http" && a.APIKey != "" {
		warnings = append(warnings, FieldProblem{"url",
			"plain HTTP: its API key crosses the network unencrypted; keep it on a trusted network"})
	}
	return problems, warnings
}

// MediaNeedsKey reports whether a kind's API needs a key.
func MediaNeedsKey(kind string) bool { return slices.Contains(mediaNeedsKey, kind) }

// MediaDefaults is the media section with every default applied.
func MediaDefaults() Media {
	var c Config
	c.mediaDefaults()
	return c.Media
}
