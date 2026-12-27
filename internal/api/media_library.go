package api

// The Media page's libraries (decision 0046): what Sonarr, Radarr and Plex
// hold, how they differ, the torrents by state, and the NAS datasets that hold
// it all; and the page's settings.

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/media"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// mediaListCap bounds each list of differences in one answer.
const mediaListCap = 300

// mediaIntervals are how often libraries can be read, in minutes.
var mediaIntervals = []int{5, store.DefaultLibraryMinutes, 60, 360, 1440}

// MediaLibraryApp is one app's library: when it was read, and what it holds.
type MediaLibraryApp struct {
	Name    string     `json:"name"`
	Kind    string     `json:"kind"`
	ReadAt  *time.Time `json:"read_at,omitempty"`
	Error   string     `json:"error,omitempty"` // why the last read failed
	TriedAt *time.Time `json:"tried_at,omitempty"`
	// Movies / Shows are set for what the app holds (Plex: over the libraries
	// compared).
	Movies *media.Totals `json:"movies,omitempty"`
	Shows  *media.Totals `json:"shows,omitempty"`
	Music  *media.Totals `json:"music,omitempty"` // artists (Lidarr)
	// Books: authors with their books as episodes (Chaptarr), or the books themselves (Audiobookshelf).
	Books *media.Totals `json:"books,omitempty"`
	// Scan: a media server's library scan. While it runs, titles it hasn't reached look missing.
	Scan *store.MediaScan `json:"scan,omitempty"`
}

// MediaSectionDTO is one library of a media server (Plex, Emby, Jellyfin, Tofa).
type MediaSectionDTO struct {
	App      string       `json:"app"`
	ID       string       `json:"id"` // "<app>/<key>", as settings name it
	Title    string       `json:"title"`
	Type     string       `json:"type"`
	Compared bool         `json:"compared"`
	Totals   media.Totals `json:"totals"`
}

// MediaDownloadsDTO is one download client's torrents (SABnzbd: its queue).
type MediaDownloadsDTO struct {
	App      string              `json:"app"`
	Kind     string              `json:"kind"`
	Torrents store.MediaTorrents `json:"torrents"`
}

// MediaComparisonDTO is a comparison with its lists capped; More counts what
// was left out of each.
type MediaComparisonDTO struct {
	media.Comparison
	More map[string]int `json:"more"`
}

// MediaAreaDTO is a NAS dataset, share or volume.
type MediaAreaDTO struct {
	model.StorageArea
	ID         string `json:"key"`
	DeviceName string `json:"device_name,omitempty"`
}

// MediaPickDTO is one area a category is kept in.
type MediaPickDTO struct {
	Key string `json:"key"`
	// Inside: the files are in a folder inside it. Nested: inside another
	// counted area. Counted: its size is part of the category's total.
	Inside  bool   `json:"inside"`
	Nested  bool   `json:"nested"`
	Counted bool   `json:"counted"`
	Why     string `json:"why,omitempty"`
}

// MediaStorageDTO is where one category is kept.
type MediaStorageDTO struct {
	// Auto: found automatically; else the user chose.
	Auto  bool           `json:"auto"`
	Picks []MediaPickDTO `json:"picks"`
	// Gone are chosen areas the NAS no longer reports.
	Gone []string `json:"gone"`
	// Counted is how many areas make up Used and Snapshots (0: no size).
	Counted   int   `json:"counted"`
	Used      int64 `json:"used"`
	Snapshots int64 `json:"snapshots"`
	// Found automatically but not settled: folders several areas fit, and
	// folders none does.
	Ambiguous []media.StorageChoice `json:"ambiguous"`
	Unmatched []string              `json:"unmatched"`
}

// MediaLibraryDTO is GET /api/media/library.
type MediaLibraryDTO struct {
	Settings    store.MediaSettings        `json:"settings"`
	Music       bool                       `json:"music"` // an app here manages or plays music
	Books       bool                       `json:"books"` // the same for books
	Intervals   []int                      `json:"intervals"`
	Apps        []MediaLibraryApp          `json:"apps"`
	Sections    []MediaSectionDTO          `json:"sections"`
	Downloads   []MediaDownloadsDTO        `json:"downloads"`
	Comparisons []MediaComparisonDTO       `json:"comparisons"`
	Areas       []MediaAreaDTO             `json:"areas"`
	Storage     map[string]MediaStorageDTO `json:"storage"`
}

// MediaLibraryData is the slice of the store the library endpoints use.
type MediaLibraryData interface {
	MediaData
	LoadMediaLibraries(ctx context.Context) ([]store.MediaLibrary, error)
	MediaSettings(ctx context.Context) (store.MediaSettings, error)
	SetMediaSettings(ctx context.Context, m store.MediaSettings) error
	StorageAreas(ctx context.Context) ([]model.StorageArea, error)
}

// libraryStats are the figures a stage shows about what its app holds.
func libraryStats(l store.MediaLibrary) []store.MediaStat {
	if l.ReadAt.IsZero() {
		return nil
	}
	m, s := media.Sum(l, "movie", ""), media.Sum(l, "show", "")
	stat := func(label string, n int) store.MediaStat {
		return store.MediaStat{Label: label, Value: strconv.Itoa(n)}
	}
	var out []store.MediaStat
	switch l.Kind {
	case "radarr":
		out = append(out, stat("movies", m.WithFile))
	case "sonarr":
		out = append(out, stat("series", s.WithFile))
	case "lidarr":
		x := media.Sum(l, "artist", "")
		return []store.MediaStat{stat("artists", x.WithFile), stat("tracks", x.Episodes), {Label: "on disk", Value: media.Size(x.Size)}}
	case "chaptarr":
		x := media.Sum(l, "author", "")
		return []store.MediaStat{stat("authors", x.WithFile), stat("books", x.Episodes), {Label: "on disk", Value: media.Size(x.Size)}}
	case "holyarrs":
		x := media.Sum(l, "artist", "")
		out = append(out, stat("movies", m.WithFile), stat("series", s.WithFile))
		if x.Titles > 0 {
			out = append(out, stat("artists", x.WithFile))
		}
		return append(out, store.MediaStat{Label: "on disk", Value: media.Size(m.Size + s.Size + x.Size)})
	case "plex", "emby", "jellyfin", "tofa":
		out = append(out, stat("movies", m.Titles), stat("shows", s.Titles))
		if m.WithFile > 0 && m.Size == 0 || s.WithFile > 0 && s.Size == 0 {
			return out // it doesn't say how large they are
		}
	default:
		return nil
	}
	return append(out, store.MediaStat{Label: "on disk", Value: media.Size(m.Size + s.Size)})
}

// mediaFigures are what the stage cards add to an app's own reading: what
// each library holds, and the downloads on the NAS. A failure leaves them out.
func (s *server) mediaFigures(ctx context.Context, apps []store.MediaApp) (map[string][]store.MediaStat, *MediaAppNAS) {
	figures := map[string][]store.MediaStat{}
	ld, ok := s.data.(MediaLibraryData)
	if !ok {
		return figures, nil
	}
	set, err := ld.MediaSettings(ctx)
	var libs []store.MediaLibrary
	var areas []model.StorageArea
	if err == nil && !set.LibraryOff {
		libs, err = ld.LoadMediaLibraries(ctx)
	}
	if err == nil {
		areas, err = ld.StorageAreas(ctx)
	}
	if err != nil {
		s.log.Warn("api: media: stage figures", "err", err)
		return figures, nil
	}
	for _, l := range libs {
		figures[l.App] = libraryStats(l)
	}
	if len(areas) == 0 {
		return figures, nil
	}
	found := media.FindStorage(areas, apps, set.SkipSections)[media.StoreDownloads]
	x := storageOf(set.Storage[media.StoreDownloads], found, areas)
	names := map[string]string{}
	for _, a := range areas {
		names[a.Key()] = a.Name
	}
	nas := &MediaAppNAS{Areas: []string{}, Within: []string{}, Used: x.Used, Snapshots: x.Snapshots}
	for _, p := range x.Picks {
		switch {
		case p.Counted:
			nas.Areas = append(nas.Areas, names[p.Key])
		case !p.Nested:
			nas.Within = append(nas.Within, names[p.Key])
		}
	}
	return figures, nas
}

// storageOf is where a category is kept: the user's choice when there is one
// (chosen non-nil), else what was found. Areas holding only a folder of it,
// areas without a size and areas inside a counted one aren't added up.
func storageOf(chosen []string, found media.StorageFound, areas []model.StorageArea) MediaStorageDTO {
	x := MediaStorageDTO{Auto: chosen == nil, Picks: []MediaPickDTO{}, Gone: []string{},
		Ambiguous: []media.StorageChoice{}, Unmatched: []string{}}
	byKey := map[string]model.StorageArea{}
	for _, a := range areas {
		byKey[a.Key()] = a
	}
	if x.Auto {
		for _, p := range found.Picks {
			x.Picks = append(x.Picks, MediaPickDTO{Key: p.Key, Inside: p.Inside, Why: p.Why})
		}
		x.Ambiguous, x.Unmatched = nonNil(found.Ambiguous), nonNil(found.Unmatched)
	}
	for _, k := range chosen {
		if _, ok := byKey[k]; ok {
			x.Picks = append(x.Picks, MediaPickDTO{Key: k})
		} else {
			x.Gone = append(x.Gone, k)
		}
	}
	var sized []model.StorageArea
	for _, p := range x.Picks {
		if a, ok := byKey[p.Key]; ok && !p.Inside && !a.Unsized {
			sized = append(sized, a)
		}
	}
	nested := media.Nested(sized)
	for i := range x.Picks {
		p := &x.Picks[i]
		a, ok := byKey[p.Key]
		p.Nested = nested[p.Key]
		if p.Counted = ok && !p.Inside && !a.Unsized && !p.Nested; p.Counted {
			x.Counted++
			x.Used += a.Used
			x.Snapshots += a.Snapshots
		}
	}
	return x
}

func (s *server) mediaLibraryData(w http.ResponseWriter) (MediaLibraryData, bool) {
	d, ok := s.data.(MediaLibraryData)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "no media store")
	}
	return d, ok
}

// GET /api/media/library
func (s *server) mediaLibrary(w http.ResponseWriter, r *http.Request) {
	md, ok := s.mediaLibraryData(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	set, err := md.MediaSettings(ctx)
	var st *store.MediaState
	var libs []store.MediaLibrary
	var areas []model.StorageArea
	if err == nil {
		st, err = md.LoadMedia(ctx)
	}
	if err == nil {
		libs, err = md.LoadMediaLibraries(ctx)
	}
	if err == nil {
		areas, err = md.StorageAreas(ctx)
	}
	if err != nil {
		s.log.Error("api: media library", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the libraries")
		return
	}
	if set.LibraryOff {
		libs = nil
	}
	out := MediaLibraryDTO{Settings: set, Intervals: mediaIntervals, Apps: []MediaLibraryApp{}, Sections: []MediaSectionDTO{},
		Downloads: []MediaDownloadsDTO{}, Comparisons: []MediaComparisonDTO{}, Areas: []MediaAreaDTO{},
		Storage: map[string]MediaStorageDTO{}}

	byApp := map[string]store.MediaLibrary{}
	for _, l := range libs {
		byApp[l.App] = l
	}
	for _, a := range st.Apps {
		if a.Torrents != nil {
			out.Downloads = append(out.Downloads, MediaDownloadsDTO{App: a.Name, Kind: a.Kind, Torrents: *a.Torrents})
		}
		if a.Kind == "lidarr" || a.Kind == "navidrome" || a.Folders != nil && len(a.Folders.Music) > 0 {
			out.Music = true
		}
		if a.Kind == "chaptarr" || a.Kind == "audiobookshelf" {
			out.Books = true
		}
		if a.Kind == "audiobookshelf" && !set.LibraryOff && a.Folders != nil { // its counts come with every round
			books := media.Totals{}
			for _, sec := range a.Folders.Sections {
				if sec.Type == "book" {
					books.Titles, books.WithFile, books.Size = books.Titles+sec.Items, books.WithFile+sec.Items, books.Size+sec.Size
				}
			}
			out.Apps = append(out.Apps, MediaLibraryApp{Name: a.Name, Kind: a.Kind, Scan: a.Scan, Books: &books})
		}
		holy := a.Kind == "holyarrs"
		if set.LibraryOff || (!media.IsManager(a.Kind) && !media.IsPlayer(a.Kind) && !holy) {
			continue
		}
		l := byApp[a.Name]
		x := MediaLibraryApp{Name: a.Name, Kind: a.Kind, ReadAt: optTime(l.ReadAt), Error: l.Error, TriedAt: optTime(l.TriedAt), Scan: a.Scan}
		if !l.ReadAt.IsZero() {
			var movies, shows, music, books media.Totals
			for _, it := range l.Items {
				if media.IsPlayer(a.Kind) && slices.Contains(set.SkipSections, a.Name+"/"+it.Section) {
					continue
				}
				switch it.Type {
				case "show":
					shows.Add(it)
				case "artist":
					music.Add(it)
				case "author":
					books.Add(it)
				default:
					movies.Add(it)
				}
			}
			if movies.Size == 0 {
				movies.Size = media.LibrarySize(l, "movie", set.SkipSections)
			}
			if shows.Size == 0 {
				shows.Size = media.LibrarySize(l, "show", set.SkipSections)
			}
			if a.Kind == "radarr" || media.IsPlayer(a.Kind) || holy {
				x.Movies = &movies
			}
			if a.Kind == "sonarr" || media.IsPlayer(a.Kind) || holy {
				x.Shows = &shows
			}
			if a.Kind == "lidarr" || holy && music.Titles > 0 {
				x.Music = &music
			}
			if a.Kind == "chaptarr" {
				x.Books = &books
			}
			for _, sec := range l.Sections {
				id := a.Name + "/" + sec.Key
				out.Sections = append(out.Sections, MediaSectionDTO{App: a.Name, ID: id, Title: sec.Title, Type: sec.Type,
					Compared: !slices.Contains(set.SkipSections, id), Totals: media.Sum(l, sec.Type, sec.Key)})
			}
		}
		out.Apps = append(out.Apps, x)
	}
	for _, c := range media.Compare(libs, set.SkipSections) {
		d := MediaComparisonDTO{Comparison: c, More: map[string]int{}}
		for name, list := range map[string]*[]media.Entry{"missing_in_plex": &d.MissingInPlex,
			"no_file_in_arr": &d.NoFileInArr, "only_in_plex": &d.OnlyInPlex, "episodes": &d.Episodes,
			"duplicates": &d.Duplicates} {
			if n := len(*list); n > mediaListCap {
				*list, d.More[name] = (*list)[:mediaListCap], n-mediaListCap
			}
		}
		out.Comparisons = append(out.Comparisons, d)
	}

	names := s.deviceNames(ctx)
	for _, a := range areas {
		x := MediaAreaDTO{StorageArea: a, ID: a.Key()}
		if a.DeviceID != "" && names != nil {
			x.DeviceName = names(a.DeviceID)
		}
		out.Areas = append(out.Areas, x)
	}
	found := media.FindStorage(areas, st.Apps, set.SkipSections)
	for _, cat := range media.StorageCategories {
		out.Storage[cat] = storageOf(set.Storage[cat], found[cat], areas)
	}
	writeJSON(w, http.StatusOK, out)
}

// PUT /api/media/library/settings: the whole of the Media page's choices.
func (s *server) putMediaSettings(w http.ResponseWriter, r *http.Request) {
	md, ok := s.mediaLibraryData(w)
	if !ok {
		return
	}
	var in store.MediaSettings
	if !decodeStrict(w, r, &in) {
		return
	}
	bad := func(msg string) { writeError(w, http.StatusBadRequest, msg) }
	if !slices.Contains(mediaIntervals, in.LibraryMinutes) {
		bad("library_minutes: one of 5, 15, 60, 360 or 1440")
		return
	}
	if len(in.SkipSections) > 200 {
		bad("skip_sections: too many")
		return
	}
	for _, x := range in.SkipSections {
		if app, key, ok := strings.Cut(x, "/"); !ok || app == "" || key == "" || len(x) > 200 {
			bad("skip_sections: each is <app>/<library key>")
			return
		}
	}
	for cat, keys := range in.Storage {
		if !slices.Contains(media.StorageCategories, cat) {
			bad("storage: the categories are movies, tv, music, books and downloads")
			return
		}
		if len(keys) > 50 {
			bad("storage: too many areas")
			return
		}
		for _, k := range keys {
			if src, name, ok := strings.Cut(k, "|"); !ok || src == "" || name == "" || len(k) > 400 {
				bad("storage: each area is <source>|<name>")
				return
			}
		}
		if keys == nil {
			delete(in.Storage, cat) // null: find it automatically
			continue
		}
		slices.Sort(keys)
		in.Storage[cat] = slices.Compact(keys)
	}
	ctx, cancel := manualCtx(r)
	defer cancel()
	old, err := md.MediaSettings(ctx)
	if err == nil {
		err = md.SetMediaSettings(ctx, in)
	}
	if err != nil {
		s.manualError(w, "save the settings", err)
		return
	}
	// A change to the reading itself applies now, not at the next due time.
	if s.mediaSet != nil && !in.LibraryOff && (old.LibraryOff || old.LibraryMinutes != in.LibraryMinutes) {
		s.mediaSet.Refresh()
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/media/library/read: read every library now.
func (s *server) readMediaLibrary(w http.ResponseWriter, _ *http.Request) {
	m, ok := s.mediaSetup(w)
	if !ok {
		return
	}
	m.Refresh()
	w.WriteHeader(http.StatusAccepted)
}
