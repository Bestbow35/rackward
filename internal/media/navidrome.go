package media

import (
	"crypto/md5" //nolint:gosec // the Subsonic API's token is md5(password + salt) by its spec
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

// Navidrome (decision 0098): plays the music folder. Read over its Subsonic
// API, which also changes things with GET (a scan, a playlist, a star), so GET
// only isn't enough here: naviReads lets nothing but the reads below leave.

const (
	naviPingFile    = "ping.json"
	naviScanFile    = "scan.json"
	naviPlayingFile = "playing.json"
)

func naviBase() []endpoint {
	return []endpoint{{naviPingFile, "/rest/ping"}, {naviScanFile, "/rest/getScanStatus"}, {naviPlayingFile, "/rest/getNowPlaying"}}
}

// naviReads refuses any request that isn't one of Navidrome's reads.
type naviReads struct{ next http.RoundTripper }

func (t naviReads) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || !slices.ContainsFunc(naviBase(), func(e endpoint) bool { return strings.HasSuffix(r.URL.Path, e.path) }) {
		return nil, errors.New("refused: not one of the Navidrome reads Rackward uses")
	}
	return t.next.RoundTrip(r)
}

// NavidromeLogin splits the stored secret: "user:password", or an API key
// (Navidrome 0.65 and newer), which has no user.
func NavidromeLogin(key string) (user, secret string) {
	if u, p, ok := strings.Cut(key, ":"); ok {
		return u, p
	}
	return "", key
}

// naviAuth signs a request the Subsonic way: in the address, as the API reads
// it nowhere else. The password itself never leaves, only its hash with a new
// salt. httpx keeps queries out of its errors.
func naviAuth(r *http.Request, key string) {
	q := r.URL.Query()
	q.Set("v", "1.16.1")
	q.Set("c", "rackward")
	q.Set("f", "json")
	if user, secret := NavidromeLogin(key); user == "" {
		q.Set("apiKey", secret)
	} else {
		salt := rand.Text()
		sum := md5.Sum([]byte(secret + salt)) //nolint:gosec // the Subsonic API's token
		q.Set("u", user)
		q.Set("s", salt)
		q.Set("t", hex.EncodeToString(sum[:]))
	}
	r.URL.RawQuery = q.Encode()
}

// errNaviLogin: it refuses the login.
var errNaviLogin = errors.New("it refused the login: check the user name and password, or the API key (Navidrome 0.65 and newer). Rackward waits 30 minutes between tries with the same login, because Navidrome blocks an address that keeps failing")

// --- wire types: what is kept of its answers. Who listens to what is dropped. ---

type naviAnswer struct {
	Response struct {
		Status        string `json:"status"` // ok | failed
		Type          string `json:"type"`   // navidrome
		ServerVersion string `json:"serverVersion,omitempty"`
		Error         *struct {
			Code    int    `json:"code"`
			Message string `json:"message,omitempty" scrub:"label"`
		} `json:"error,omitempty"`
		ScanStatus *struct {
			Scanning bool       `json:"scanning"`
			Count    int        `json:"count"` // songs; while it scans, the files seen so far
			LastScan *time.Time `json:"lastScan,omitempty"`
			Error    string     `json:"error,omitempty" scrub:"path"` // only an admin is told
		} `json:"scanStatus,omitempty"`
		NowPlaying *struct {
			Entry []struct{} `json:"entry,omitempty"` // only how many
		} `json:"nowPlaying,omitempty"`
	} `json:"subsonic-response"`
}

func naviWireType(file string) any {
	switch file {
	case naviPingFile, naviScanFile, naviPlayingFile:
		return &naviAnswer{}
	}
	return nil
}

// failure is what a refusal says: Subsonic answers those with HTTP 200 too.
func (a *naviAnswer) failure() error {
	r := a.Response
	switch {
	case r.Status == "ok":
		return nil
	case r.Error == nil:
		return errors.New("that address doesn't answer as Navidrome")
	case r.Error.Code == 10 || r.Error.Code >= 40 && r.Error.Code <= 44: // 10: too old for an API key
		return errNaviLogin
	}
	return fmt.Errorf("it answered: %s", r.Error.Message)
}

func (s *Snapshot) parseNavidrome(st *AppState, f map[string][]byte) error {
	if err := decode(f, naviPingFile, &naviAnswer{}, func(v *naviAnswer) {
		// "0.65.0 (a1b2c3d4)": the build isn't part of the version.
		st.Version, _, _ = strings.Cut(strings.TrimPrefix(v.Response.ServerVersion, "v"), " ")
	}); err != nil {
		return err
	}
	if err := decode(f, naviScanFile, &naviAnswer{}, func(v *naviAnswer) {
		x := v.Response.ScanStatus
		if x == nil {
			return
		}
		st.Scan = &store.MediaScan{Running: x.Scanning}
		if x.LastScan != nil && x.LastScan.Year() > 1 {
			at := x.LastScan.UTC()
			st.Scan.EndedAt, st.Scan.Result = &at, "ok"
		}
		if !x.Scanning {
			st.Stats = append(st.Stats, Stat{Label: "songs", Value: strconv.Itoa(x.Count)})
			if x.Count == 0 && st.Scan.EndedAt != nil {
				st.Issues = append(st.Issues, Issue{Level: "warning", Source: "Navidrome",
					Message: "It has scanned its music folder and found no songs: check that MusicFolder in its settings is where your music is, and that Navidrome may read it."})
			}
		}
		if x.Error != "" {
			st.Scan.Result = "failed"
			st.Issues = append(st.Issues, Issue{Level: "warning", Source: "Navidrome", Message: "Its last scan failed: " + x.Error})
		}
	}); err != nil {
		return err
	}
	return decode(f, naviPlayingFile, &naviAnswer{}, func(v *naviAnswer) {
		if v.Response.NowPlaying != nil {
			st.Stats = append(st.Stats, Stat{Label: "playing", Value: strconv.Itoa(len(v.Response.NowPlaying.Entry))})
		}
	})
}

// identifyNavidrome: it names itself even to a request without a login.
func identifyNavidrome(b []byte) (version string, ok bool) {
	var v naviAnswer
	if json.Unmarshal(b, &v) != nil || v.Response.Type != "navidrome" {
		return "", false
	}
	version, _, _ = strings.Cut(strings.TrimPrefix(v.Response.ServerVersion, "v"), " ")
	return version, true
}
