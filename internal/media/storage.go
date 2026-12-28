package media

// Which NAS dataset, share or volume holds the movies, the series and the
// downloads (decision 0046). Found from what the apps themselves say: the size
// of the disks they see, and the names of their folders. A folder that fits
// nothing, or fits two things equally well, is reported rather than guessed;
// the user's own choice always wins (the API). Pure.

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Storage categories.
const (
	StoreMovies    = "movies"
	StoreTV        = "tv"
	StoreMusic     = "music"
	StoreBooks     = "books"
	StoreDownloads = "downloads"
)

// StorageCategories in display order.
var StorageCategories = []string{StoreMovies, StoreTV, StoreMusic, StoreBooks, StoreDownloads}

// StoragePick is an area found for a category.
type StoragePick struct {
	Key string `json:"key"` // model.StorageArea key
	// Inside: the files are in a folder inside the area, which holds other
	// things too: its size isn't theirs.
	Inside bool   `json:"inside"`
	Why    string `json:"why"`
}

// StorageChoice is a folder two or more areas fit equally well.
type StorageChoice struct {
	Folder string   `json:"folder"`
	Keys   []string `json:"keys"`
}

// StorageFound is what was found for one category.
type StorageFound struct {
	Picks     []StoragePick   `json:"picks"`
	Ambiguous []StorageChoice `json:"ambiguous"`
	Unmatched []string        `json:"unmatched"` // folders nothing fits
}

// conventional names, used only when no app says where a category is kept.
var conventional = map[string][]string{
	StoreMovies:    {"movies", "films"},
	StoreTV:        {"tv", "tvshows", "shows", "series"},
	StoreMusic:     {"music"},
	StoreBooks:     {"books", "audiobooks", "ebooks"},
	StoreDownloads: {"downloads", "torrents"},
}

// generic folder names say nothing on their own.
var generic = map[string]bool{"": true, "mnt": true, "data": true, "media": true, "share": true, "shares": true,
	"user": true, "srv": true, "storage": true, "nfs": true, "smb": true, "volume": true, "complete": true,
	"incomplete": true, "library": true}

// plainName compares folder names: "TvShows" and "tv-shows" are one name.
func plainName(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.ToLower(s))
}

// segments are a path's folder names, whichever way the slashes lean.
func segments(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' })
}

// weak names are often a mount point and often a real share: they match only
// as the folder itself, never as one it is merely in.
var weak = map[string]bool{"data": true, "media": true}

func isGeneric(s string) bool {
	n := plainName(s)
	if rest, ok := strings.CutPrefix(n, "volume"); ok && rest != "" {
		_, err := strconv.Atoi(rest)
		return err == nil
	}
	return generic[n]
}

// areaSegments: where an area is, as folder names ("/mnt/tank/media" or
// "tank/media").
func areaSegments(a model.StorageArea) []string {
	if a.Path != "" {
		return segments(a.Path)
	}
	return segments(a.Name)
}

// score counts the folder names a path and an area end in alike. One generic
// name ("data") is no match, unless leaf: the path is the whole folder and the
// name one that shares are really called.
func score(path []string, a model.StorageArea, leaf bool) int {
	as := areaSegments(a)
	n := 0
	for n < len(path) && n < len(as) && plainName(path[len(path)-1-n]) != "" &&
		plainName(path[len(path)-1-n]) == plainName(as[len(as)-1-n]) {
		n++
	}
	if n == 1 {
		last := path[len(path)-1]
		if isGeneric(last) && (!leaf || !weak[plainName(last)]) {
			return 0
		}
	}
	return n
}

// best are the areas that match a path's names best.
func best(path []string, areas []model.StorageArea, leaf bool) []model.StorageArea {
	top := 0
	var out []model.StorageArea
	for _, a := range areas {
		if a.Holder() {
			continue
		}
		switch n := score(path, a, leaf); {
		case n == 0 || n < top:
		case n > top:
			top, out = n, []model.StorageArea{a}
		default:
			out = append(out, a)
		}
	}
	return out
}

// sameSize: a mount of the area shows its own files as total − free, and what
// it can grow by as free. The two readings are minutes apart: 2% (at least
// 1 GiB) is allowed.
func sameSize(a model.StorageArea, d store.MediaDisk) bool {
	near := func(x, y int64) bool {
		diff := x - y
		if diff < 0 {
			diff = -diff
		}
		return diff <= max(max(x, y)/50, 1<<30)
	}
	used := d.Total - d.Free
	return a.Own > 1<<30 && used > 1<<30 && a.Available > 0 && near(a.Own, used) && near(a.Available, d.Free)
}

func related(a, b model.StorageArea) bool {
	return a.Source == b.Source && (a.Name == b.Name || strings.HasPrefix(a.Name, b.Name+"/") ||
		strings.HasPrefix(b.Name, a.Name+"/") || a.In == b.Name || b.In == a.Name)
}

type folder struct {
	path  []string
	shown string
}

type finder struct {
	cat       string
	areas     []model.StorageArea
	disks     []store.MediaDisk
	libraries map[string]bool // names of the movie and series folders
	out       StorageFound
}

func keys(as []model.StorageArea) []string {
	var out []string
	for _, a := range as {
		out = append(out, a.Key())
	}
	slices.Sort(out)
	return out
}

func (f *finder) pick(a model.StorageArea, inside bool, why string) {
	for i, p := range f.out.Picks {
		if p.Key == a.Key() {
			if p.Inside && !inside {
				f.out.Picks[i] = StoragePick{Key: p.Key, Why: why}
			}
			return
		}
	}
	f.out.Picks = append(f.out.Picks, StoragePick{Key: a.Key(), Inside: inside, Why: why})
}

// mount is the disk a folder is on: the longest one it is under.
func (f *finder) mount(p []string) (store.MediaDisk, int) {
	var on store.MediaDisk
	n := 0
	for _, d := range f.disks {
		ds := segments(d.Path)
		if len(ds) > n && len(ds) <= len(p) && slices.Equal(ds, p[:len(ds)]) {
			on, n = d, len(ds)
		}
	}
	return on, n
}

// find places one folder.
func (f *finder) find(x folder) {
	d, n := f.mount(x.path)
	if n > 0 {
		var sized []model.StorageArea
		for _, a := range f.areas {
			if sameSize(a, d) {
				sized = append(sized, a)
			}
		}
		why := "same size as the disk at " + d.Path
		if len(sized) > 1 {
			if named := best(x.path[:n], sized, false); len(named) > 0 {
				sized = named
			}
		}
		if len(sized) == 1 {
			if score(x.path[:n], sized[0], true) > 0 {
				why = "same size and name as " + d.Path
			}
			f.place(sized[0], x, n, why)
			return
		}
	}
	// By name: the whole folder, then each folder it is in.
	for k := len(x.path); k > 0; k-- {
		// "downloads/movies" is downloads, not the movie library: when a
		// folder further out matches, a library's name doesn't.
		if f.cat == StoreDownloads && f.libraries[plainName(x.path[k-1])] && f.matches(x.path[:k-1]) {
			continue
		}
		found := best(x.path[:k], f.areas, k == len(x.path))
		if len(found) == 0 {
			continue
		}
		// An outer folder naming something unrelated ("downloads" over
		// "movies" matching the film library) makes the match doubtful; one
		// with a usual name of the same kind ("books" over "audiobooks") doesn't.
		for j := k - 1; j > 0 && len(found) == 1; j-- {
			if slices.Contains(conventional[f.cat], plainName(x.path[j-1])) {
				continue
			}
			for _, other := range best(x.path[:j], f.areas, false) {
				if !related(other, found[0]) && other.Source == found[0].Source {
					found = append(found, other)
					break
				}
			}
		}
		if len(found) > 1 {
			f.out.Ambiguous = append(f.out.Ambiguous, StorageChoice{Folder: x.shown, Keys: keys(found)})
			return
		}
		f.place(found[0], x, k, "same folder name as "+x.shown)
		return
	}
	f.out.Unmatched = append(f.out.Unmatched, x.shown)
}

// matches: some folder of the path names an area.
func (f *finder) matches(path []string) bool {
	for k := len(path); k > 0; k-- {
		if len(best(path[:k], f.areas, false)) > 0 {
			return true
		}
	}
	return false
}

// place picks area a, whose folder is x.path[:n]; the rest of the path is
// inside it.
func (f *finder) place(a model.StorageArea, x folder, n int, why string) {
	rest := x.path[n:]
	if a.Holder() {
		// A volume or array holds everything: the share on it named after a
		// folder of the path is the better answer.
		for k := len(x.path); k > 0; k-- {
			var on []model.StorageArea
			for _, s := range f.areas {
				if s.Source == a.Source && !s.Holder() && (s.In == a.Name || s.In == "") &&
					score(x.path[:k], s, k == len(x.path)) > 0 {
					on = append(on, s)
				}
			}
			if len(on) == 1 {
				f.pick(on[0], k < len(x.path) && f.cat != StoreDownloads, "same folder name, on "+a.Name)
				return
			}
		}
		f.pick(a, true, why)
		return
	}
	// A dataset of its own further down the path.
	for len(rest) > 0 {
		i := slices.IndexFunc(f.areas, func(c model.StorageArea) bool {
			child, ok := strings.CutPrefix(c.Name, a.Name+"/")
			return ok && c.Source == a.Source && !strings.Contains(child, "/") && plainName(child) == plainName(rest[0])
		})
		if i < 0 {
			break
		}
		a, rest = f.areas[i], rest[1:]
	}
	inside := len(rest) > 0
	// A dataset named for the download folder is the downloads, whatever
	// folders the client makes in it.
	if inside && f.cat == StoreDownloads {
		as := areaSegments(a)
		name := plainName(as[len(as)-1])
		inside = isGeneric(name) || !slices.ContainsFunc(x.path, func(s string) bool { return plainName(s) == name })
	}
	f.pick(a, inside, why)
}

// byName picks the one area with a conventional name for the category.
func (f *finder) byName() {
	var found []model.StorageArea
	for _, a := range f.areas {
		as := areaSegments(a)
		if !a.Holder() && len(as) > 0 && slices.Contains(conventional[f.cat], plainName(as[len(as)-1])) {
			found = append(found, a)
		}
	}
	switch {
	case len(found) == 1:
		f.pick(found[0], false, "named for it")
	case len(found) > 1:
		f.out.Ambiguous = append(f.out.Ambiguous, StorageChoice{Folder: f.cat, Keys: keys(found)})
	}
}

// storageFolders: where each category's files are, as the apps say. Sonarr's
// and Radarr's root folders; Plex's libraries when neither says (skipped
// libraries aside); the download client's save paths, gathered per disk.
func storageFolders(apps []store.MediaApp, skip []string, disks []store.MediaDisk) map[string][]folder {
	out := map[string][]folder{}
	add := func(cat, p string) {
		s := segments(p)
		if len(s) > 0 && !slices.ContainsFunc(out[cat], func(f folder) bool { return slices.Equal(f.path, s) }) {
			out[cat] = append(out[cat], folder{path: s, shown: p})
		}
	}
	for _, a := range apps {
		if a.Folders == nil {
			continue
		}
		if cat := map[string]string{"radarr": StoreMovies, "sonarr": StoreTV, "lidarr": StoreMusic, "chaptarr": StoreBooks}[a.Kind]; cat != "" {
			for _, r := range a.Folders.Roots {
				add(cat, r)
			}
		}
		if a.Kind == "holyarrs" { // it says what each of its folders is for
			for _, sec := range a.Folders.Sections {
				if cat := map[string]string{"movie": StoreMovies, "show": StoreTV}[sec.Type]; cat != "" {
					for _, r := range sec.Roots {
						add(cat, r)
					}
				}
			}
			for _, r := range a.Folders.Music {
				add(StoreMusic, r)
			}
		}
	}
	for typ, cat := range map[string]string{"movie": StoreMovies, "show": StoreTV, "book": StoreBooks} {
		if len(out[cat]) > 0 {
			continue
		}
		for _, a := range apps {
			if a.Folders == nil {
				continue
			}
			for _, sec := range a.Folders.Sections {
				if sec.Type == typ && !slices.Contains(skip, a.Name+"/"+sec.Key) {
					for _, r := range sec.Roots {
						add(cat, r)
					}
				}
			}
		}
	}
	if len(out[StoreMusic]) == 0 {
		for _, a := range apps {
			if a.Folders != nil {
				for _, r := range a.Folders.Music {
					add(StoreMusic, r)
				}
			}
		}
	}
	// Download folders on one disk are one folder: the deepest they share.
	f := &finder{disks: disks}
	groups := map[string][]string{} // mount → save paths
	for _, a := range apps {
		if a.Folders == nil {
			continue
		}
		for _, p := range a.Folders.SavePaths {
			d, _ := f.mount(segments(p))
			groups[d.Path] = append(groups[d.Path], p)
		}
	}
	for _, m := range sortedMounts(groups) {
		paths := groups[m]
		shared := segments(paths[0])
		for _, p := range paths[1:] {
			s := segments(p)
			n := 0
			for n < len(shared) && n < len(s) && shared[n] == s[n] {
				n++
			}
			shared = shared[:n]
		}
		meaningful := slices.ContainsFunc(shared, func(s string) bool { return !isGeneric(s) })
		if m == "" && !meaningful {
			for _, p := range paths {
				add(StoreDownloads, p)
			}
			continue
		}
		shown := "/" + strings.Join(shared, "/")
		if strings.Contains(paths[0], `\`) {
			shown = paths[0]
		}
		add(StoreDownloads, shown)
	}
	return out
}

func sortedMounts(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// FindStorage finds the NAS areas behind each category. skip are the Plex
// libraries the user left out.
func FindStorage(areas []model.StorageArea, apps []store.MediaApp, skip []string) map[string]StorageFound {
	var disks []store.MediaDisk
	libraries := map[string]bool{}
	for _, a := range apps {
		if a.Folders == nil {
			continue
		}
		disks = append(disks, a.Folders.Disks...)
		for _, r := range a.Folders.Roots {
			if s := segments(r); len(s) > 0 {
				libraries[plainName(s[len(s)-1])] = true
			}
		}
	}
	areas = slices.Clone(areas)
	slices.SortStableFunc(areas, func(a, b model.StorageArea) int { return cmp.Compare(a.Key(), b.Key()) })
	folders := storageFolders(apps, skip, disks)
	out := map[string]StorageFound{}
	for _, cat := range StorageCategories {
		f := &finder{cat: cat, areas: areas, disks: disks, libraries: libraries,
			out: StorageFound{Picks: []StoragePick{}, Ambiguous: []StorageChoice{}, Unmatched: []string{}}}
		if len(areas) > 0 {
			for _, x := range folders[cat] {
				f.find(x)
			}
			if len(folders[cat]) == 0 {
				f.byName()
			}
		}
		out[cat] = f.out
	}
	return out
}

// Nested reports which of the chosen areas lie inside another chosen one of
// the same source: their size is counted there already.
func Nested(chosen []model.StorageArea) map[string]bool {
	out := map[string]bool{}
	for _, a := range chosen {
		for _, b := range chosen {
			if a.Source != b.Source || a.Key() == b.Key() {
				continue
			}
			child := a.Kind == model.AreaDataset && strings.HasPrefix(a.Name, b.Name+"/")
			if child || (a.In != "" && a.In == b.Name) {
				out[a.Key()] = true
			}
		}
	}
	return out
}
