package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/demo"
	"github.com/Bestbow35/rackward/internal/feeds"
	"github.com/Bestbow35/rackward/internal/mcp"
	"github.com/Bestbow35/rackward/internal/scheduler"
	"github.com/Bestbow35/rackward/internal/store"
)

type demoClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *demoClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *demoClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// demoStore is the demo lab after two scans, its checks run once, with its
// notes, floor plan and power seeded: what `serve --demo` shows.
func demoStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	log := slog.New(slog.DiscardHandler)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "demo.db"), log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg, err := demo.Config(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &demoClock{t: time.Now().UTC().Add(-time.Hour)}
	l := demo.New(c.Now)
	sched := &scheduler.Scheduler{Collectors: l.Collectors(), Store: st, Interval: cfg.Schedule.Collectors,
		Timeout: cfg.Schedule.CollectorTimeout, GoneAfter: cfg.Schedule.GoneAfterCycles, HealthEvery: cfg.Schedule.Health,
		HealthRules: cfg.Health, Log: log, Now: c.Now}
	loop := &scheduler.CheckLoop{Store: st, Interval: cfg.Schedule.Checks, Retry: cfg.Services.Retry,
		Timeout: cfg.Services.Timeout, Discoverer: l, RunCheck: l.RunCheck, Rescan: time.Hour, Log: log, Now: c.Now}
	for range 2 {
		if _, err := sched.RunCycle(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := loop.Discover(ctx); err != nil {
			t.Fatal(err)
		}
		c.Add(30 * time.Second)
	}
	if _, err := loop.RunRound(ctx); err != nil {
		t.Fatal(err)
	}
	for _, seed := range []func() error{
		func() error { return demo.SeedPower(ctx, st) },
		func() error { return demo.SeedNotes(ctx, st, c.Now()) },
		func() error { return demo.SeedFloor(ctx, st) },
	} {
		if err := seed(); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

// mcpPost sends one JSON-RPC request the 2026-07-28 way and decodes the answer.
func mcpPost(t *testing.T, url, method string, params map[string]any, hdr ...string) (int, map[string]any) {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	params["_meta"] = map[string]any{"io.modelcontextprotocol/protocolVersion": mcp.Modern,
		"io.modelcontextprotocol/clientCapabilities": map[string]any{}}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	h := append([]string{"Content-Type", "application/json", "MCP-Protocol-Version", mcp.Modern, "Mcp-Method", method}, hdr...)
	if name, ok := params["name"].(string); ok {
		h = append(h, "Mcp-Name", name)
	}
	resp, b := do(t, nil, "POST", url+"/mcp", string(body), h...)
	var out map[string]any
	_ = json.Unmarshal([]byte(b), &out)
	return resp.StatusCode, out
}

// callTool runs one tool and returns its answer (structuredContent) or fails.
func callTool(t *testing.T, url, name string, args map[string]any, hdr ...string) map[string]any {
	t.Helper()
	code, out := mcpPost(t, url, "tools/call", map[string]any{"name": name, "arguments": args}, hdr...)
	res, _ := out["result"].(map[string]any)
	if code != http.StatusOK || res == nil {
		t.Fatalf("%s %v: %d %v", name, args, code, out)
	}
	if res["isError"] == true {
		t.Fatalf("%s %v: tool error: %v", name, args, res["content"])
	}
	sc, _ := res["structuredContent"].(map[string]any)
	if len(sc) == 0 {
		t.Fatalf("%s %v: empty answer %v", name, args, res)
	}
	return sc
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// M31: every tool answers on the demo lab, small and with names, and the two
// Done-when questions are answered: what changed on the core switch this week,
// and what goes down if pve-01 dies.
func TestMCPToolsOnDemo(t *testing.T) {
	st := demoStore(t)
	u := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Build: BuildInfo{Version: "v-test"},
		Updates: UpdatesSetup{Store: st, Settings: &feeds.Settings{Store: st}}}).URL

	code, out := mcpPost(t, u, "tools/list", nil)
	res, _ := out["result"].(map[string]any)
	list, _ := res["tools"].([]any)
	if code != 200 || len(list) != 14 || res["cacheScope"] != "private" || res["resultType"] != "complete" {
		t.Fatalf("tools/list: %d %v", code, out)
	}
	var names []string
	for _, x := range list {
		tl := x.(map[string]any)
		names = append(names, tl["name"].(string))
		ann := tl["annotations"].(map[string]any)
		if ann["readOnlyHint"] != true || ann["destructiveHint"] != false {
			t.Errorf("%s: annotations %v", tl["name"], ann)
		}
		if tl["inputSchema"].(map[string]any)["type"] != "object" {
			t.Errorf("%s: input schema", tl["name"])
		}
	}
	want := []string{"search", "device", "what_changed", "impact", "why_down", "alerts", "find", "exposure", "backups",
		"updates", "certificates", "ipam", "notes", "dr_document"}
	if !slices.Equal(names, want) {
		t.Errorf("tools = %v", names)
	}

	// "What goes down if pve-01 dies?"
	im := callTool(t, u, "impact", map[string]any{"device": "pve-01"})
	if n, _ := im["devices_down"].(float64); n < 5 || im["if_down"] != "pve-01" || len(im["services"].([]any)) == 0 {
		t.Errorf("impact of pve-01: %v", im)
	}
	// "What changed on the core switch this week?"
	wc := callTool(t, u, "what_changed", map[string]any{"device": "sw-core-01", "since": "7d"})
	if wc["device"] != "sw-core-01" || wc["total"] == nil {
		t.Errorf("what changed on the core switch: %v", wc)
	}
	if all := callTool(t, u, "what_changed", nil); all["total"].(float64) < 1 {
		t.Errorf("what changed in the lab: %v", all)
	}
	// Paged: names first, at most limit, next_cursor to go on.
	first := callTool(t, u, "search", map[string]any{"query": "-", "limit": 5})
	if n, _ := first["devices_total"].(float64); n < 10 || len(first["devices"].([]any)) != 5 || first["devices_next_cursor"] != "5" {
		t.Errorf("search, paged: %v", first)
	}
	second := callTool(t, u, "search", map[string]any{"query": "-", "limit": 5, "cursor": "5"})
	if mustJSON(second["devices"]) == mustJSON(first["devices"]) {
		t.Error("the second page is the first")
	}

	dev := callTool(t, u, "device", map[string]any{"device": "pve-01"})
	for _, k := range []string{"name", "kind", "model", "addresses", "cables", "guests", "services", "place", "id"} {
		if dev[k] == nil {
			t.Errorf("device pve-01 lacks %s: %v", k, dev)
		}
	}
	if s := mustJSON(dev); strings.Index(s, `"name"`) > strings.Index(s, `"id"`) {
		t.Error("the device answer doesn't name it before its ID")
	}
	byIP := callTool(t, u, "device", map[string]any{"device": "10.10.0.10"})
	if byIP["name"] != "pve-01" {
		t.Errorf("device by address: %v", byIP["name"])
	}

	found := callTool(t, u, "find", map[string]any{"address": "10.10.0.10"})
	devs, _ := found["devices"].([]any)
	if len(devs) == 0 || devs[0].(map[string]any)["name"] != "pve-01" || found["subnet"] == nil {
		t.Errorf("find 10.10.0.10: %v", found)
	} else if devs[0].(map[string]any)["plugged_into"] == nil {
		t.Errorf("find: no switch port for pve-01: %v", devs[0])
	}
	foundMAC := callTool(t, u, "find", map[string]any{"address": "02-00-00-00-06-01"})
	if !strings.Contains(mustJSON(foundMAC), "pve-01") {
		t.Errorf("find by MAC: %v", foundMAC)
	}

	if s := callTool(t, u, "search", map[string]any{"query": "pve"}); len(s["devices"].([]any)) == 0 {
		t.Errorf("search pve: %v", s)
	}
	if w := callTool(t, u, "why_down", nil); w["devices_down"] == nil && w["services_down"] == nil && w["summary"] == nil {
		t.Errorf("why_down: %v", w)
	}
	callTool(t, u, "why_down", map[string]any{"device": "sw-core-01"})
	callTool(t, u, "alerts", map[string]any{"open_only": false})
	callTool(t, u, "exposure", map[string]any{"level": "all"})
	callTool(t, u, "backups", map[string]any{"all": true})
	callTool(t, u, "updates", map[string]any{"all": true})
	callTool(t, u, "certificates", map[string]any{"days": 0})
	ip := callTool(t, u, "ipam", nil)
	subs, _ := ip["subnets"].([]any)
	if len(subs) == 0 {
		t.Fatalf("ipam: %v", ip)
	}
	cidr := subs[0].(map[string]any)["cidr"].(string)
	if one := callTool(t, u, "ipam", map[string]any{"subnet": cidr}); one["cidr"] != cidr {
		t.Errorf("ipam %s: %v", cidr, one)
	}
	notes := callTool(t, u, "notes", nil)
	nl, _ := notes["notes"].([]any)
	if len(nl) == 0 {
		t.Fatalf("notes: %v", notes)
	}
	id := strconv.FormatFloat(nl[0].(map[string]any)["id"].(float64), 'f', 0, 64)
	if n := callTool(t, u, "notes", map[string]any{"id": id}); n["text"] == nil {
		t.Errorf("note %s: %v", id, n)
	}
	callTool(t, u, "notes", map[string]any{"device": "pve-01"})
	dr := callTool(t, u, "dr_document", nil)
	text, _ := dr["part"].(string)
	if !strings.HasPrefix(text, "#") {
		t.Errorf("dr_document: %.200s", text)
	}
	if next, ok := dr["next_cursor"].(string); ok {
		if p2 := callTool(t, u, "dr_document", map[string]any{"cursor": next}); p2["part"] == "" {
			t.Error("dr_document part 2 is empty")
		}
	}

	// Mistakes are the tool's answer, so the model can fix them.
	for _, c := range []map[string]any{
		{"name": "device", "arguments": map[string]any{"device": "no-such-thing"}},
		{"name": "device", "arguments": map[string]any{}},
		{"name": "device", "arguments": map[string]any{"device": "pve-01", "delete": true}},
		{"name": "find", "arguments": map[string]any{"address": "hello"}},
		{"name": "what_changed", "arguments": map[string]any{"since": "last tuesday"}},
		{"name": "alerts", "arguments": map[string]any{"limit": 500}},
	} {
		code, out := mcpPost(t, u, "tools/call", c)
		res, _ := out["result"].(map[string]any)
		if code != 200 || res["isError"] != true {
			t.Errorf("%v: %d %v, want a tool error", c, code, out)
		}
	}
	if code, out := mcpPost(t, u, "tools/call", map[string]any{"name": "restart_device", "arguments": map[string]any{}}); code != 200 ||
		out["error"].(map[string]any)["code"] != float64(-32602) {
		t.Errorf("unknown tool: %d %v", code, out)
	}
}

// Advisories GHSA-hcqj-52x5-c5ch and GHSA-rqxx-8cc7-8m5r: what Rackward flags
// in a note reaches no MCP tool, and the owner still sees all of it.
func TestMCPWithholdsFlaggedNotes(t *testing.T) {
	st := demoStore(t)
	u := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Build: BuildInfo{Version: "v-test"},
		Updates: UpdatesSetup{Store: st, Settings: &feeds.Settings{Store: st}}}).URL
	_, b := do(t, nil, "GET", u+"/api/devices", "")
	var devs []struct{ ID, Name string }
	if err := json.Unmarshal([]byte(b), &devs); err != nil {
		var in struct{ Devices []struct{ ID, Name string } }
		if err := json.Unmarshal([]byte(b), &in); err != nil {
			t.Fatal(err)
		}
		devs = in.Devices
	}
	pve := ""
	for _, d := range devs {
		if d.Name == "pve-01" {
			pve = d.ID
		}
	}
	if pve == "" {
		t.Fatal("no pve-01")
	}
	add := func(subject, title, body string) string {
		t.Helper()
		resp, b := do(t, nil, "POST", u+"/api/notes", mustJSON(map[string]any{"subject": subject, "kind": "note", "title": title, "body": body}), "Content-Type", "application/json")
		if resp.StatusCode/100 != 2 {
			t.Fatalf("add a note: %d %s", resp.StatusCode, b)
		}
		return strconv.FormatInt(decode[NoteDTO](t, b).ID, 10)
	}
	const inText, inTitle, inGone = "PLANTED-text-81c2", "PLANTED-title-4471", "PLANTED-gone-9d03"
	var ids []string
	ids = append(ids, add("", "Router login", "the quokka way in\npassword: "+inText))
	ids = append(ids, add("device:"+pve, "Console token="+inTitle, "ask for quokka"))
	ids = append(ids, add("device:"+pve, "Spare login", "password: "+inGone+" quokka"))
	plain := add("", "Quokka plan", "see [[note:"+ids[1]+"]] and [[device:"+pve+"]]")
	ids = append(ids, plain)

	// Every tool there is, so a new one is covered too.
	_, out := mcpPost(t, u, "tools/list", nil)
	args := map[string][]map[string]any{
		"search": {{"query": "quokka"}, {"query": "login"}, {"query": "planted"}}, "device": {{"device": "pve-01"}}, "impact": {{"device": "pve-01"}},
		"find": {{"address": "10.10.0.10"}}, "notes": {{}, {"query": "quokka"}, {"query": "planted"}, {"device": "pve-01"}},
	}
	for _, id := range ids {
		args["notes"] = append(args["notes"], map[string]any{"id": id})
	}
	read := func(tool string, a map[string]any) string {
		t.Helper()
		all := ""
		for range 20 {
			r := callTool(t, u, tool, a)
			all += mustJSON(r)
			next, _ := r["next_cursor"].(string)
			if next == "" {
				break
			}
			a["cursor"] = next
		}
		return all
	}
	for _, x := range out["result"].(map[string]any)["tools"].([]any) {
		name := x.(map[string]any)["name"].(string)
		if args[name] == nil {
			args[name] = []map[string]any{{}}
		}
		for _, a := range args[name] {
			asked := mustJSON(a)
			if got := read(name, a); strings.Contains(strings.ToUpper(got), "PLANTED-") {
				t.Errorf("%s %s holds a flagged password", name, asked)
			}
		}
	}

	// A flagged note is still listed and found by its title, but not by its text.
	if got := read("notes", map[string]any{"query": "router login"}); !strings.Contains(got, "Router login") {
		t.Errorf("not found by its title: %s", got)
	}
	got := read("notes", map[string]any{"query": "quokka"})
	if !strings.Contains(got, "Quokka plan") || strings.Contains(got, "Router login") || strings.Contains(got, withheldTitle) {
		t.Errorf("a search by a flagged note's text: %s", got)
	}
	if got := read("notes", map[string]any{"query": "withheld"}); strings.Contains(got, withheldTitle) {
		t.Errorf("found by the words that stand for a title: %s", got)
	}
	if got := read("notes", map[string]any{"id": plain}); !strings.Contains(got, "see [[note:") {
		t.Errorf("a note without a secret: %s", got)
	}
	dr := read("dr_document", map[string]any{})
	if strings.Count(dr, "*Withheld: ") != 3 || !strings.Contains(dr, "Quokka plan") {
		t.Errorf("the recovery document: %d withheld", strings.Count(dr, "*Withheld: "))
	}

	// In Rackward itself nothing is taken out.
	_, list := do(t, nil, "GET", u+"/api/notes?q=quokka", "")
	_, doc := do(t, nil, "GET", u+"/api/dr.md", "")
	for _, s := range []string{inText, inTitle, inGone} {
		if !strings.Contains(list, s) || !strings.Contains(doc, s) {
			t.Errorf("the owner no longer sees %s", s)
		}
	}
}

// M31: an mcp token, as a Bearer header, opens /mcp and nothing else; no
// other token or a browser session does.
func TestMCPAuth(t *testing.T) {
	l := newTokenLab(t, nil)
	mcpTok, _ := l.mintScopes(t, "claude", `"mcp"`)
	readTok, _ := l.mintScopes(t, "dash", `"read"`)

	if code, _ := mcpPost(t, l.url, "tools/list", nil); code != 401 {
		t.Errorf("no token: %d", code)
	}
	if code, _ := mcpPost(t, l.url, "tools/list", nil, bearerOf(readTok)...); code != 403 {
		t.Errorf("read token: %d", code)
	}
	if code, out := mcpPost(t, l.url, "tools/list", nil, bearerOf(mcpTok)...); code != 200 || out["result"] == nil {
		t.Errorf("mcp token: %d %v", code, out)
	}
	callTool(t, l.url, "search", map[string]any{"query": "sw"}, bearerOf(mcpTok)...)
	// A signed-in browser isn't enough.
	resp, _ := do(t, l.c, "POST", l.url+"/mcp", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, "Content-Type", "application/json")
	if resp.StatusCode != 401 {
		t.Errorf("browser session: %d", resp.StatusCode)
	}
	// The mcp token reads nothing on /api.
	for _, p := range []string{"/api/summary", "/api/devices", "/metrics"} {
		if resp, _ := do(t, nil, "GET", l.url+p, "", bearerOf(mcpTok)...); resp.StatusCode != 403 {
			t.Errorf("mcp token on %s: %d", p, resp.StatusCode)
		}
	}
	// Never in the address; another site's page can't post.
	if resp, _ := do(t, nil, "POST", l.url+"/mcp?token="+mcpTok, `{}`, "Content-Type", "application/json"); resp.StatusCode != 400 {
		t.Errorf("token in the address: %d", resp.StatusCode)
	}
	if code, _ := mcpPost(t, l.url, "tools/list", nil, append(bearerOf(mcpTok), "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site")...); code != 403 {
		t.Errorf("cross-origin: %d", code)
	}
	// No stream, no session.
	for _, m := range []string{"GET", "DELETE"} {
		if resp, _ := do(t, nil, m, l.url+"/mcp", "", bearerOf(mcpTok)...); resp.StatusCode != 405 {
			t.Errorf("%s /mcp: %d", m, resp.StatusCode)
		}
	}
}

// M31: read-only by construction. The reader serves only GET routes on the
// allow-list, every one of them exists, and a run of every tool changes nothing.
func TestMCPReadOnly(t *testing.T) {
	st, _ := labStore(t)
	h, patterns := build(Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	_ = h
	for p := range mcpRoutes {
		if !strings.HasPrefix(p, "GET /api/") || !slices.Contains(patterns, p) {
			t.Errorf("mcpRoutes: %q isn't a registered GET on /api", p)
		}
		if _, listed := tokenRoutes[p]; !listed && !strings.HasPrefix(p, "GET /api/notes") && p != "GET /api/dr.md" &&
			p != "GET /api/devices/{id}/ports" {
			t.Errorf("mcpRoutes: %q is neither token-readable nor one of the routes 0071 opens to the mcp scope", p)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/devices", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"devices":[]}`)) })
	mux.HandleFunc("GET /api/tokens", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) })
	mux.HandleFunc("POST /api/scan", func(w http.ResponseWriter, _ *http.Request) { t.Error("a write ran") })
	rd := mcpReader{mux: mux}
	if _, err := rd.Get(context.Background(), "/api/devices?q=x"); err != nil {
		t.Errorf("an allowed route: %v", err)
	}
	for _, p := range []string{"/api/tokens", "/api/scan", "/api/sources", "http://other/api/devices", "/healthz", "/api/../api/tokens"} {
		if _, err := rd.Get(context.Background(), p); err == nil {
			t.Errorf("the reader served %s", p)
		}
	}

	l := newTokenLab(t, nil)
	tok, _ := l.mintScopes(t, "ai", `"mcp"`)
	before := countThings(t, l.st)
	for _, c := range mcpToolCalls(l.state.Devices[0].ID) {
		code, out := mcpPost(t, l.url, "tools/call", map[string]any{"name": c.name, "arguments": c.args}, bearerOf(tok)...)
		if code != 200 || out["result"] == nil {
			t.Errorf("%s: %d %v", c.name, code, out)
		}
	}
	if after := countThings(t, l.st); after != before {
		t.Errorf("the lab changed under the MCP tools: %q → %q", before, after)
	}
}

type mcpToolCall struct {
	name string
	args map[string]any
}

// mcpToolCalls is every tool with arguments that make it read the most.
func mcpToolCalls(device string) []mcpToolCall {
	return []mcpToolCall{
		{"search", map[string]any{"query": "a"}},
		{"device", map[string]any{"device": device}},
		{"what_changed", map[string]any{"since": "3650d", "limit": 100}},
		{"impact", map[string]any{"device": device}},
		{"why_down", map[string]any{}},
		{"why_down", map[string]any{"device": device}},
		{"alerts", map[string]any{"open_only": false, "limit": 100}},
		{"find", map[string]any{"address": "10.0.0.1"}},
		{"exposure", map[string]any{"level": "all", "limit": 100}},
		{"backups", map[string]any{"all": true, "limit": 100}},
		{"updates", map[string]any{"all": true, "limit": 100}},
		{"certificates", map[string]any{"days": 0, "limit": 100}},
		{"ipam", map[string]any{"limit": 100}},
		{"notes", map[string]any{"limit": 100}},
		{"dr_document", map[string]any{}},
	}
}
