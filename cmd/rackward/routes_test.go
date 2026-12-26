package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// asker sends requests to a running Rackward.
type asker struct {
	t    *testing.T
	base string
}

// ask fails the test unless the answer has the wanted code (0 = any success),
// and decodes it.
func (a asker) ask(method, path string, body any, want int) map[string]any {
	a.t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			a.t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, r)
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want && (want != 0 || resp.StatusCode >= 300) {
		a.t.Fatalf("%s %s: %d %s, want %d", method, path, resp.StatusCode, b[:min(len(b), 300)], want)
	}
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	if out == nil {
		out = map[string]any{"": string(b)}
	}
	return out
}

// startServe runs Rackward until the test ends.
func startServe(t *testing.T, port int, args ...string) asker {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- run(ctx, append([]string{"serve"}, args...), io.Discard, io.Discard) }()
	t.Cleanup(func() { cancel(); <-done })
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	waitFor(t, base+"/healthz")
	return asker{t, base}
}

func list(v any) []map[string]any {
	var out []map[string]any
	xs, _ := v.([]any)
	for _, x := range xs {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func names(v any, key string) []string {
	var out []string
	for _, m := range list(v) {
		s, _ := m[key].(string)
		out = append(out, s)
	}
	return out
}

// find walks a decoded answer for the first object that ok accepts.
func find(v any, ok func(map[string]any) bool) map[string]any {
	switch x := v.(type) {
	case map[string]any:
		if ok(x) {
			return x
		}
		for _, c := range x {
			if m := find(c, ok); m != nil {
				return m
			}
		}
	case []any:
		for _, c := range x {
			if m := find(c, ok); m != nil {
				return m
			}
		}
	}
	return nil
}

// Routes no other test calls, on the demo with everything wired as in serve.
func TestRoutesOnTheDemo(t *testing.T) {
	port := freePort(t)
	a := startServe(t, port, "--demo", "-listen", fmt.Sprintf("127.0.0.1:%d", port), "-data", t.TempDir())

	// Home: groups, bookmarks, layouts, watching, a card's source.
	home := a.ask("GET", "/api/home", nil, 200)
	groups := names(home["groups"], "name")
	if len(groups) < 2 {
		t.Fatalf("the demo's groups: %q", groups)
	}
	slices.Reverse(groups)
	a.ask("PUT", "/api/home/groups-order", map[string]any{"names": groups}, 204)
	if got := names(a.ask("GET", "/api/home", nil, 200)["groups"], "name"); got[0] != groups[0] {
		t.Errorf("groups after ordering: %q, want %q first", got, groups[0])
	}
	a.ask("PUT", "/api/home/groups/Temporary", map[string]any{}, 204)
	a.ask("DELETE", "/api/home/groups/Temporary", nil, 204)
	var ids []any
	for _, n := range []string{"a", "b"} {
		ids = append(ids, a.ask("POST", "/api/home/bookmarks", map[string]any{"group": "Zed", "name": n, "url": "http://10.0.0.9/" + n}, 201)["id"])
	}
	a.ask("PUT", "/api/home/bookmarks-order", map[string]any{"ids": []any{ids[1], ids[0]}}, 204)
	a.ask("DELETE", fmt.Sprintf("/api/home/bookmarks/%v", ids[0]), nil, 204)
	a.ask("PUT", "/api/home/watch", map[string]any{"columns": 4, "own": true}, 204)
	for _, n := range []string{"One", "Two"} {
		a.ask("POST", "/api/home/layouts", map[string]any{"name": n}, 201)
	}
	slugs := names(a.ask("GET", "/api/home", nil, 200)["layouts"], "slug")
	slices.Reverse(slugs[1:]) // the main one stays first
	a.ask("PUT", "/api/home/layouts-order", map[string]any{"slugs": slugs}, 204)
	if got := names(a.ask("GET", "/api/home", nil, 200)["layouts"], "slug"); !slices.Equal(got, slugs) {
		t.Errorf("layouts after ordering: %q, want %q", got, slugs)
	}
	card := list(home["tiles"])[0]
	a.ask("GET", "/api/home/tiles/"+url.PathEscape(card["key"].(string))+"/source", nil, 200) // what it offers: sourceoffer_test.go
	a.ask("GET", "/api/home/tiles/service:999999/source", nil, 404)
	a.ask("GET", "/api/home/places?q=x", nil, 200) // the demo answers itself, nothing goes out

	// Racks and floor plans.
	racks := a.ask("GET", "/api/racks", nil, 200)
	swapped := false
	var items []map[string]any
	for _, r := range list(racks["racks"]) {
		items = append(items, list(r["items"])...)
	}
	for i, x := range items {
		for _, y := range items[i+1:] {
			if !swapped && x["height"] == y["height"] {
				swapped = a.status("POST", fmt.Sprintf("/api/rack-items/%v/swap", x["id"]), map[string]any{"with": y["id"]}) < 300
			}
		}
	}
	if !swapped {
		t.Errorf("none of %d rack items could be swapped", len(items))
	}
	undo := find(a.ask("GET", "/api/racks", nil, 200)["undo"], func(m map[string]any) bool { return m["id"] != nil })
	if undo == nil {
		t.Fatal("no undo offered after a swap")
	}
	a.ask("POST", "/api/racks/undo", map[string]any{"id": undo["id"]}, 0)
	item := find(a.ask("GET", "/api/floors", nil, 200), func(m map[string]any) bool { return m["floor_id"] != nil && m["x"] != nil })
	if item == nil {
		t.Fatal("the demo has no floor item")
	}
	moved := map[string]any{"x": 0.123, "y": 0.456}
	for _, k := range []string{"floor_id", "kind", "device_id", "rack_id", "rack_item_id", "label", "icon", "ports"} {
		if v, ok := item[k]; ok {
			moved[k] = v
		}
	}
	a.ask("PUT", fmt.Sprintf("/api/floor-items/%v", item["id"]), moved, 204)
	if find(a.ask("GET", "/api/floors", nil, 200), func(m map[string]any) bool { return m["x"] == 0.123 }) == nil {
		t.Error("the floor item didn't move")
	}
	for _, p := range []string{"/api/faceplates/layouts", "/api/media/folders", "/api/media/suggestions"} {
		a.ask("GET", p, nil, 200)
	}

	// Alert rules and power.
	targets := names(a.ask("GET", "/api/alerts", nil, 200)["targets"], "name")
	a.ask("PUT", "/api/alerts/rules/test", map[string]any{"kinds": []string{"service_down"}, "notify": targets[:min(1, len(targets))]}, 0)
	a.ask("DELETE", "/api/alerts/rules/test", nil, 0)
	a.ask("PUT", "/api/power/settings", map[string]any{"price_per_kwh": 0.31, "currency": "EUR"}, 0)
	power := a.ask("GET", "/api/power", nil, 200)
	if power["price_per_kwh"] != 0.31 {
		t.Errorf("price: %v", power["price_per_kwh"])
	}
	feed, choice := list(power["feeds"])[0], list(power["choices"])[0]
	to := map[string]any{}
	for _, k := range []string{"device_id", "rack_item_id"} {
		if v, ok := choice[k]; ok {
			to[k] = v
		}
	}
	a.ask("PUT", "/api/power/feeds", map[string]any{"feed": feed["feed"], "targets": []any{to}}, 0)
}

func (a asker) status(method, path string, body any) int {
	a.t.Helper()
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(context.Background(), method, a.base+path, bytes.NewReader(b))
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

// Sources over the API: added, tested, edited and removed, and no answer
// carries a secret.
func TestSourceRoutes(t *testing.T) {
	dir := t.TempDir()
	port := freePort(t)
	cfg := filepath.Join(dir, "c.yaml")
	if err := os.WriteFile(cfg, []byte(fmt.Sprintf("server: { listen: \"127.0.0.1:%d\", auth: none }\nstorage: { path: %q }\nservices: { discover: false }\n",
		port, filepath.Join(dir, "p.db"))), 0o600); err != nil {
		t.Fatal(err)
	}
	a := startServe(t, port, "-config", cfg)
	if got := a.ask("GET", "/api/home/places?q=x", nil, 400); !strings.Contains(fmt.Sprint(got), "internet") {
		t.Errorf("a place search without online lookups: %v", got)
	}
	device := httptest.NewUnstartedServer(http.NotFoundHandler())
	device.Config.ErrorLog = log.New(io.Discard, "", 0) // refused certificates are the point
	device.StartTLS()
	defer device.Close()

	if got := a.ask("POST", "/api/sources/certificate", map[string]any{"url": device.URL}, 200); got["state"] != "untrusted" {
		t.Errorf("certificate: %v", got)
	}
	src := map[string]any{"name": "p1", "kind": "portainer", "fields": map[string]any{"url": device.URL}, "secrets": map[string]any{"api_key": "PLANTED"}}
	if got := a.ask("POST", "/api/sources/test", src, 200); got["ok"] != false {
		t.Errorf("test against a server that isn't one: %v", got)
	}
	a.ask("POST", "/api/sources", src, 201)
	if a.status("POST", "/api/sources", src) < 400 {
		t.Error("the same name twice")
	}
	shown := func() string { return fmt.Sprint(a.ask("GET", "/api/sources", nil, 200)) }
	if s := shown(); !strings.Contains(s, device.URL) || strings.Contains(s, "PLANTED") {
		t.Errorf("list: %s", s)
	}
	moved := map[string]any{"name": "p1", "kind": "portainer", "fields": map[string]any{"url": "https://127.0.0.1:1"}, "secrets": map[string]any{}}
	if got := a.ask("PUT", "/api/sources/p1", moved, 400); !strings.Contains(fmt.Sprint(got), "enter it again") || strings.Contains(shown(), "127.0.0.1:1 ") {
		t.Errorf("a new address without its key: %v", got)
	}
	moved["secrets"] = map[string]any{"api_key": "PLANTED2"}
	a.ask("PUT", "/api/sources/p1", moved, 0)
	if s := shown(); !strings.Contains(s, "https://127.0.0.1:1") || strings.Contains(s, "PLANTED") {
		t.Errorf("list after the change: %s", s)
	}
	a.ask("DELETE", "/api/sources/p1", nil, 0)
	if s := shown(); strings.Contains(s, "https://127.0.0.1:1") {
		t.Errorf("still there: %s", s)
	}
}
