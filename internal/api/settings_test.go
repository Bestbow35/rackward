package api

import (
	"slices"
	"testing"
)

// The start page can be any page that shows the lab, and the sidebar's pinned
// pages are saved for every browser (decision 0044).
func TestUISettings(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	get := func() UISettings {
		resp, body := do(t, nil, "GET", srv.URL+"/api/settings", "")
		if resp.StatusCode != 200 {
			t.Fatalf("settings: %d %s", resp.StatusCode, body)
		}
		return decode[UISettings](t, body)
	}
	put := func(body string, want int) {
		t.Helper()
		if resp, out := do(t, nil, "PUT", srv.URL+"/api/settings", body); resp.StatusCode != want {
			t.Errorf("PUT %s: %d %s, want %d", body, resp.StatusCode, out, want)
		}
	}
	if s := get(); s.DefaultPage != "map" || s.Nav != nil {
		t.Fatalf("fresh: %+v", s)
	}
	for _, p := range startPages {
		put(`{"default_page":"`+p+`"}`, 204)
		if s := get(); s.DefaultPage != p {
			t.Errorf("start page %s: %+v", p, s)
		}
	}
	put(`{"nav":["map","assets","sources"]}`, 204)
	if s := get(); !slices.Equal(s.Nav, []string{"map", "assets", "sources"}) || s.DefaultPage != "assets" {
		t.Errorf("pinned: %+v", s)
	}
	// An empty sidebar is a choice, not the default.
	put(`{"nav":[]}`, 204)
	if s := get(); s.Nav == nil || len(s.Nav) != 0 {
		t.Errorf("nothing pinned: %#v", s.Nav)
	}
	put(`{"nav":null}`, 204)
	if s := get(); s.Nav != nil {
		t.Errorf("back to the default: %+v", s)
	}
	for _, bad := range []string{`{}`, `{"default_page":""}`, `{"default_page":"sources"}`, `{"nav":["nope"]}`,
		`{"nav":["map","map"]}`, `{"nav":["account"]}`, `{"nav":"map"}`, `{"other":1}`, `{"default_page":"home","nav":["x"]}`} {
		put(bad, 400)
	}
	// A step of Get started can be skipped, and put back.
	put(`{"setup_skipped":["servers","network"]}`, 204)
	if s := get(); !slices.Equal(s.SetupSkipped, []string{"network", "servers"}) || s.DefaultPage != "assets" {
		t.Errorf("skipped: %+v", s)
	}
	put(`{"setup_skipped":["scanned"]}`, 400)
	put(`{"setup_skipped":[]}`, 204)
	if s := get(); len(s.SetupSkipped) != 0 {
		t.Errorf("put back: %+v", s)
	}
	// A refused request saves none of it.
	if s := get(); s.DefaultPage != "assets" {
		t.Errorf("after refused requests: %+v", s)
	}
}
