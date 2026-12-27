// Package appver reads which version the web apps in containers, VMs and other
// machines run (decision 0147). The start page already knows which app answers
// at a port (internal/home); most of them tell their version to anyone who
// asks. Only GETs, only to the app itself, never with a login of its own.
package appver

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/updates"
)

// source is where an app says its version without a login. Each was checked in
// the app's source code or on a public instance on 2026-12-27.
type source struct {
	paths []string // tried in turn: newer versions first
	find  func(body []byte) string
}

// at finds a version in a JSON answer, by keys: at("data", "version").
func at(keys ...string) func([]byte) string {
	return func(b []byte) string {
		var v any
		if json.Unmarshal(b, &v) != nil {
			return ""
		}
		for _, k := range keys {
			m, _ := v.(map[string]any)
			v = m[k]
		}
		s, _ := v.(string)
		return s
	}
}

// bare is an answer that is the version and nothing else, quoted or not.
func bare(b []byte) string {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if len(s) > 60 {
		return ""
	}
	return s
}

// immich sends numbers: {"major":4,"minor":0,"patch":1,"prerelease":null}.
func immich(b []byte) string {
	var v struct {
		Major, Minor, Patch *int
		Prerelease          any
	}
	if json.Unmarshal(b, &v) != nil || v.Major == nil || v.Minor == nil || v.Patch == nil {
		return ""
	}
	out := fmt.Sprintf("%d.%d.%d", *v.Major, *v.Minor, *v.Patch)
	if v.Prerelease != nil {
		out += fmt.Sprintf("-rc.%v", v.Prerelease)
	}
	return out
}

// plex answers XML, or JSON when asked for it.
var rePlex = regexp.MustCompile(`machineIdentifier="[^"]*"[^>]*\sversion="([^"]+)"|\sversion="([^"]+)"[^>]*machineIdentifier=`)

func plex(b []byte) string {
	if m := rePlex.FindSubmatch(b); m != nil {
		return string(m[1]) + string(m[2])
	}
	return at("MediaContainer", "version")(b)
}

// sources by the app's slug (home.Apps).
var sources = map[string]source{
	"actual":         {[]string{"/info"}, at("build", "version")},
	"alertmanager":   {[]string{"/api/v2/status"}, at("versionInfo", "version")},
	"audiobookshelf": {[]string{"/status"}, at("serverVersion")},
	"emby":           {[]string{"/System/Info/Public"}, at("Version")},
	"evcc":           {[]string{"/api/state"}, evcc},
	"flaresolverr":   {[]string{"/"}, at("version")},
	"forgejo":        {[]string{"/api/forgejo/v1/version", "/api/v1/version"}, at("version")},
	"frigate":        {[]string{"/api/version"}, bare},
	"gitea":          {[]string{"/api/v1/version"}, at("version")},
	"gotify":         {[]string{"/version"}, at("version")},
	"grafana":        {[]string{"/api/health"}, at("version")},
	"immich":         {[]string{"/api/server/version", "/api/server-info/version"}, immich},
	"influxdb":       {[]string{"/health"}, at("version")},
	"jellyfin":       {[]string{"/System/Info/Public"}, at("Version")},
	"linkding":       {[]string{"/health"}, at("version")},
	"mealie":         {[]string{"/api/app/about"}, at("version")},
	"nextcloud":      {[]string{"/status.php"}, at("versionstring")},
	"ollama":         {[]string{"/api/version"}, at("version")},
	"open-webui":     {[]string{"/api/version"}, at("version")},
	"plex":           {[]string{"/identity"}, plex},
	"portainer":      {[]string{"/api/system/status", "/api/status"}, at("Version")},
	"prometheus":     {[]string{"/api/v1/status/buildinfo"}, at("data", "version")},
	"romm":           {[]string{"/api/heartbeat"}, at("SYSTEM", "VERSION")},
	"sabnzbd":        {[]string{"/api?output=json&mode=version", "/sabnzbd/api?output=json&mode=version"}, at("version")},
	"seerr":          {[]string{"/api/v1/status"}, at("version")},
	"stirling-pdf":   {[]string{"/api/v1/info/status"}, at("version")},
	"vaultwarden":    {[]string{"/api/version"}, bare},
	"vikunja":        {[]string{"/api/v1/info", "/api/v2/info"}, at("version")},
}

// evcc wrapped its answer in "result" in older versions.
func evcc(b []byte) string {
	if v := at("version")(b); v != "" {
		return v
	}
	return at("result", "version")(b)
}

var (
	reDescribe = regexp.MustCompile(`-\d+-g?[0-9a-f]{6,}.*$`) // git describe: 21 commits after 2.9.1
	reCommit   = regexp.MustCompile(`-[0-9a-f]{7,40}$`)
)

// Clean is a version as its releases are named: without a leading "v", build
// metadata ("+gitea-1.22.0") or the commit it was built from. "" when it isn't
// a version ("nightly").
func Clean(app, v string) string {
	v = strings.TrimSpace(v)
	if len(v) > 60 || !updates.IsVersion(v) {
		return ""
	}
	v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
	if app == "plex" { // its releases carry the commit too
		return v
	}
	v, _, _ = strings.Cut(v, "+")
	v = reDescribe.ReplaceAllString(v, "")
	return reCommit.ReplaceAllString(v, "")
}

// Reads says whether an app tells its version without a login.
func Reads(app string) bool { _, ok := sources[app]; return ok }

// Name is an app's name on the start page.
func Name(app string) string {
	if a := home.AppBySlug(app); a != nil {
		return a.Name
	}
	return app
}

// Covered says which apps on which devices are read already: a container by its
// image, an app its host installs by the host's catalog, and media apps and DNS
// servers by their own source. They would be listed twice.
func Covered(versions []diff.VersionState, media *store.MediaState) func(device, app string) bool {
	whole := map[string]bool{}
	one := map[string]bool{}
	for _, v := range versions {
		switch v.Kind {
		case diff.VersionContainer, diff.VersionPackage:
			whole[v.DeviceID] = true
		default:
			if p := updates.ProductFor(v.Kind, v.Name); p != nil {
				one[v.DeviceID+"|"+p.ID] = true
			}
		}
	}
	kinds := map[string]bool{}
	if media != nil {
		for _, a := range media.Apps {
			if a.Version != "" && a.DeviceID != "" {
				kinds[a.DeviceID+"|"+a.Kind] = true
			}
		}
	}
	return func(device, app string) bool {
		if whole[device] || kinds[device+"|"+home.AppMedia[app]] {
			return true
		}
		p := updates.ProductFor(updates.KindWeb, app)
		return p != nil && one[device+"|"+p.ID]
	}
}

// Running is what the apps run, one entry for an app that answers at several
// ports of a device. A port that stopped answering doesn't count while another
// one answers.
func Running(rows []store.AppVersion, covered func(device, app string) bool) []updates.Running {
	type group struct{ device, app string }
	answers := map[group]bool{}
	for _, r := range rows {
		if r.Version != "" && r.Error == "" {
			answers[group{r.DeviceID, r.App}] = true
		}
	}
	seen := map[string]bool{}
	first := map[group]bool{}
	var out []updates.Running
	for _, r := range rows { // by device, app and port
		g := group{r.DeviceID, r.App}
		if r.Version == "" || r.DeviceID == "" || (r.Error != "" && answers[g]) || covered(r.DeviceID, r.App) {
			continue
		}
		if k := r.DeviceID + "|" + r.App + "|" + r.Version; seen[k] {
			continue
		} else {
			seen[k] = true
		}
		key := Key(r.DeviceID, r.App)
		if first[g] { // a second one of the same app, with another version
			key += fmt.Sprintf(":%d", r.Port)
		}
		first[g] = true
		out = append(out, updates.Running{Key: key, DeviceID: r.DeviceID, Kind: updates.KindWeb, Name: r.App, Version: r.Version, Since: r.Since})
	}
	return out
}

// anotherPort: the widget with the login sits on another port of the app.
const anotherPort = "read at another port"

// Key names an app on a device, whatever its port.
func Key(device, app string) string { return "web:" + device + "/" + app }

// Unread is an app that is recognised but never said its version, and why
// (store.NeedsLogin: it wants a login, and its card on Home has no widget).
type Unread struct {
	DeviceID, App, Why string
}

// UnreadApps lists them, one per app and device.
func UnreadApps(rows []store.AppVersion, covered func(device, app string) bool) []Unread {
	var out []Unread
	at := map[string]int{}
	said := map[string]bool{}
	for _, r := range rows {
		if r.Version != "" {
			said[Key(r.DeviceID, r.App)] = true
		}
	}
	for _, r := range rows {
		k := Key(r.DeviceID, r.App)
		if r.Error == "" || said[k] || covered(r.DeviceID, r.App) {
			continue
		}
		if i, ok := at[k]; ok {
			if out[i].Why == anotherPort { // the reason is the one of the port that was asked
				out[i].Why = r.Error
			}
			continue
		}
		at[k] = len(out)
		out = append(out, Unread{DeviceID: r.DeviceID, App: r.App, Why: r.Error})
	}
	return out
}
