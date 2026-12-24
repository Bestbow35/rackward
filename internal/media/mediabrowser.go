package media

// Emby and Jellyfin (decision 0089). Jellyfin began as a copy of Emby and both
// still answer the same API ("MediaBrowser"), so they share this code. What
// differs: how the key is sent, Emby's /emby prefix, and where the list of
// libraries is.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/store"
)

const (
	mbPage     = 250 // items per request: each carries its streams, so fewer than Plex's
	mbMaxPages = 800 // 200 000 items, as for Plex
	// mbEpisodes: how many episodes of a requested show are looked at for one that can be played.
	mbEpisodes = 200
)

// mediaBrowserKinds are the two servers of this API.
var mediaBrowserKinds = []string{config.MediaEmby, config.MediaJellyfin}

// playerKinds are the apps that play the library: the last step of the route.
var playerKinds = []string{config.MediaPlex, config.MediaEmby, config.MediaJellyfin, config.MediaTofa}

// seerrPlayerKinds are those a Seerr can check. It doesn't know Tofa.
var seerrPlayerKinds = []string{config.MediaPlex, config.MediaEmby, config.MediaJellyfin}

func isMediaBrowser(kind string) bool { return slices.Contains(mediaBrowserKinds, kind) }

// IsPlayer reports whether apps of this kind play the library (Plex, Emby, Jellyfin, Tofa).
func IsPlayer(kind string) bool { return slices.Contains(playerKinds, kind) }

// playerName is a player kind as it writes itself.
func playerName(kind string) string {
	return map[string]string{config.MediaPlex: "Plex", config.MediaEmby: "Emby", config.MediaJellyfin: "Jellyfin", config.MediaTofa: "Tofa"}[kind]
}

// jellyfinAuth is the Authorization header Jellyfin reads a key from. The
// X-Emby-Token one is a legacy option it can have switched off.
func jellyfinAuth(key string) string {
	return `MediaBrowser Client="Rackward", Device="Rackward", DeviceId="rackward-media", Version="1.0", Token="` + key + `"`
}

// --- wire types ---

// mbInfo is GET /System/Info. Emby sends no ProductName.
type mbInfo struct {
	ID                string `json:"Id" scrub:"serial"`
	Version           string `json:"Version"`
	ProductName       string `json:"ProductName,omitempty"`
	HasPendingRestart bool   `json:"HasPendingRestart,omitempty"`
}

type mbFolder struct {
	Name           string   `json:"Name" scrub:"label"`
	Locations      []string `json:"Locations" scrub:"root"`
	CollectionType string   `json:"CollectionType,omitempty"` // movies | tvshows | mixed or none | music …
	ItemID         string   `json:"ItemId"`
	// RefreshStatus is Active while this library is scanned on its own, RefreshProgress how far (0-100).
	RefreshStatus   string  `json:"RefreshStatus,omitempty"`
	RefreshProgress float64 `json:"RefreshProgress,omitempty"`
}

// mbFolders is the list of libraries: a plain list from Jellyfin, a page with
// Items from Emby. Recorded as a list.
type mbFolders []mbFolder

func (f *mbFolders) UnmarshalJSON(b []byte) error {
	var list []mbFolder
	if err := json.Unmarshal(b, &list); err == nil {
		*f = list
		return nil
	}
	var page struct{ Items []mbFolder }
	if err := json.Unmarshal(b, &page); err != nil {
		return err
	}
	*f = page.Items
	return nil
}

// mbTasksFile is GET /ScheduledTasks. A server that doesn't have it just doesn't say whether it scans.
const mbTasksFile = "tasks.json"

// mbScanTask is the key of the task that scans every library, in both servers.
const mbScanTask = "RefreshLibrary"

type mbTask struct {
	Key                       string  `json:"Key"`
	State                     string  `json:"State"` // Idle | Cancelling | Running
	CurrentProgressPercentage float64 `json:"CurrentProgressPercentage,omitempty"`
	LastExecutionResult       *struct {
		EndTimeUtc string `json:"EndTimeUtc,omitempty"`
		Status     string `json:"Status,omitempty"` // Completed | Failed | Cancelled | Aborted
	} `json:"LastExecutionResult,omitempty"`
}

// mbTasks is the server's scheduled tasks. Only the library scan is kept.
type mbTasks []mbTask

func (t *mbTasks) UnmarshalJSON(b []byte) error {
	var all []mbTask
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	*t = slices.DeleteFunc(all, func(x mbTask) bool { return x.Key != mbScanTask })
	return nil
}

// mbScan is the library scan: the task's, or that of one library scanned on
// its own. nil when the server says neither.
func mbScan(tasks mbTasks, folders mbFolders) *store.MediaScan {
	var out *store.MediaScan
	for _, t := range tasks {
		out = &store.MediaScan{}
		if t.State == "Running" || t.State == "Cancelling" {
			out.Running, out.Percent = true, percent(t.CurrentProgressPercentage)
		}
		if l := t.LastExecutionResult; l != nil {
			if at, err := time.Parse(time.RFC3339Nano, l.EndTimeUtc); err == nil && at.Year() > 1 {
				at = at.UTC()
				out.EndedAt = &at
				out.Result = map[string]string{"Completed": "ok", "Cancelled": "cancelled"}[l.Status]
				if out.Result == "" && l.Status != "" { // Failed, or Aborted: the server stopped in the middle of it
					out.Result = "failed"
				}
			}
		}
	}
	if out != nil && out.Running {
		return out
	}
	for _, d := range folders {
		if d.RefreshStatus != "Active" {
			continue
		}
		if out == nil {
			out = &store.MediaScan{}
		}
		// Several at once: the one furthest behind.
		if p := percent(d.RefreshProgress); !out.Running || *p < *out.Percent {
			out.Running, out.Percent = true, p
		}
	}
	return out
}

func percent(f float64) *int {
	n := min(max(int(f), 0), 100)
	return &n
}

// mbSessions is GET /Sessions: who is connected. Only whether each plays something is read.
type mbSessions []struct {
	NowPlayingItem *struct {
		Type string `json:"Type,omitempty"`
	} `json:"NowPlayingItem,omitempty"`
}

// mbItems is a page of GET /Items.
type mbItems struct {
	Items            []mbItem `json:"Items"`
	TotalRecordCount int      `json:"TotalRecordCount"`
}

type mbItem struct {
	ID             string `json:"Id"`
	Name           string `json:"Name" scrub:"label"`
	Type           string `json:"Type"` // Movie | Series | Episode
	ProductionYear int    `json:"ProductionYear,omitempty"`
	LocationType   string `json:"LocationType,omitempty"` // Virtual: an episode it knows of but has no file for
	SeriesID       string `json:"SeriesId,omitempty"`
	ProviderIDs    struct {
		Tmdb string `json:"Tmdb,omitempty" scrub:"guid"`
		Tvdb string `json:"Tvdb,omitempty" scrub:"guid"`
		Imdb string `json:"Imdb,omitempty" scrub:"guid"`
	} `json:"ProviderIds"`
	MediaSources []struct {
		Path string `json:"Path" scrub:"path"`
		Size int64  `json:"Size,omitempty"`
	} `json:"MediaSources,omitempty"`
}

func (x mbItem) ids() []string {
	var out []string
	for _, p := range [][2]string{{"tmdb", x.ProviderIDs.Tmdb}, {"tvdb", x.ProviderIDs.Tvdb}, {"imdb", x.ProviderIDs.Imdb}} {
		if p[1] != "" {
			out = append(out, p[0]+":"+p[1])
		}
	}
	return out
}

func (x mbItem) virtual() bool { return x.LocationType == "Virtual" }

func mbWireType(file string) any {
	switch {
	case file == "info.json":
		return &mbInfo{}
	case file == "folders.json":
		return &mbFolders{}
	case file == "sessions.json":
		return &mbSessions{}
	case file == mbTasksFile:
		return &mbTasks{}
	case strings.HasPrefix(file, "item/"), strings.HasPrefix(file, "episodes/"), strings.HasPrefix(file, "library/section-"):
		return &mbItems{}
	}
	return nil
}

// --- reading ---

func mbBase(kind string) []endpoint {
	folders := "/Library/VirtualFolders"
	if kind == config.MediaEmby {
		folders += "/Query" // Emby 4.10 has no plain list any more
	}
	return []endpoint{{"info.json", "/System/Info"}, {"folders.json", folders}, {"sessions.json", "/Sessions"},
		{mbTasksFile, "/ScheduledTasks"}}
}

// mbItemID is an item's ID in one spelling (Jellyfin writes it with and
// without dashes), "" when it isn't one.
func mbItemID(id string) string {
	id = strings.ToLower(strings.ReplaceAll(id, "-", ""))
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'z') {
			return ""
		}
	}
	return id
}

// mbLookup reads a requested item: the movie with its files, or some of the
// show's episodes (the show itself doesn't say whether it has any).
func mbLookup(r Request) endpoint {
	if r.Type == "tv" {
		q := url.Values{"ParentId": {r.ServerItem}, "Recursive": {"true"}, "IncludeItemTypes": {"Episode"}, "Fields": {"MediaSources"},
			"EnableImages": {"false"},
			"Limit":        {strconv.Itoa(mbEpisodes)}}
		return endpoint{"episodes/" + r.ServerItem + ".json", "/Items?" + q.Encode()}
	}
	q := url.Values{"Ids": {r.ServerItem}, "Fields": {"MediaSources"}, "EnableImages": {"false"}}
	return endpoint{"item/" + r.ServerItem + ".json", "/Items?" + q.Encode()}
}

// mbFields is what a library page asks for beyond the basics. Emby leaves the
// year out unless asked (seen on 4.10); Jellyfin always sends it.
func mbFields(kind, typ string) string {
	fields := "ProviderIds"
	if typ != "Series" {
		fields += ",MediaSources"
	}
	if kind == config.MediaEmby {
		fields += ",ProductionYear"
	}
	return fields
}

// mbLibrary pages through each movie and TV library: movies; or shows and then every episode.
func (f *Fetcher) mbLibrary(ctx context.Context, s *Source, w *raw, sections []store.MediaSection) error {
	if _, ok := f.fetched(w, s.Name+"/folders.json"); !ok {
		return fmt.Errorf("the list of libraries wasn't read")
	}
	for _, sec := range sections {
		types := []string{"Movie"}
		if sec.Type == "show" {
			types = []string{"Series", "Episode"}
		}
		for _, typ := range types {
			for page := 0; ; page++ {
				if page == mbMaxPages {
					return fmt.Errorf("library %s has more than %d items", sec.Key, mbPage*mbMaxPages)
				}
				file := fmt.Sprintf("library/section-%s-%s-%03d.json", sec.Key, typ, page)
				q := url.Values{"ParentId": {sec.Key}, "Recursive": {"true"}, "IncludeItemTypes": {typ}, "Fields": {mbFields(s.Kind, typ)},
					"SortBy": {"SortName"}, "SortOrder": {"Ascending"}, "EnableImages": {"false"},
					// A movie in a collection is listed as itself, not folded into the collection.
					"CollapseBoxSetItems": {"false"}, "GroupItemsIntoCollections": {"false"},
					"StartIndex": {strconv.Itoa(page * mbPage)}, "Limit": {strconv.Itoa(mbPage)}}
				if err := f.getWith(ctx, s.slow, s, w, file, "/Items?"+q.Encode()); err != nil {
					return err
				}
				b, _ := f.fetched(w, s.Name+"/"+file)
				var v mbItems
				if err := json.Unmarshal(b, &v); err != nil {
					return err
				}
				if len(v.Items) == 0 || page*mbPage+len(v.Items) >= v.TotalRecordCount {
					break
				}
			}
		}
	}
	return nil
}

// --- parsing ---

// slashes writes a path of a Windows server with the separator every other path here has.
func slashes(p string) string {
	if strings.Contains(p, "/") {
		return p
	}
	return strings.ReplaceAll(p, `\`, "/")
}

func (s *Snapshot) parseMediaBrowser(st *AppState, f map[string][]byte) error {
	if err := decode(f, "info.json", &mbInfo{}, func(v *mbInfo) {
		st.Version = v.Version
		s.p.machine[st.Name] = v.ID
		if v.HasPendingRestart {
			st.Issues = append(st.Issues, Issue{Level: "info", Source: playerName(st.Kind), Message: "it needs a restart to finish a change"})
		}
	}); err != nil {
		return err
	}
	if st.Version == "" { // another app's page, or a proxy's
		return fmt.Errorf("that address doesn't answer as %s", playerName(st.Kind))
	}
	var folders mbFolders
	if err := decode(f, "folders.json", &mbFolders{}, func(v *mbFolders) {
		folders = *v
		st.Stats = append(st.Stats, Stat{Label: "libraries", Value: strconv.Itoa(len(*v))})
		for _, d := range *v {
			var types []string
			switch d.CollectionType {
			case "movies":
				types = []string{"movie"}
			case "tvshows":
				types = []string{"show"}
			case "", "mixed": // holds both: read as one library of each
				types = []string{"movie", "show"}
			}
			var roots []string
			for _, l := range d.Locations {
				roots = append(roots, strings.TrimSuffix(slashes(l), "/"))
			}
			st.Roots = append(st.Roots, roots...)
			if d.CollectionType == "music" {
				st.Folders.Music = append(st.Folders.Music, roots...)
			}
			if d.ItemID == "" {
				continue
			}
			for _, t := range types {
				sec := store.MediaSection{Key: d.ItemID, Title: d.Name, Type: t, Roots: roots}
				s.p.sections[st.Name] = append(s.p.sections[st.Name], sec)
				st.Folders.Sections = append(st.Folders.Sections, sec)
			}
		}
	}); err != nil {
		return err
	}
	var tasks mbTasks
	if err := decode(f, mbTasksFile, &mbTasks{}, func(v *mbTasks) { tasks = *v }); err != nil {
		return err
	}
	st.Scan = mbScan(tasks, folders)
	if err := decode(f, "sessions.json", &mbSessions{}, func(v *mbSessions) {
		playing := 0
		for _, x := range *v {
			if x.NowPlayingItem != nil {
				playing++
			}
		}
		st.Stats = append(st.Stats, Stat{Label: "playing", Value: strconv.Itoa(playing)})
	}); err != nil {
		return err
	}
	for name, b := range f {
		dir, id, _ := strings.Cut(strings.TrimSuffix(name, ".json"), "/")
		if dir != "item" && dir != "episodes" {
			continue
		}
		var v mbItems
		if err := json.Unmarshal(b, &v); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		it := PlexItem{App: st.Name, Key: id, Type: map[string]string{"item": "movie", "episodes": "show"}[dir]}
		for _, x := range v.Items {
			if x.virtual() {
				continue
			}
			if dir == "episodes" && len(x.MediaSources) > 0 {
				it.Episodes++
			}
			for _, m := range x.MediaSources {
				it.Files = append(it.Files, slashes(m.Path))
			}
		}
		it.Playable = len(it.Files) > 0 || it.Episodes > 0
		s.PlexItems[mbKey(id)] = it
	}
	return nil
}

// mbKey keeps an Emby / Jellyfin item apart from a Plex one: both may be plain numbers.
func mbKey(id string) string { return "mb:" + id }

// mediaBrowserItems builds each library's movies and shows, as plexItems does.
func mediaBrowserItems(f map[string][]byte, sections []store.MediaSection) (items []store.MediaItem, read bool, err error) {
	for _, sec := range sections {
		pages := func(typ string) ([]mbItem, error) {
			var out []mbItem
			seen := map[string]bool{} // the library may change between two pages
			for page := 0; ; page++ {
				name := fmt.Sprintf("library/section-%s-%s-%03d.json", sec.Key, typ, page)
				b, ok := f[name]
				if !ok {
					return out, nil
				}
				read = true
				var v mbItems
				if err := json.Unmarshal(b, &v); err != nil {
					return nil, fmt.Errorf("%s: %w", name, err)
				}
				for _, x := range v.Items {
					if !seen[x.ID] && !x.virtual() {
						seen[x.ID] = true
						out = append(out, x)
					}
				}
			}
		}
		typ := "Movie"
		if sec.Type == "show" {
			typ = "Series"
		}
		list, err := pages(typ)
		if err != nil {
			return nil, false, err
		}
		shows := map[string]int{} // series ID → index in items
		for _, x := range list {
			it := store.MediaItem{Section: sec.Key, Type: sec.Type, Title: x.Name, Year: x.ProductionYear, Root: sec.Title, IDs: x.ids()}
			for _, m := range x.MediaSources {
				it.Files++
				it.Size += m.Size
				if rel := inSection(slashes(m.Path), sec); rel != "" {
					it.Paths = append(it.Paths, rel)
				}
			}
			shows[x.ID] = len(items)
			items = append(items, it)
		}
		if sec.Type != "show" {
			continue
		}
		episodes, err := pages("Episode")
		if err != nil {
			return nil, false, err
		}
		counted := map[string]bool{} // a file holding two episodes counts its size once
		for _, e := range episodes {
			i, ok := shows[e.SeriesID]
			if !ok || len(e.MediaSources) == 0 {
				continue
			}
			items[i].Files++
			for _, m := range e.MediaSources {
				if !counted[m.Path] {
					counted[m.Path] = true
					items[i].Size += m.Size
				}
				folder, _, nested := strings.Cut(inSection(slashes(m.Path), sec), "/")
				if nested && !slices.Contains(items[i].Paths, folder) {
					items[i].Paths = append(items[i].Paths, folder)
				}
			}
		}
	}
	return items, read, nil
}
