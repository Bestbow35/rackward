package diff

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/model"
)

// A source that failed keeps its routes; one that answered replaces them;
// one that is gone (removed from the config) loses them (M11).
func TestRoutesCarry(t *testing.T) {
	prev := &State{Routes: []model.Route{
		{Proxy: "cloudflare", Host: "a.example.com", Backend: "http://10.0.0.5", Source: "cf"},
		{Proxy: "caddy", Host: "old.example.com", Backend: "http://10.0.0.6", Source: "caddy-01"},
		{Proxy: "npm", Host: "gone.example.com", Backend: "http://10.0.0.7", Source: "npm-01"},
	}}
	res := &correlate.Result{Routes: []model.Route{{Proxy: "caddy", Host: "new.example.com", Backend: "http://10.0.0.6", Source: "caddy-01"}}}
	next, evs := Diff(prev, res, Options{Now: time.Now(), Failed: map[string]bool{"cf": true}})
	hosts := map[string]bool{}
	for _, r := range next.Routes {
		hosts[r.Host] = true
	}
	if len(next.Routes) != 2 || !hosts["a.example.com"] || !hosts["new.example.com"] {
		t.Errorf("routes %+v", next.Routes)
	}
	if len(evs) != 0 {
		t.Errorf("routes make no events: %+v", evs)
	}
}
