package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestParsePangolin(t *testing.T) {
	raw, err := collector.ReadRaw("../../../testdata/pangolin/synthetic-1.28")
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParsePangolin("edge", raw)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]model.Route{}
	for _, r := range s.Routes {
		got[r.Key()] = r
	}
	want := map[string]string{ // key → site, login, TLS, enabled
		"photos.example.com|10.0.0.21:2283":   "home / a Pangolin sign-in / true / true",
		"wiki.example.com|10.0.0.22:8080":     "home / a PIN or a password / true / true",
		"wiki.example.com|10.0.0.23:8080":     "home / a PIN or a password / true / true",
		"status.example.com|uptime-kuma:3001": "home / none / true / true",
		"admin.example.com|localhost:9000":    "vps / a Pangolin sign-in, and a client certificate / true / true",
		"shop.example.com|10.0.0.25:80":       "home / none / false / false",
		"*.apps.example.com|":                 " / a username and password / true / true",
		"tcp 2222|10.0.0.26:22":               "home / none / false / true",
		"udp 2222|10.0.0.26:22":               "home / none / false / true",
	}
	for k, w := range want {
		r, ok := got[k]
		if x := fmt.Sprintf("%s / %s / %v / %v", r.Name, r.Login, r.TLS, r.Enabled); !ok || x != w {
			t.Errorf("%s = %q, want %q", k, x, w)
		}
	}
	if len(got) != len(want) || len(s.Warnings) != 0 {
		t.Errorf("routes = %v, warnings = %v", got, s.Warnings)
	}
}

// The versions before "mode" said http and protocol; the oldest say no targets.
func TestParsePangolinOlder(t *testing.T) {
	s, err := ParsePangolin("edge", collector.Raw{FileResources: []byte(`[
		{"resourceId":1,"name":"a","http":true,"ssl":true,"fullDomain":"a.example.com","sso":true},
		{"resourceId":2,"name":"b","http":false,"protocol":"tcp","proxyPort":25565}]`)})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Routes) != 2 || s.Routes[0].Host != "a.example.com" || !s.Routes[0].Enabled || s.Routes[1].Port != 25565 || len(s.Warnings) != 1 {
		t.Errorf("%+v %v", s.Routes, s.Warnings)
	}
}

func TestPangolinFetch(t *testing.T) {
	var mode string
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodGet || r.URL.Path != "/v1/org/home/resources" || r.Header.Get("Authorization") != "Bearer KEY" {
			t.Errorf("%s %s %q", r.Method, r.URL, r.Header.Get("Authorization"))
		}
		switch mode {
		case "dashboard":
			_, _ = w.Write([]byte("<!doctype html><title>Pangolin</title>"))
			return
		case "sqlite": // as 1.28.3 answers: some yes/no fields are numbers
			_, _ = w.Write([]byte(`{"data":{"resources":[
				{"resourceId":1,"mode":"http","ssl":true,"fullDomain":"a.example.com","enabled":true,"sso":1,"whitelist":0,"mtls":false,"targets":[]},
				{"resourceId":2,"mode":"http","ssl":true,"fullDomain":"b.example.com","enabled":true,"sso":0,"whitelist":1,"mtls":false,"targets":[]},
				{"resourceId":3,"mode":"http","ssl":true,"fullDomain":"c.example.com","enabled":true,"sso":0,"whitelist":0,"mtls":false,"targets":[]}],
				"pagination":{"total":3,"pageSize":200,"page":1}},"success":true}`))
			return
		case "unknown form":
			_, _ = w.Write([]byte(`{"data":{"resources":[{"resourceId":"one"}]},"success":true}`))
			return
		case "403":
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var res []map[string]any
		first, last := 0, 250
		if mode == "pages" {
			first = 200 * (int(r.URL.Query().Get("page")[0]-'0') - 1)
			last = min(first+200, 250)
		}
		for i := first; i < last; i++ {
			res = append(res, map[string]any{"resourceId": i, "name": "x", "mode": "http", "fullDomain": fmt.Sprintf("n%d.example.com", i),
				"password": "PLANTED", "targets": []any{}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"resources": res, "pagination": map[string]any{"total": 250}}})
	}))
	defer srv.Close()
	// The address as the documentation gives it, with /v1.
	c, err := NewPangolin(config.Pangolin{Common: config.Common{Name: "edge", URL: srv.URL + "/v1/"}, APIKey: "KEY", OrgID: "home"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for m, want := range map[string]int{"pages": 2, "all at once": 1} {
		mode, calls = m, 0
		raw, err := c.(collector.Fetcher).Fetch(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var l []PangolinResource
		if _ = json.Unmarshal(raw[FileResources], &l); len(l) != 250 || calls != want || strings.Contains(string(raw[FileResources]), "PLANTED") {
			t.Errorf("%s: %d resources in %d calls", m, len(l), calls)
		}
	}
	mode = "sqlite"
	snap, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	logins := map[string]string{}
	for _, r := range snap.Routes {
		logins[r.Host] = r.Login
	}
	if len(logins) != 3 || logins["a.example.com"] != "a Pangolin sign-in" || logins["b.example.com"] != "a code by e-mail" || logins["c.example.com"] != model.LoginNone {
		t.Errorf("logins = %v", logins)
	}
	for m, want := range map[string]string{"dashboard": "isn't the integration API", "unknown form": "a form Rackward doesn't know", "403": "List Resources"} {
		mode = m
		if _, err := c.Collect(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", m, err)
		}
	}
}
