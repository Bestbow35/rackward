package diff

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/model"
)

// Routers' state is carried like routes: a failed source keeps its last
// one, an answering one replaces it, a removed one loses it (M13).
func TestRoutersCarry(t *testing.T) {
	prev := &State{Routers: []model.RouterInfo{
		{Kind: "openwrt", Source: "gw", Forwards: []model.Forward{{ExtPort: "1"}}},
		{Kind: "opnsense", Source: "fw", Forwards: []model.Forward{{ExtPort: "2"}}},
		{Kind: "pfsense", Source: "gone"},
	}}
	res := &correlate.Result{Routers: []model.RouterInfo{{Kind: "openwrt", Source: "gw", Forwards: []model.Forward{{ExtPort: "3"}}}}}
	next, evs := Diff(prev, res, Options{Now: time.Now(), Failed: map[string]bool{"fw": true}})
	got := map[string]string{}
	for _, r := range next.Routers {
		got[r.Source] = r.Forwards[0].ExtPort
	}
	if len(next.Routers) != 2 || got["gw"] != "3" || got["fw"] != "2" {
		t.Errorf("routers %+v", next.Routers)
	}
	if len(evs) != 0 {
		t.Errorf("no events: %+v", evs)
	}
}
