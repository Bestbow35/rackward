package media

// Comparing what Sonarr and Radarr hold with what Plex has (decision 0046).
// Pure. Titles are matched by the catalogue IDs both sides carry (TMDB, TVDB,
// IMDb), else by the same file (movies) or folder (series) under their root
// folders. Never by title. "Plex" in the names here and in the API stands for
// whichever media server is compared: Emby, Jellyfin and Tofa too (decisions 0089, 0126).

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

// Entry is one title that differs.
type Entry struct {
	Title string `json:"title"`
	Year  int    `json:"year,omitempty"`
	// App has it; Where is its root folder (Sonarr/Radarr) or library (Plex).
	App   string `json:"app"`
	Where string `json:"where,omitempty"`
	// Arr and Plex: episodes with a file on each side (series).
	Arr  int `json:"arr,omitempty"`
	Plex int `json:"plex,omitempty"`
}

// Comparison is one Plex server against every Radarr (movies) or every Sonarr
// (series).
type Comparison struct {
	Type     string   `json:"type"` // movie | show
	Plex     string   `json:"plex"`
	Arrs     []string `json:"arrs"`
	Sections []string `json:"sections"` // the Plex libraries compared
	// ArrHas / PlexHas: titles with at least one file on each side.
	ArrHas  int `json:"arr_has"`
	PlexHas int `json:"plex_has"`
	Matched int `json:"matched"` // of ArrHas, found in Plex

	MissingInPlex []Entry `json:"missing_in_plex"` // downloaded, not in Plex
	NoFileInArr   []Entry `json:"no_file_in_arr"`  // in Plex; Sonarr/Radarr says there is no file
	OnlyInPlex    []Entry `json:"only_in_plex"`    // Sonarr/Radarr doesn't know it
	Episodes      []Entry `json:"episodes"`        // both have it, with different episode counts
	Duplicates    []Entry `json:"duplicates"`      // listed twice in one Plex library

	// ReadAt: the older of the two sides' readings.
	ReadAt time.Time `json:"read_at"`
}

// Compare compares every Plex library that was read, except the skipped ones
// ("<app>/<section key>"), with the Sonarrs and Radarrs that were read. HolyArrs is both.
func Compare(libs []store.MediaLibrary, skip []string) []Comparison {
	var out []Comparison
	for _, typ := range []struct{ item, arr string }{{"movie", "radarr"}, {"show", "sonarr"}} {
		var arrs []store.MediaLibrary
		for _, l := range libs {
			fetches := l.Kind == typ.arr
			if l.Kind == "holyarrs" { // one list for all it holds
				l.Items = slices.DeleteFunc(slices.Clone(l.Items), func(it store.MediaItem) bool { return it.Type != typ.item })
				fetches = len(l.Items) > 0
			}
			if fetches && !l.ReadAt.IsZero() {
				arrs = append(arrs, l)
			}
		}
		if len(arrs) == 0 {
			continue
		}
		for _, p := range libs {
			if !IsPlayer(p.Kind) || p.ReadAt.IsZero() {
				continue
			}
			if c, ok := compare(typ.item, p, arrs, skip); ok {
				out = append(out, c)
			}
		}
	}
	return out
}

func compare(typ string, plex store.MediaLibrary, arrs []store.MediaLibrary, skip []string) (Comparison, bool) {
	c := Comparison{Type: typ, Plex: plex.App, ReadAt: plex.ReadAt, Arrs: []string{}, Sections: []string{},
		MissingInPlex: []Entry{}, NoFileInArr: []Entry{}, OnlyInPlex: []Entry{}, Episodes: []Entry{}, Duplicates: []Entry{}}
	in := map[string]string{} // compared section key → title
	for _, s := range plex.Sections {
		if s.Type == typ && !slices.Contains(skip, plex.App+"/"+s.Key) {
			in[s.Key] = s.Title
			c.Sections = append(c.Sections, s.Title)
		}
	}
	if len(in) == 0 {
		return c, false
	}
	var items []store.MediaItem
	byID, byPath := map[string][]int{}, map[string][]int{}
	listed := map[string]bool{} // "<section>|<id>" → seen
	for _, it := range plex.Items {
		if _, ok := in[it.Section]; !ok || it.Type != typ {
			continue
		}
		i := len(items)
		items = append(items, it)
		dup := false
		for _, id := range it.IDs {
			byID[id] = append(byID[id], i)
			if listed[it.Section+"|"+id] {
				dup = true
			}
			listed[it.Section+"|"+id] = true
		}
		if dup {
			c.Duplicates = append(c.Duplicates, Entry{Title: it.Title, Year: it.Year, App: plex.App, Where: in[it.Section]})
		}
		for _, p := range it.Paths {
			byPath[p] = append(byPath[p], i)
		}
		if it.Files > 0 {
			c.PlexHas++
		}
	}
	known := make([]bool, len(items))   // some Sonarr/Radarr lists it
	hasFile := make([]bool, len(items)) // … with a file
	for _, a := range arrs {
		c.Arrs = append(c.Arrs, a.App)
		if a.ReadAt.Before(c.ReadAt) {
			c.ReadAt = a.ReadAt
		}
		for _, it := range a.Items {
			var match []int
			for _, id := range it.IDs {
				match = append(match, byID[id]...)
			}
			if len(match) == 0 {
				for _, p := range it.Paths {
					match = append(match, byPath[p]...)
				}
			}
			slices.Sort(match)
			match = slices.Compact(match)
			e := Entry{Title: it.Title, Year: it.Year, App: a.App, Where: it.Root, Arr: it.Files}
			// Episodes in Plex: split over libraries they add up; listed twice
			// in one, the larger counts.
			per := map[string]int{}
			for _, i := range match {
				known[i] = true
				if it.Files > 0 {
					hasFile[i] = true
				}
				per[items[i].Section] = max(per[items[i].Section], items[i].Files)
			}
			for _, n := range per {
				e.Plex += n
			}
			if it.Files > 0 {
				c.ArrHas++
			}
			switch {
			case it.Files > 0 && e.Plex == 0:
				c.MissingInPlex = append(c.MissingInPlex, e)
			case it.Files > 0:
				c.Matched++
				if typ == "show" && e.Plex != it.Files {
					c.Episodes = append(c.Episodes, e)
				}
			}
		}
	}
	// Plex titles whose Sonarr/Radarr entry has no file (judged over every
	// instance: one having it is enough).
	for i, it := range items {
		if it.Files == 0 {
			continue
		}
		e := Entry{Title: it.Title, Year: it.Year, App: plex.App, Where: in[it.Section]}
		if typ == "show" {
			e.Plex = it.Files
		}
		switch {
		case !known[i]:
			c.OnlyInPlex = append(c.OnlyInPlex, e)
		case !hasFile[i]:
			c.NoFileInArr = append(c.NoFileInArr, e)
		}
	}
	for _, l := range [][]Entry{c.MissingInPlex, c.NoFileInArr, c.OnlyInPlex, c.Episodes, c.Duplicates} {
		slices.SortStableFunc(l, func(a, b Entry) int {
			return cmp.Or(strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)), cmp.Compare(a.Year, b.Year),
				strings.Compare(a.App, b.App))
		})
	}
	return c, true
}

// Totals is how much of one type (movie | show | artist) an app holds.
type Totals struct {
	Titles   int   `json:"titles"`    // everything listed
	WithFile int   `json:"with_file"` // with at least one file
	Missing  int   `json:"missing"`   // monitored and out, but not (completely) downloaded
	Episodes int   `json:"episodes"`  // episodes (an artist: tracks, an author: books) with a file
	Wanted   int   `json:"wanted"`    // episodes aired and monitored (Sonarr)
	Size     int64 `json:"size"`
}

// Add counts an item.
func (t *Totals) Add(it store.MediaItem) {
	t.Titles++
	t.Size += it.Size
	if it.Files > 0 {
		t.WithFile++
	}
	if it.Type == "show" || it.Type == "artist" || it.Type == "author" {
		t.Episodes += it.Files
		t.Wanted += it.Episodes
		if it.Monitor && it.Files < it.Episodes {
			t.Missing++
		}
	} else if it.Monitor && it.Released && it.Files == 0 {
		t.Missing++
	}
}

// Sum is the totals of a library's items of one type, in one Plex section
// when section is set.
func Sum(l store.MediaLibrary, typ, section string) Totals {
	var t Totals
	for _, it := range l.Items {
		if it.Type == typ && (section == "" || it.Section == section) {
			t.Add(it)
		}
	}
	if t.Size == 0 {
		t.Size = sectionsSize(l, typ, func(key string) bool { return section == "" || key == section })
	}
	return t
}

// LibrarySize is how much the compared libraries of a type take, for a server
// that gives a size per library and not per title (Tofa, decision 0126). 0 when
// it isn't known for every one of them.
func LibrarySize(l store.MediaLibrary, typ string, skip []string) int64 {
	return sectionsSize(l, typ, func(key string) bool { return !slices.Contains(skip, l.App+"/"+key) })
}

func sectionsSize(l store.MediaLibrary, typ string, want func(key string) bool) int64 {
	holds := map[string]bool{}
	for _, it := range l.Items {
		if it.Type == typ && it.Files > 0 {
			holds[it.Section] = true
		}
	}
	var n int64
	for _, s := range l.Sections {
		if s.Type != typ || !holds[s.Key] || !want(s.Key) {
			continue
		}
		if s.Size == 0 {
			return 0
		}
		n += s.Size
	}
	return n
}
