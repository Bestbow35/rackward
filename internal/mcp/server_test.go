package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// fakeReader answers a few routes with fixed JSON and records every path.
type fakeReader struct {
	routes map[string]string
	paths  []string
}

func (f *fakeReader) Get(_ context.Context, path string) ([]byte, error) {
	f.paths = append(f.paths, path)
	base, _, _ := strings.Cut(path, "?")
	if b, ok := f.routes[base]; ok {
		return []byte(b), nil
	}
	return nil, &HTTPError{Status: 404, Message: "no such thing"}
}

func newFake() *fakeReader {
	return &fakeReader{routes: map[string]string{
		"/api/devices": `{"devices":[
			{"id":"dev_1","name":"sw-core-01","kind":"switch","vendor":"Ubiquiti","model":"USW","mgmt_ip":"10.0.0.2","macs":["02:00:00:00:00:02"],"status":"up","present":true},
			{"id":"dev_2","name":"pve-01","kind":"server","mgmt_ip":"10.0.0.10","status":"down","present":true},
			{"id":"dev_3","name":"pve-02","kind":"server","status":"up","present":true}]}`,
		"/api/services": `{"services":[]}`,
		"/api/notes":    `{"notes":[]}`,
		"/api/devices/dev_1": `{"id":"dev_1","name":"sw-core-01","kind":"switch","status":"up","present":true,
			"links":[{"status":"up","speed_mbps":10000,"local":{"label":"Port 25"},"remote":{"device_id":"dev_2","label":"eno1"},"remote_name":"pve-01"}],
			"place":{"rack":"rack-01 · U9"}}`,
		"/api/devices/dev_1/versions": `{"items":[]}`,
	}}
}

type call struct {
	method  string
	params  map[string]any
	modern  bool
	headers map[string]string
}

func post(t *testing.T, s http.Handler, c call) (int, map[string]any) {
	t.Helper()
	if c.params == nil {
		c.params = map[string]any{}
	}
	if c.modern {
		c.params["_meta"] = map[string]any{metaVersion: Modern, metaCapabilities: map[string]any{}}
	}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": c.method, "params": c.params})
	req := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if c.modern {
		req.Header.Set("MCP-Protocol-Version", Modern)
		req.Header.Set("Mcp-Method", c.method)
		if n, ok := c.params["name"].(string); ok {
			req.Header.Set("Mcp-Name", n)
		}
	}
	for k, v := range c.headers {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func errCode(out map[string]any) float64 {
	e, _ := out["error"].(map[string]any)
	c, _ := e["code"].(float64)
	return c
}

func TestModernProtocol(t *testing.T) {
	s := &Server{Reader: newFake(), Version: "v1"}
	code, out := post(t, s, call{method: "server/discover", modern: true})
	res, _ := out["result"].(map[string]any)
	if code != 200 || out["id"] != float64(7) || res["resultType"] != "complete" || res["cacheScope"] != "private" ||
		res["ttlMs"] == nil || res["capabilities"].(map[string]any)["tools"] == nil {
		t.Fatalf("discover: %d %v", code, out)
	}
	if info := res["_meta"].(map[string]any)[metaServerInfo].(map[string]any); info["name"] != "rackward" || info["version"] != "v1" {
		t.Errorf("serverInfo: %v", info)
	}
	if v := res["supportedVersions"].([]any); v[0] != Modern || len(v) != 4 {
		t.Errorf("supportedVersions: %v", v)
	}
	if _, out := post(t, s, call{method: "tools/list", modern: true}); len(out["result"].(map[string]any)["tools"].([]any)) != len(tools) {
		t.Errorf("tools/list: %v", out)
	}

	for name, c := range map[string]struct {
		c      call
		status int
		code   float64
	}{
		"unsupported version": {call{method: "tools/list", params: map[string]any{"_meta": map[string]any{metaVersion: "1900-01-01",
			metaCapabilities: map[string]any{}}}, headers: map[string]string{"MCP-Protocol-Version": "1900-01-01", "Mcp-Method": "tools/list"}}, 400, codeBadVersion},
		"header version differs": {call{method: "tools/list", modern: true, headers: map[string]string{"MCP-Protocol-Version": Legacy}}, 400, codeHeaderMismatch},
		"no Mcp-Method":          {call{method: "tools/list", modern: true, headers: map[string]string{"Mcp-Method": ""}}, 400, codeHeaderMismatch},
		"Mcp-Method differs":     {call{method: "tools/list", modern: true, headers: map[string]string{"Mcp-Method": "tools/call"}}, 400, codeHeaderMismatch},
		"Mcp-Name differs": {call{method: "tools/call", modern: true, params: map[string]any{"name": "search", "arguments": map[string]any{"query": "x"}},
			headers: map[string]string{"Mcp-Name": "device"}}, 400, codeHeaderMismatch},
		"no capabilities": {call{method: "tools/list", params: map[string]any{"_meta": map[string]any{metaVersion: Modern}},
			headers: map[string]string{"MCP-Protocol-Version": Modern, "Mcp-Method": "tools/list"}}, 400, codeInvalidParams},
		"modern header, no _meta": {call{method: "tools/list", headers: map[string]string{"MCP-Protocol-Version": Modern}}, 400, codeInvalidParams},
		"initialize is legacy":    {call{method: "initialize", modern: true}, 404, codeNoMethod},
		"ping is gone":            {call{method: "ping", modern: true}, 404, codeNoMethod},
		"unknown method":          {call{method: "resources/list", modern: true}, 404, codeNoMethod},
		"unknown tool": {call{method: "tools/call", modern: true, params: map[string]any{"name": "reboot", "arguments": map[string]any{}}},
			200, codeInvalidParams},
		"cursor on tools/list": {call{method: "tools/list", modern: true, params: map[string]any{"cursor": "1"}}, 200, codeInvalidParams},
	} {
		code, out := post(t, s, c.c)
		if code != c.status || errCode(out) != c.code {
			t.Errorf("%s: %d %v, want %d / %v", name, code, out, c.status, c.code)
		}
	}
	// The unsupported-version error names what is supported.
	_, out = post(t, s, call{method: "tools/list", params: map[string]any{"_meta": map[string]any{metaVersion: "1900-01-01", metaCapabilities: map[string]any{}}},
		headers: map[string]string{"MCP-Protocol-Version": "1900-01-01", "Mcp-Method": "tools/list"}})
	if d := out["error"].(map[string]any)["data"].(map[string]any); d["requested"] != "1900-01-01" || len(d["supported"].([]any)) != 4 {
		t.Errorf("version error data: %v", d)
	}
	// Base64-encoded header values are decoded before comparing.
	if code, _ := post(t, s, call{method: "tools/list", modern: true, headers: map[string]string{"Mcp-Method": "=?base64?dG9vbHMvbGlzdA==?="}}); code != 200 {
		t.Errorf("base64 Mcp-Method: %d", code)
	}
}

func TestLegacyProtocol(t *testing.T) {
	s := &Server{Reader: newFake(), Version: "v1"}
	code, out := post(t, s, call{method: "initialize", params: map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "old", "version": "1"}}})
	res, _ := out["result"].(map[string]any)
	if code != 200 || res["protocolVersion"] != "2025-06-18" || res["serverInfo"].(map[string]any)["name"] != "rackward" || res["instructions"] == "" {
		t.Fatalf("initialize: %d %v", code, out)
	}
	if _, out := post(t, s, call{method: "initialize", params: map[string]any{"protocolVersion": "2024-01-01"}}); out["result"].(map[string]any)["protocolVersion"] != Legacy {
		t.Errorf("an unknown version gets the newest legacy one: %v", out)
	}
	hdr := map[string]string{"MCP-Protocol-Version": "2025-06-18"}
	if code, out := post(t, s, call{method: "ping", headers: hdr}); code != 200 || out["result"] == nil {
		t.Errorf("ping: %d %v", code, out)
	}
	if code, out := post(t, s, call{method: "tools/call", headers: hdr, params: map[string]any{"name": "device", "arguments": map[string]any{"device": "sw-core"}}}); code != 200 ||
		out["result"].(map[string]any)["isError"] == true {
		t.Errorf("legacy tools/call: %d %v", code, out)
	}
	if code, out := post(t, s, call{method: "tools/list", headers: map[string]string{"MCP-Protocol-Version": "2023-01-01"}}); code != 400 || errCode(out) != codeBadVersion {
		t.Errorf("unknown header version: %d %v", code, out)
	}
	if code, out := post(t, s, call{method: "nope", headers: hdr}); code != 200 || errCode(out) != codeNoMethod {
		t.Errorf("legacy unknown method: %d %v", code, out)
	}
}

func TestTransport(t *testing.T) {
	s := &Server{Reader: newFake()}
	send := func(method, ct, body string) (int, string, http.Header) {
		req := httptest.NewRequest(method, "/mcp", strings.NewReader(body))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String(), rec.Header()
	}
	for _, m := range []string{"GET", "DELETE", "PUT"} {
		if code, _, h := send(m, "", ""); code != 405 || h.Get("Allow") != "POST" {
			t.Errorf("%s: %d", m, code)
		}
	}
	for name, c := range map[string]struct {
		ct, body string
		code     int
	}{
		"notification":  {"application/json", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, 202},
		"client answer": {"application/json", `{"jsonrpc":"2.0","id":3,"result":{}}`, 202},
		"batch":         {"application/json", `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, 400},
		"not json":      {"application/json", `{nope`, 400},
		"wrong version": {"application/json", `{"jsonrpc":"1.0","id":1,"method":"ping"}`, 400},
		"text/plain":    {"text/plain", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, 415},
		"too big":       {"application/json", `{"jsonrpc":"2.0","id":1,"method":"ping","x":"` + strings.Repeat("a", MaxBody) + `"}`, 413},
		"charset ok":    {"application/json; charset=utf-8", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, 200},
	} {
		if code, body, _ := send("POST", c.ct, c.body); code != c.code {
			t.Errorf("%s: %d %s, want %d", name, code, body, c.code)
		}
	}
	if _, body, _ := send("POST", "application/json", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); body != "" {
		t.Errorf("a notification got a body: %q", body)
	}
}

func TestToolsHelpers(t *testing.T) {
	ctx := context.Background()
	f := newFake()
	for ref, want := range map[string]string{"sw-core-01": "dev_1", "SW-CORE-01": "dev_1", "10.0.0.10": "dev_2", "dev_3": "dev_3",
		"02-00-00-00-00-02": "dev_1", "core": "dev_1"} {
		if d, err := resolveDevice(ctx, f, ref); err != nil || d.ID != want {
			t.Errorf("resolveDevice(%q) = %v, %v; want %s", ref, d.ID, err, want)
		}
	}
	if _, err := resolveDevice(ctx, f, "pve"); err == nil || !strings.Contains(err.Error(), "matches 2 devices: pve-01, pve-02") {
		t.Errorf("ambiguous: %v", err)
	}
	if _, err := resolveDevice(ctx, f, "nas"); err == nil || !strings.Contains(err.Error(), "use search") {
		t.Errorf("unknown: %v", err)
	}
	b, _ := json.Marshal(O{{"name", "a"}, {"empty", ""}, {"nil", nil}, {"none", []string{}}, {"zero", 0}, {"no", false}, {"id", "x"}})
	if string(b) != `{"name":"a","zero":0,"no":false,"id":"x"}` {
		t.Errorf("O: %s", b)
	}
	items := []int{1, 2, 3, 4, 5}
	pg, f2, err := page(args{"limit": 2, "cursor": "2"}, items)
	if err != nil || len(pg) != 2 || pg[0] != 3 || f2[1].V != "4" {
		t.Errorf("page: %v %v %v", pg, f2, err)
	}
	if _, _, err := page(args{"cursor": "99"}, items); err == nil {
		t.Error("a cursor past the end")
	}
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	for in, want := range map[string]time.Time{"": now.AddDate(0, 0, -7), "24h": now.Add(-24 * time.Hour), "2w": now.AddDate(0, 0, -14),
		"2026-12-01": time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)} {
		if got, err := parseSince(in, now); err != nil || !got.Equal(want) {
			t.Errorf("parseSince(%q) = %v, %v", in, got, err)
		}
	}
	if _, err := parseSince("soon", now); err == nil {
		t.Error("parseSince accepted soon")
	}
	if normMAC("02:00:00:AA:bb:0c") != "02:00:00:aa:bb:0c" || normMAC("0200.00aa.bb0c") != "02:00:00:aa:bb:0c" || normMAC("10.0.0.1") != "" {
		t.Error("normMAC")
	}
	if cutUTF8("héllo", 2) != "h" {
		t.Errorf("cutUTF8 cut a rune: %q", cutUTF8("héllo", 2))
	}
	if headerSafe("tools/call") != "tools/call" || headerSafe("näme") != "=?base64?bsOkbWU=?=" {
		t.Errorf("headerSafe: %q", headerSafe("näme"))
	}
	// Every tool is described the way 2026-07-28 wants: an object schema, read-only hints, a name it allows.
	for _, tl := range tools {
		d := tl.describe()
		if !nameOK(tl.Name) || d["inputSchema"].(map[string]any)["type"] != "object" || d["annotations"].(map[string]any)["readOnlyHint"] != true {
			t.Errorf("tool %s: %v", tl.Name, d)
		}
	}
}

func nameOK(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, c := range s {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("_.-", c)
		if !ok {
			return false
		}
	}
	return true
}

// The bridge relays a legacy client's session line by line: the version
// initialize agreed on goes in later headers, a notification gets no line
// back, and an HTTP refusal becomes a JSON-RPC error for the client.
func TestBridge(t *testing.T) {
	s := &Server{Reader: newFake(), Version: "v1"}
	var sawVersion, sawAuth, sawName []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawVersion = append(sawVersion, r.Header.Get("MCP-Protocol-Version"))
		sawAuth = append(sawAuth, r.Header.Get("Authorization"))
		sawName = append(sawName, r.Header.Get("Mcp-Name"))
		if strings.Contains(r.Header.Get("Mcp-Name"), "forbidden") {
			http.Error(w, `{"error":"this token has no mcp scope"}`, http.StatusForbidden)
			return
		}
		s.ServeHTTP(w, r)
	}))
	defer srv.Close()
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		``,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"device","arguments":{"device":"sw-core-01"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"forbidden","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/list","params":{"_meta":{"` + metaVersion + `":"` + Modern + `","` + metaCapabilities + `":{}}}}`,
		`not json`,
	}, "\n")
	var out bytes.Buffer
	b := &Bridge{URL: srv.URL + "/mcp", Token: "rwt_test", Client: srv.Client()}
	if err := b.Run(context.Background(), strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("%d lines back:\n%s", len(lines), out.String())
	}
	var replies []map[string]any
	for _, l := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("not a JSON line: %s", l)
		}
		replies = append(replies, m)
	}
	if replies[0]["result"].(map[string]any)["protocolVersion"] != "2025-06-18" {
		t.Errorf("initialize: %v", replies[0])
	}
	if replies[1]["id"] != float64(2) || replies[1]["result"].(map[string]any)["isError"] == true {
		t.Errorf("tools/call: %v", replies[1])
	}
	if e, _ := replies[2]["error"].(map[string]any); replies[2]["id"] != float64(3) || !strings.Contains(e["message"].(string), "HTTP 403: this token has no mcp scope") {
		t.Errorf("a refusal: %v", replies[2])
	}
	if replies[3]["id"] != float64(4) || replies[3]["result"] == nil {
		t.Errorf("modern through the bridge: %v", replies[3])
	}
	if errCode(replies[4]) != codeParse {
		t.Errorf("not json: %v", replies[4])
	}
	if sawVersion[0] != "" || sawVersion[1] != "2025-06-18" || sawVersion[2] != "2025-06-18" || sawVersion[4] != Modern {
		t.Errorf("versions sent: %q", sawVersion)
	}
	if sawAuth[0] != "Bearer rwt_test" || sawName[2] != "device" {
		t.Errorf("headers: %q %q", sawAuth, sawName)
	}
}

// Read-only by construction: internal/mcp depends on no Rackward package, so
// it can't reach internal/actions, the store or a write route; it only has
// the Reader it's given.
func TestImportsNothingOfRackward(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Skipf("go list: %v", err)
	}
	for _, p := range strings.Split(string(out), "\n") {
		if strings.Contains(p, "/rackward/internal/") && !strings.HasSuffix(p, "/internal/mcp") {
			t.Errorf("internal/mcp depends on %s", p)
		}
	}
}
