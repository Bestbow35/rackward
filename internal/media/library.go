package media

// Libraries (decision 0046): what Radarr, Sonarr and the media server hold, item by item,
// so the three can be counted, sized and compared; and qBittorrent's torrents
// by state.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/safe"
	"github.com/Bestbow35/rackward/internal/store"
)

const (
	libraryRequestTimeout = time.Minute      // one request for a whole list
	libraryTimeout        = 90 * time.Second // every library of one round
	plexPage              = 500              // items per Plex request
	plexMaxPages          = 400              // 200 000 items: beyond that something is wrong
	libraryError          = "library/error.txt"
)

// hasLibrary: apps of this kind hold a library Rackward reads.
func hasLibrary(kind string) bool { return IsManager(kind) || IsPlayer(kind) || kind == "holyarrs" }

// managerKinds find titles, have them downloaded and put them in their folder.
var managerKinds = []string{"sonarr", "radarr", "lidarr", "chaptarr"}

// IsManager: the kind is Sonarr, Radarr, Lidarr or Chaptarr. HolyArrs does their work and has another API (decision 0153).
func IsManager(kind string) bool { return slices.Contains(managerKinds, kind) }

// libraries reads the whole library of each app in f.Library that answered.
// An app's library is read completely or not at all: a part missing would show
// titles as missing that aren't, so the failure is recorded instead.
func (f *Fetcher) libraries(ctx context.Context, snap *Snapshot, w *raw) {
	ctx, cancel := context.WithTimeout(ctx, libraryTimeout)
	defer cancel()
	var wg safe.Group
	for _, s := range f.Sources {
		a := snap.app(s.Name)
		if !f.Library[s.Name] || !hasLibrary(s.Kind) || a == nil || !a.Up {
			continue
		}
		sections := snap.p.sections[s.Name]
		wg.Go(func() {
			var err error
			switch s.Kind {
			case "radarr":
				err = f.getWith(ctx, s.slow, s, w, "library/movie.json", "/api/v3/movie")
			case "sonarr":
				err = f.getWith(ctx, s.slow, s, w, "library/series.json", "/api/v3/series")
			case "lidarr":
				err = f.getWith(ctx, s.slow, s, w, "library/artist.json", "/api/v1/artist")
			case "chaptarr":
				err = f.getWith(ctx, s.slow, s, w, "library/author.json", "/api/v1/author")
			case "plex":
				err = f.plexLibrary(ctx, s, w, sections)
			case "emby", "jellyfin":
				err = f.mbLibrary(ctx, s, w, sections)
			case "tofa":
				err = f.tofaLibrary(ctx, s, w, sections)
			case "holyarrs":
				err = f.getWith(ctx, s.slow, s, w, holyTitlesFile, "/api/v1/titles")
			}
			if err != nil {
				w.put(s.Name+"/"+libraryError, []byte(err.Error()))
			}
		})
	}
	wg.Wait()
}

// plexLibrary pages through each movie and TV library: movies; or shows and
// then every episode (their files and sizes).
func (f *Fetcher) plexLibrary(ctx context.Context, s *Source, w *raw, sections []store.MediaSection) error {
	if _, ok := f.fetched(w, s.Name+"/sections.json"); !ok {
		return fmt.Errorf("the list of libraries wasn't read")
	}
	for _, sec := range sections {
		types := []int{1} // movies
		if sec.Type == "show" {
			types = []int{2, 4} // shows, episodes
		}
		for _, typ := range types {
			for page := 0; ; page++ {
				if page == plexMaxPages {
					return fmt.Errorf("library %s has more than %d items", sec.Key, plexPage*plexMaxPages)
				}
				file := fmt.Sprintf("library/section-%s-%d-%03d.json", sec.Key, typ, page)
				q := url.Values{"type": {strconv.Itoa(typ)}, "includeGuids": {"1"},
					"X-Plex-Container-Start": {strconv.Itoa(page * plexPage)},
					"X-Plex-Container-Size":  {strconv.Itoa(plexPage)}}
				if err := f.getWith(ctx, s.slow, s, w, file,
					"/library/sections/"+url.PathEscape(sec.Key)+"/all?"+q.Encode()); err != nil {
					return err
				}
				b, _ := f.fetched(w, s.Name+"/"+file)
				var v plexList
				if err := json.Unmarshal(b, &v); err != nil {
					return err
				}
				c := v.MediaContainer
				if len(c.Metadata) == 0 || page*plexPage+len(c.Metadata) >= c.TotalSize {
					break
				}
			}
		}
	}
	return nil
}

func (f *Fetcher) fetched(w *raw, name string) ([]byte, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	b, ok := w.r[name]
	return b, ok
}

// parseLibrary adds an app's library to the snapshot, when this recording has
// one. A part that can't be read makes the whole library a failed read.
func (s *Snapshot) parseLibrary(st *AppState, f map[string][]byte) {
	if !hasLibrary(st.Kind) {
		return
	}
	lib := store.MediaLibrary{App: st.Name, Kind: st.Kind, TriedAt: s.At}
	if e, ok := f[libraryError]; ok {
		lib.Error = string(e)
		s.Libraries = append(s.Libraries, lib)
		return
	}
	var err error
	read := false
	switch st.Kind {
	case "radarr":
		err = decode(f, "library/movie.json", &radarrLibrary{}, func(v *radarrLibrary) { lib.Items, read = movies(*v), true })
	case "sonarr":
		err = decode(f, "library/series.json", &sonarrLibrary{}, func(v *sonarrLibrary) { lib.Items, read = series(*v), true })
	case "lidarr":
		err = decode(f, "library/artist.json", &lidarrLibrary{}, func(v *lidarrLibrary) { lib.Items, read = artists(*v), true })
	case "chaptarr":
		err = decode(f, "library/author.json", &chaptarrLibrary{}, func(v *chaptarrLibrary) { lib.Items, read = authors(*v), true })
	case "plex":
		lib.Sections = s.p.sections[st.Name]
		lib.Items, read, err = plexItems(f, lib.Sections)
	case "emby", "jellyfin":
		lib.Sections = s.p.sections[st.Name]
		lib.Items, read, err = mediaBrowserItems(f, lib.Sections)
	case "tofa":
		lib.Sections = s.p.sections[st.Name]
		lib.Items, read, err = tofaItems(f, lib.Sections)
	case "holyarrs":
		lib.Items, read, err = holyItems(f)
	}
	switch {
	case err != nil:
		lib.Error, lib.Items = err.Error(), nil
	case !read:
		return // not read this round
	default:
		lib.ReadAt = s.At
	}
	s.Libraries = append(s.Libraries, lib)
}

func ids(tmdb, tvdb int, imdb string) []string {
	var out []string
	if tmdb > 0 {
		out = append(out, "tmdb:"+strconv.Itoa(tmdb))
	}
	if tvdb > 0 {
		out = append(out, "tvdb:"+strconv.Itoa(tvdb))
	}
	if imdb != "" {
		out = append(out, "imdb:"+imdb)
	}
	return out
}

func movies(v radarrLibrary) []store.MediaItem {
	out := make([]store.MediaItem, 0, len(v))
	for _, m := range v {
		it := store.MediaItem{Type: "movie", Title: m.Title, Year: m.Year, IDs: ids(m.TmdbID, 0, m.ImdbID),
			Root: strings.TrimSuffix(m.RootFolderPath, "/"), Size: m.SizeOnDisk, Monitor: m.Monitored, Released: m.IsAvailable}
		if it.Size == 0 && m.Statistics != nil {
			it.Size = m.Statistics.SizeOnDisk
		}
		if m.HasFile {
			it.Files = 1
			if m.MovieFile != nil && m.MovieFile.RelativePath != "" {
				if folder := relTo(m.Path, it.Root); folder != "" {
					it.Paths = []string{path.Join(folder, m.MovieFile.RelativePath)}
				}
			}
		}
		out = append(out, it)
	}
	return out
}

func series(v sonarrLibrary) []store.MediaItem {
	out := make([]store.MediaItem, 0, len(v))
	for _, x := range v {
		it := store.MediaItem{Type: "show", Title: x.Title, Year: x.Year, IDs: ids(x.TmdbID, x.TvdbID, x.ImdbID),
			Root: strings.TrimSuffix(x.RootFolderPath, "/"), Size: x.Statistics.SizeOnDisk, Monitor: x.Monitored,
			Files: x.Statistics.EpisodeFileCount, Episodes: x.Statistics.EpisodeCount,
			Released: x.Statistics.EpisodeCount > 0}
		if folder := relTo(x.Path, it.Root); folder != "" {
			it.Paths = []string{folder}
		}
		out = append(out, it)
	}
	return out
}

// artists: an artist's tracks count as a series' episodes do.
func artists(v lidarrLibrary) []store.MediaItem {
	out := make([]store.MediaItem, 0, len(v))
	for _, x := range v {
		it := store.MediaItem{Type: "artist", Title: x.ArtistName, Root: strings.TrimSuffix(x.RootFolderPath, "/"), Size: x.Statistics.SizeOnDisk,
			Monitor: x.Monitored, Files: x.Statistics.TrackFileCount, Episodes: x.Statistics.TrackCount, Released: x.Statistics.TrackCount > 0}
		if x.ForeignArtistID != "" {
			it.IDs = []string{"mbid:" + x.ForeignArtistID}
		}
		if folder := relTo(x.Path, it.Root); folder != "" {
			it.Paths = []string{folder}
		}
		out = append(out, it)
	}
	return out
}

// authors: an author's books count as a series' episodes do.
func authors(v chaptarrLibrary) []store.MediaItem {
	out := make([]store.MediaItem, 0, len(v))
	for _, x := range v {
		it := store.MediaItem{Type: "author", Title: x.AuthorName, Root: strings.TrimSuffix(x.RootFolderPath, "/"), Size: x.Statistics.SizeOnDisk,
			Monitor: x.Monitored, Files: x.Statistics.AvailableBookCount, Episodes: x.Statistics.BookCount, Released: x.Statistics.BookCount > 0}
		if x.ForeignAuthorID != "" {
			it.IDs = []string{"author:" + x.ForeignAuthorID}
		}
		out = append(out, it)
	}
	return out
}

// plexItems builds each library's movies and shows. read is false when this
// recording has no library pages at all.
func plexItems(f map[string][]byte, sections []store.MediaSection) (items []store.MediaItem, read bool, err error) {
	var names []string
	for name := range f {
		if strings.HasPrefix(name, "library/section-") {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil, false, nil
	}
	slices.Sort(names)
	for _, sec := range sections {
		pages := func(typ int) []plexList {
			var out []plexList
			for _, name := range names {
				if !strings.HasPrefix(name, fmt.Sprintf("library/section-%s-%d-", sec.Key, typ)) {
					continue
				}
				var v plexList
				if e := json.Unmarshal(f[name], &v); e != nil {
					err = fmt.Errorf("%s: %w", name, e)
					return nil
				}
				out = append(out, v)
			}
			return out
		}
		typ := 1
		if sec.Type == "show" {
			typ = 2
		}
		shows := map[string]int{} // rating key → index in items
		for _, p := range pages(typ) {
			for _, m := range p.MediaContainer.Metadata {
				it := store.MediaItem{Section: sec.Key, Type: sec.Type, Title: m.Title, Year: m.Year, Root: sec.Title}
				for _, g := range m.GUIDs {
					if provider, id, ok := strings.Cut(g.ID, "://"); ok && id != "" {
						it.IDs = append(it.IDs, provider+":"+id)
					}
				}
				for _, v := range m.Media {
					it.Files++
					for _, part := range v.Part {
						it.Size += part.Size
						if rel := inSection(part.File, sec); rel != "" {
							it.Paths = append(it.Paths, rel)
						}
					}
				}
				shows[m.RatingKey] = len(items)
				items = append(items, it)
			}
		}
		if sec.Type != "show" {
			continue
		}
		seen := map[string]bool{} // a file holding two episodes counts its size once
		for _, p := range pages(4) {
			for _, e := range p.MediaContainer.Metadata {
				i, ok := shows[e.GrandparentRatingKey]
				if !ok || len(e.Media) == 0 {
					continue
				}
				items[i].Files++
				for _, v := range e.Media {
					for _, part := range v.Part {
						if !seen[part.File] {
							seen[part.File] = true
							items[i].Size += part.Size
						}
						folder, _, nested := strings.Cut(inSection(part.File, sec), "/")
						if nested && !slices.Contains(items[i].Paths, folder) {
							items[i].Paths = append(items[i].Paths, folder)
						}
					}
				}
			}
		}
	}
	if err != nil {
		return nil, false, err
	}
	return items, true, nil
}

// inSection is file relative to the library folder it is in ("" if none).
func inSection(file string, sec store.MediaSection) string {
	for _, root := range sec.Roots {
		if rel := relTo(file, root); rel != "" {
			return rel
		}
	}
	return ""
}

// countTorrents sorts torrents into states. qBittorrent 5 calls "paused"
// "stopped".
func countTorrents(v qbitTorrents) *store.MediaTorrents {
	t := &store.MediaTorrents{}
	for _, x := range v {
		t.Total++
		switch x.State {
		case "downloading", "forcedDL":
			t.Downloading++
		case "stalledDL":
			t.Stalled++
		case "metaDL", "forcedMetaDL":
			t.Metadata++
		case "uploading", "stalledUP", "forcedUP":
			t.Seeding++
		case "queuedDL", "queuedUP":
			t.Queued++
		case "pausedDL", "pausedUP", "stoppedDL", "stoppedUP":
			t.Stopped++
		case "checkingDL", "checkingUP", "checkingResumeData", "allocating", "moving":
			t.Checking++
		case "error", "missingFiles":
			t.Errored++
		default:
			t.Other++
		}
		t.Size += x.Size
		t.Done += x.Completed
		if x.Progress >= 1 {
			t.Completed++
			t.CompletedSize += x.Completed
		}
	}
	return t
}

// savePaths are the folders torrents are saved in.
func savePaths(v qbitTorrents) []string {
	var out []string
	for _, x := range v {
		if p := strings.TrimRight(x.SavePath, `/\`); p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}
