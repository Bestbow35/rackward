package api

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/sources"
)

func TestSameAddress(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"http://10.0.0.5", "http://10.0.0.5/admin/", true},
		{"http://10.0.0.5:80", "10.0.0.5", true},
		{"https://10.0.0.10:8006", "https://10.0.0.10:8006/#v1", true},
		{"https://10.0.0.10", "https://10.0.0.10:443", true},
		{"https://PVE.example.com:8006", "https://pve.example.com:8006", true},
		{"http://10.0.0.5", "https://10.0.0.5", false},
		{"http://10.0.0.5:8080", "http://10.0.0.5:8081", false},
		{"", "", false},
	} {
		if got := sameAddress(c.a, c.b); got != c.want {
			t.Errorf("%q vs %q: got %v", c.a, c.b, got)
		}
	}
}

// Every app a card offers to read as a source names a kind this build can add
// (decision 0079).
func TestAppSourcesAreKinds(t *testing.T) {
	kinds := map[string]bool{}
	for _, k := range sources.Kinds() {
		kinds[k.Kind] = true
	}
	for app, kind := range home.AppSources {
		if !kinds[kind] {
			t.Errorf("%s: source kind %s can't be added", app, kind)
		}
	}
}
