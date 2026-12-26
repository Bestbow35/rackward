package api

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/media"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/store"
)

func TestMediaAPI(t *testing.T) {
	st, _ := labStore(t)
	now := time.Now().UTC()
	if _, err := st.SaveMedia(context.Background(), &store.MediaState{At: now,
		Apps: []store.MediaApp{
			{Name: "radarr", Kind: "radarr", URL: "http://10.0.3.18:7878", Status: "down", Health: "down", Error: "refused",
				Since: now, CheckedAt: now, Stats: []store.MediaStat{{Label: "queue", Value: "2"}}},
			{Name: "plex", Kind: "plex", URL: "https://10.0.1.126:32400", Status: "up", Health: "ok", CheckedAt: now}},
		Edges: []store.MediaEdge{{From: "radarr", To: "plex", Role: "files", Detail: "x", LastSeen: now}},
		Requests: []store.MediaRequest{
			{App: "seerr", ID: 1, Type: "movie", Title: "A", Stage: "searching", StageApp: "radarr", Since: now, Stuck: true,
				Blocked: "radarr", Progress: -1, Steps: []store.MediaStep{{Stage: "searching", App: "radarr", At: now}}},
			{App: "seerr", ID: 2, Type: "movie", Title: "B", Stage: "downloading", StageApp: "radarr", Since: now, Progress: 0.5},
			{App: "seerr", ID: 3, Type: "movie", Title: "C", Stage: "available", StageApp: "plex", Since: now, Progress: -1},
		}}, nil); err != nil {
		t.Fatal(err)
	}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	resp, body := do(t, nil, "GET", srv.URL+"/api/media", "")
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	m := decode[MediaDTO](t, body)
	if len(m.Apps) != 2 || len(m.Edges) != 1 || len(m.Requests) != 3 || len(m.Stages) == 0 {
		t.Fatalf("media = %+v", m)
	}
	for _, a := range m.Apps {
		if a.Name == "radarr" && (a.Role != "manage" || a.Requests != 2 || a.Stuck != 1 || a.Health != "down") {
			t.Errorf("radarr = %+v", a)
		}
	}
	for _, r := range m.Requests {
		switch r.ID {
		case 1:
			if r.Progress != nil || !r.Stuck || r.Blocked != "radarr" || len(r.Steps) != 1 {
				t.Errorf("request 1 = %+v", r)
			}
		case 2:
			if r.Progress == nil || *r.Progress != 0.5 {
				t.Errorf("request 2 progress = %v", r.Progress)
			}
		}
	}
	if strings.Contains(body, "api_key") || strings.Contains(body, "keyid") {
		t.Fatalf("a key in the media response: %s", body)
	}
}

func TestMediaSetupAPI(t *testing.T) {
	st, _ := labStore(t)
	box, err := secret.Load(filepath.Join(t.TempDir(), "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	cat := &media.Catalog{Store: st, Box: box, Timeout: 5 * time.Second,
		Config: []config.MediaApp{{Name: "plex", Kind: "plex", URL: "https://10.0.1.126:32400", APIKey: "plextoken-secret"}}}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Media: cat})
	const key = "sonarr-key-0123456789"
	resp, body := do(t, nil, "POST", srv.URL+"/api/media/apps", `{"name":"sonarr","kind":"sonarr","url":"http://10.0.3.14:8989","api_key":"`+key+`"}`)
	if resp.StatusCode != 201 {
		t.Fatalf("add: %d %s", resp.StatusCode, body)
	}
	resp, body = do(t, nil, "GET", srv.URL+"/api/media/apps", "")
	if resp.StatusCode != 200 || !strings.Contains(body, `"key_set":true`) || !strings.Contains(body, `"from":"config"`) {
		t.Fatalf("list: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(body, key) || strings.Contains(body, "plextoken-secret") || strings.Contains(body, "v1:") {
		t.Fatalf("a key in the list: %s", body)
	}
	if resp, body := do(t, nil, "POST", srv.URL+"/api/media/apps", `{"name":"x","kind":"radarr","url":"ftp://x"}`); resp.StatusCode != 400 ||
		!strings.Contains(body, `"problems"`) {
		t.Fatalf("invalid: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "PUT", srv.URL+"/api/media/apps/plex", `{"url":"http://x"}`); resp.StatusCode != 409 {
		t.Fatalf("edit a config app: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "PUT", srv.URL+"/api/media/apps/sonarr", `{"url":"http://10.0.3.149:8989","enabled":false}`); resp.StatusCode != 400 {
		t.Fatalf("a new address without the key: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "PUT", srv.URL+"/api/media/apps/sonarr", `{"url":"http://10.0.3.149:8989","api_key":"`+key+`","enabled":false}`); resp.StatusCode != 200 {
		t.Fatalf("edit: %d", resp.StatusCode)
	}
	if resp, body := do(t, nil, "POST", srv.URL+"/api/media/test", `{"kind":"sonarr","url":"http://127.0.0.1:1","api_key":"k"}`); resp.StatusCode != 200 ||
		!strings.Contains(body, `"ok":false`) {
		t.Fatalf("test: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "DELETE", srv.URL+"/api/media/apps/sonarr", ""); resp.StatusCode != 200 {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", srv.URL+"/api/media/apps/sonarr", ""); resp.StatusCode != 404 {
		t.Fatalf("delete again: %d", resp.StatusCode)
	}
}

// TestCustomAppIcon: a custom app wears a bundled icon or an uploaded one, and an edit that doesn't speak of it keeps it
// (decision 0138).
func TestCustomAppIcon(t *testing.T) {
	st, _ := labStore(t)
	box, err := secret.Load(filepath.Join(t.TempDir(), "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	cat := &media.Catalog{Store: st, Box: box, Timeout: 5 * time.Second}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Media: cat})
	const app = "/api/media/apps/Discord%20bot"
	send := func(method, path, body string, want int) string {
		t.Helper()
		resp, got := do(t, nil, method, srv.URL+path, body)
		if resp.StatusCode != want {
			t.Fatalf("%s %s: %d, want %d: %s", method, path, resp.StatusCode, want, got)
		}
		return got
	}
	now := time.Now().UTC()
	if _, err := st.SaveMedia(context.Background(), &store.MediaState{At: now, Apps: []store.MediaApp{
		{Name: "Discord bot", Kind: "custom", Status: "up", Health: "ok", CheckedAt: now}}}, nil); err != nil {
		t.Fatal(err)
	}
	send("POST", "/api/media/apps", `{"name":"Discord bot","kind":"custom","url":"","icon":"no-such-icon"}`, 400)
	send("POST", "/api/media/apps", `{"name":"Discord bot","kind":"custom","url":"","icon":"upload"}`, 400) // no image yet
	send("POST", "/api/media/apps", `{"name":"Discord bot","kind":"custom","url":"","icon":"discord"}`, 201)
	if got := send("GET", "/api/media", "", 200); !strings.Contains(got, `"icon":"/api/home/icons/bundled/discord?v=`) {
		t.Fatalf("bundled icon: %s", got)
	}
	send("GET", app+"/icon", "", 404)
	send("PUT", app+"/icon", "not an image", 400)
	send("PUT", app+"/icon", `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`, 400)
	send("PUT", "/api/media/apps/nobody/icon", `<svg xmlns="http://www.w3.org/2000/svg"/>`, 404)
	send("PUT", app+"/icon", `<svg xmlns="http://www.w3.org/2000/svg"/>`, 204)
	for _, edit := range []string{`{"url":"","enabled":true}`, `{"url":"","icon":"upload"}`} {
		send("PUT", app, edit, 200)
		if got := send("GET", "/api/media", "", 200); !strings.Contains(got, `"icon":"/api/media/apps/Discord%20bot/icon?v=`) {
			t.Fatalf("uploaded icon after %s: %s", edit, got)
		}
	}
	if got := send("GET", app+"/icon", "", 200); !strings.HasPrefix(got, "<svg") {
		t.Fatalf("the image: %s", got)
	}
	send("PUT", app, `{"url":"","icon":""}`, 200) // back to the letters: the image goes too
	send("GET", app+"/icon", "", 404)
	if got := send("GET", "/api/media", "", 200); strings.Contains(got, `"icon":`) {
		t.Fatalf("no icon: %s", got)
	}
	send("PUT", app+"/icon", `<svg xmlns="http://www.w3.org/2000/svg"/>`, 204)
	send("DELETE", app, "", 200)
	send("GET", app+"/icon", "", 404)
}
