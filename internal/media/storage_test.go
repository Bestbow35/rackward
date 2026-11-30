package media

import (
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

const (
	oneGiB = int64(1) << 30
	tib    = int64(1) << 40
)

func dataset(src, name string, own, avail int64) model.StorageArea {
	return model.StorageArea{Source: src, Kind: model.AreaDataset, Name: name, Path: "/mnt/" + name,
		Used: own + own/2, Snapshots: own / 2, Own: own, Available: avail}
}

func disk(path string, used, free int64) store.MediaDisk {
	return store.MediaDisk{Path: path, Free: free, Total: used + free}
}

func arr(kind string, disks []store.MediaDisk, roots ...string) store.MediaApp {
	return store.MediaApp{Name: kind, Kind: kind, Folders: &store.MediaFolders{Roots: roots, Disks: disks}}
}

func qbit(paths ...string) store.MediaApp {
	return store.MediaApp{Name: "qbit", Kind: "qbittorrent", Folders: &store.MediaFolders{SavePaths: paths}}
}

// found writes a result compactly: "src|area", "~" before an area that only
// holds a folder of it, "?folder=a+b" for a doubt, "!folder" for nothing.
func found(f StorageFound) string {
	var out []string
	for _, p := range f.Picks {
		k := p.Key
		if p.Inside {
			k = "~" + k
		}
		out = append(out, k)
		if p.Why == "" {
			out = append(out, "(no reason)")
		}
	}
	for _, a := range f.Ambiguous {
		out = append(out, "?"+a.Folder+"="+strings.Join(a.Keys, "+"))
	}
	for _, u := range f.Unmatched {
		out = append(out, "!"+u)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func TestFindStorage(t *testing.T) {
	// TrueNAS: datasets of one pool share its free space; a replica on a
	// second NAS has the same names and sizes but its own free space.
	truenas := []model.StorageArea{
		dataset("nas", "tank", oneGiB, 20*tib), dataset("nas", "tank/video", 2*oneGiB, 20*tib),
		dataset("nas", "tank/video/movies", 5*tib, 20*tib), dataset("nas", "tank/video/tv", 7*tib, 20*tib),
		dataset("nas", "tank/downloads", tib, 20*tib), dataset("nas", "tank/photos", 2*tib, 20*tib),
		dataset("backup", "vault/movies", 5*tib, 3*tib), dataset("backup", "vault/downloads", tib, 3*tib),
	}
	disks := []store.MediaDisk{disk("/mnt/Movies", 5*tib+oneGiB/2, 20*tib), disk("/mnt/TvShows", 7*tib, 20*tib),
		disk("/mnt/Downloads", tib+tib/200, 20*tib)}
	stack := []store.MediaApp{
		arr("radarr", disks, "/mnt/Movies", "/mnt/Downloads/Movies"),
		arr("sonarr", disks, "/mnt/TvShows", "/mnt/Downloads/tv-shows"),
		qbit("/mnt/Downloads/Movies", "/mnt/Downloads/tv-shows"),
	}

	// Unraid: shares have no size; a mount of one shows the array.
	share := func(name, in string) model.StorageArea {
		return model.StorageArea{Source: "tower", Kind: model.AreaShare, Name: name, Path: "/mnt/user/" + name, In: in, Unsized: true}
	}
	unraid := []model.StorageArea{
		{Source: "tower", Kind: model.AreaArray, Name: "array", Used: 16 * tib, Own: 16 * tib, Available: 5 * tib},
		share("movies", "array"), share("tv", "array"), share("downloads", "array"), share("appdata", "cache"),
	}
	arrayDisks := []store.MediaDisk{disk("/movies", 16*tib, 5*tib), disk("/tv", 16*tib, 5*tib), disk("/downloads", 16*tib, 5*tib)}
	unraidStack := []store.MediaApp{arr("radarr", arrayDisks, "/movies"), arr("sonarr", arrayDisks, "/tv"), qbit("/downloads/complete")}

	// Synology: a volume holds shares; btrfs gives each its size, a mount
	// shows the volume.
	volume := model.StorageArea{Source: "syn", Kind: model.AreaVolume, Name: "volume1", Path: "/volume1", Used: 9 * tib, Own: 9 * tib, Available: 2 * tib}
	folder := func(name string, used int64) model.StorageArea {
		return model.StorageArea{Source: "syn", Kind: model.AreaShare, Name: name, Path: "/volume1/" + name, In: "volume1",
			Used: used, Available: 2 * tib, Unsized: used == 0}
	}
	synology := []model.StorageArea{volume, folder("video", 6*tib), folder("downloads", tib)}
	synDisks := []store.MediaDisk{disk("/volume1/video", 9*tib, 2*tib)}
	synStack := []store.MediaApp{arr("radarr", synDisks, "/volume1/video/movies"), qbit("/volume1/downloads")}

	plex := store.MediaApp{Name: "plex", Kind: "plex", Folders: &store.MediaFolders{Sections: []store.MediaSection{
		{Key: "1", Type: "movie", Roots: []string{"/data/video/movies"}}, {Key: "2", Type: "show", Roots: []string{"/data/video/tv"}},
		{Key: "3", Type: "movie", Roots: []string{"/data/photos"}}}}}

	for name, tc := range map[string]struct {
		areas                   []model.StorageArea
		apps                    []store.MediaApp
		movies, series, loading string
	}{
		"truenas, by size": {truenas, stack,
			"nas|tank/video/movies ~nas|tank/downloads", "nas|tank/video/tv ~nas|tank/downloads", "nas|tank/downloads"},
		// No disks to go by: a folder under "downloads" is never taken for the
		// film library, and two NAS with the same names are a doubt.
		"names only": {truenas, []store.MediaApp{arr("radarr", nil, "/mnt/Downloads/Movies"), qbit("/elsewhere/incoming")},
			"?/mnt/Downloads/Movies=backup|vault/movies+nas|tank/video/movies", "nas|tank/video/tv",
			"!/elsewhere/incoming"},
		"one NAS, a film folder under downloads": {truenas[:6],
			[]store.MediaApp{arr("radarr", nil, "/mnt/downloads/movies")},
			"?/mnt/downloads/movies=nas|tank/downloads+nas|tank/video/movies", "nas|tank/video/tv", "nas|tank/downloads"},
		"unraid":   {unraid, unraidStack, "tower|movies", "tower|tv", "tower|downloads"},
		"synology": {synology, synStack, "~syn|video", "", "syn|downloads"},
		"plex only": {truenas[:6], []store.MediaApp{plex},
			"nas|tank/photos nas|tank/video/movies", "nas|tank/video/tv", "nas|tank/downloads"},
		// One dataset holds everything: none of it has a size of its own.
		"one dataset for all": {[]model.StorageArea{dataset("nas", "tank/data", 8*tib, tib)},
			[]store.MediaApp{arr("radarr", []store.MediaDisk{disk("/data", 8*tib, tib)}, "/data/media/movies"),
				qbit("/data/torrents")},
			"~nas|tank/data", "", "~nas|tank/data"},
		"windows paths": {truenas[:6], []store.MediaApp{arr("radarr", nil, `\\nas\video\movies`)},
			"nas|tank/video/movies", "nas|tank/video/tv", "nas|tank/downloads"},
		"nothing fits": {truenas[:6], []store.MediaApp{arr("radarr", nil, "/srv/films-4k"), arr("sonarr", nil, "/data")},
			"!/srv/films-4k", "!/data", "nas|tank/downloads"},
		"no NAS": {nil, stack, "", "", ""},
	} {
		var skip []string
		if name == "plex only" {
			skip = []string{} // photos counts until left out
		}
		got := FindStorage(tc.areas, tc.apps, skip)
		for cat, want := range map[string]string{StoreMovies: tc.movies, StoreTV: tc.series, StoreDownloads: tc.loading} {
			if g := found(got[cat]); g != want {
				t.Errorf("%s, %s: %q, want %q", name, cat, g, want)
			}
		}
	}
	// A Plex library left out says nothing.
	if g := found(FindStorage(truenas[:6], []store.MediaApp{plex}, []string{"plex/3"})[StoreMovies]); g != "nas|tank/video/movies" {
		t.Errorf("skipped library: %q", g)
	}
}

func TestNested(t *testing.T) {
	area := func(src, name string) model.StorageArea {
		return model.StorageArea{Source: src, Kind: model.AreaDataset, Name: name}
	}
	chosen := []model.StorageArea{area("nas", "tank/media"), area("nas", "tank/media/movies"), area("nas", "tank/mediaold"),
		area("other", "tank/media/tv"), {Source: "syn", Kind: model.AreaVolume, Name: "volume1"},
		{Source: "syn", Kind: model.AreaShare, Name: "video", In: "volume1"}}
	if n := Nested(chosen); len(n) != 2 || !n["nas|tank/media/movies"] || !n["syn|video"] {
		t.Errorf("nested %v", n)
	}
}
