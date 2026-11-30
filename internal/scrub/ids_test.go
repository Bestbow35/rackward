package scrub

import (
	"strings"
	"testing"
)

// Which titles a library holds is private: catalogue IDs are replaced, the
// same one the same way in every spelling, so the apps' libraries still match.
func TestCatalogueIDs(t *testing.T) {
	m := NewMap()
	v := struct {
		TMDB  int    `scrub:"id"`
		IMDB  string `scrub:"guid"`
		Plex  string `scrub:"guid"`
		PlexI string `scrub:"guid"`
		Hash  string `scrub:"guid"`
		Year  int
	}{603, "tt0133093", "tmdb://603", "imdb://tt0133093", "plex://movie/5d776825880197001ec967c8", 1999}
	m.Struct(&v)
	if v.TMDB == 603 || v.Year != 1999 {
		t.Fatalf("%+v", v)
	}
	if !strings.HasPrefix(v.IMDB, "tt9000") || v.PlexI != "imdb://"+v.IMDB || !strings.HasPrefix(v.Plex, "tmdb://9000") ||
		strings.Contains(v.Hash, "5d7768") {
		t.Fatalf("%+v", v)
	}
	again := v
	m.Struct(&again)
	if again.TMDB != v.TMDB || again.IMDB != v.IMDB || again.Plex != v.Plex {
		t.Errorf("scrubbing twice changed it: %+v then %+v", v, again)
	}
}
