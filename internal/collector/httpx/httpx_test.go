package httpx

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestGuardRefusesWrites(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer srv.Close()
	c, err := New(Options{AllowWrite: []string{"POST /login"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, tc := range []struct {
		method, path string
		ok           bool
	}{
		{"GET", "/x", true},
		{"POST", "/login", true},
		{"POST", "/rest/system/identity", false},
		{"PATCH", "/login", false},
		{"DELETE", "/x", false},
	} {
		req, _ := http.NewRequestWithContext(ctx, tc.method, srv.URL+tc.path, nil)
		_, _, err := Do(c, req)
		if tc.ok && err != nil {
			t.Errorf("%s %s: %v", tc.method, tc.path, err)
		}
		if !tc.ok && !errors.Is(err, ErrWriteRefused) {
			t.Errorf("%s %s: want refusal, got %v", tc.method, tc.path, err)
		}
	}
	if hits != 2 {
		t.Errorf("server saw %d requests, want 2 (refused writes must never leave the process)", hits)
	}
}

func TestTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	c, _ := New(Options{Timeout: 100 * time.Millisecond})
	start := time.Now()
	if _, err := Get(context.Background(), c, srv.URL); err == nil {
		t.Fatal("want timeout error")
	}
	if time.Since(start) > time.Second {
		t.Errorf("timeout not honoured: %s", time.Since(start))
	}
}

func TestStatusError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusForbidden)
	}))
	defer srv.Close()
	c, _ := New(Options{})
	_, err := Get(context.Background(), c, srv.URL+"/a")
	var se *StatusError
	if !errors.As(err, &se) || se.Code != 403 || !strings.Contains(err.Error(), "privilege") {
		t.Fatalf("got %v", err)
	}
}

// A minimal RFC 7616 server (MD5, qop=auth), like SwitchOS.
func TestDigest(t *testing.T) {
	const user, pass, realm, nonce = "admin", "s3cret", "CRS", "abc123"
	paramRE := regexp.MustCompile(`(\w+)=("[^"]*"|[^,\s]+)`)
	md := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		h := r.Header.Get("Authorization")
		if !strings.HasPrefix(h, "Digest ") {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Digest realm=%q, qop="auth", nonce=%q`, realm, nonce))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p := map[string]string{}
		for _, m := range paramRE.FindAllStringSubmatch(h, -1) {
			p[m[1]] = strings.Trim(m[2], `"`)
		}
		ha1 := md(user + ":" + realm + ":" + pass)
		ha2 := md(r.Method + ":" + p["uri"])
		want := md(ha1 + ":" + nonce + ":" + p["nc"] + ":" + p["cnonce"] + ":auth:" + ha2)
		if p["response"] != want || p["username"] != user {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, "{ok:0x01}")
	}))
	defer srv.Close()

	c, _ := New(Options{Digest: &Credentials{Username: user, Password: pass}})
	for i := range 3 {
		body, err := Get(context.Background(), c, srv.URL+"/sys.b")
		if err != nil || string(body) != "{ok:0x01}" {
			t.Fatalf("request %d: %q %v", i, body, err)
		}
	}
	// First request: challenge + answer; later ones pre-authorised.
	if calls != 4 {
		t.Errorf("server calls = %d, want 4", calls)
	}

	bad, _ := New(Options{Digest: &Credentials{Username: user, Password: "wrong"}})
	if _, err := Get(context.Background(), bad, srv.URL+"/sys.b"); err == nil {
		t.Error("wrong password accepted")
	}
}

func TestAllowRPC(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen = append(seen, string(b))
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c, err := New(Options{AllowRPC: []string{"POST /rpc session-stats", "POST /ubus call system info"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, tc := range []struct {
		path, body string
		ok         bool
	}{
		{"/rpc", `{"method":"session-stats","arguments":{}}`, true},
		{"/rpc", `{"method":"torrent-remove","arguments":{}}`, false},
		{"/rpc", `[{"method":"session-stats"},{"method":"torrent-start"}]`, false},
		{"/rpc", `[{"method":"session-stats"},{"method":"session-stats"}]`, true},
		{"/rpc", `not json`, false},
		{"/rpc", `{"params":[]}`, false},
		{"/other", `{"method":"session-stats"}`, false},
		{"/ubus", `{"jsonrpc":"2.0","method":"call","params":["0000","system","info",{}]}`, true},
		{"/ubus", `{"jsonrpc":"2.0","method":"call","params":["0000","file","write",{}]}`, false},
		{"/ubus", `{"jsonrpc":"2.0","method":"call","params":["0000"]}`, false},
	} {
		req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+tc.path, strings.NewReader(tc.body))
		_, _, err := Do(c, req)
		if tc.ok && err != nil {
			t.Errorf("%s %s: %v", tc.path, tc.body, err)
		}
		if !tc.ok && !errors.Is(err, ErrWriteRefused) {
			t.Errorf("%s %s: want refusal, got %v", tc.path, tc.body, err)
		}
	}
	if len(seen) != 3 || !strings.Contains(seen[0], "session-stats") {
		t.Errorf("server saw %q, want the 3 allowed calls with their bodies intact", seen)
	}
}

// TestAllowGraphQLAndCmd: a GraphQL request passes as "query" only when it
// holds no mutation or subscription; a {"cmd": …} body is named "cmd <name>".
func TestAllowGraphQLAndCmd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) }))
	defer srv.Close()
	c, err := New(Options{AllowRPC: []string{"POST /graphql query", "POST /api/ cmd status"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, tc := range []struct {
		path, body string
		ok         bool
	}{
		{"/graphql", `{"query":"{ stats { scene_count } }"}`, true},
		{"/graphql", `{"query":"query Counts { a: chapters(condition: {isRead: true}) { totalCount } }","operationName":"Counts"}`, true},
		{"/graphql", `{"query":"query q($id: Int!) { category(id: $id) { name } } # mutation in a comment"}`, true},
		{"/graphql", `{"query":"{ s(name: \"mutation\") { a } }"}`, true},
		{"/graphql", `{"query":"mutation { deleteScene(id: 1) }"}`, false},
		{"/graphql", `{"query":"query a { x } mutation b { y }"}`, false},
		{"/graphql", `{"query":"subscription { jobsUpdated { id } }"}`, false},
		{"/graphql", `{"query":"{ a(s: \"\"\"x\"\"\") }"}`, false},
		{"/api/", `{"cmd":"status","token":"x"}`, true},
		{"/api/", `{"cmd":"update.m3u"}`, false},
		{"/api/", `{"cmd":""}`, false},
	} {
		req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+tc.path, strings.NewReader(tc.body))
		_, _, err := Do(c, req)
		if tc.ok && err != nil {
			t.Errorf("%s %s: %v", tc.path, tc.body, err)
		}
		if !tc.ok && !errors.Is(err, ErrWriteRefused) {
			t.Errorf("%s %s: want refusal, got %v", tc.path, tc.body, err)
		}
	}
}

// TestAllowBodyAndPattern: AllowBody passes only the exact body; a "*" in
// AllowWrite matches within one path segment.
func TestAllowBodyAndPattern(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen = append(seen, r.URL.Path+" "+string(b))
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c, err := New(Options{AllowBody: []string{"POST /action.php mode=list"},
		AllowWrite: []string{"POST /t_*/downloadsV2/queryPackages"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, tc := range []struct {
		path, body string
		ok         bool
	}{
		{"/action.php", `mode=list`, true},
		{"/action.php", `mode=list&cmd=d.erase`, false},
		{"/action.php", `mode=remove`, false},
		{"/action.php", ``, false},
		{"/t_abc_123/downloadsV2/queryPackages", `x`, true},
		{"/t_abc/x/downloadsV2/queryPackages", `x`, false},
		{"/t_abc_123/downloadsV2/removeLinks", `x`, false},
	} {
		req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+tc.path, strings.NewReader(tc.body))
		_, _, err := Do(c, req)
		if tc.ok && err != nil {
			t.Errorf("%s %s: %v", tc.path, tc.body, err)
		}
		if !tc.ok && !errors.Is(err, ErrWriteRefused) {
			t.Errorf("%s %s: want refusal, got %v", tc.path, tc.body, err)
		}
	}
	if len(seen) != 2 || seen[0] != "/action.php mode=list" {
		t.Errorf("server saw %q, want the 2 allowed requests with their bodies intact", seen)
	}
}

// TestAllowForm: AllowForm passes the exact path and query with a form of the
// listed fields only (UrBackup, M34); RPCNames names an openmediavault call
// "<service>.<method>".
func TestAllowForm(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen = append(seen, r.URL.RequestURI()+" "+string(b))
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c, err := New(Options{AllowForm: []string{"POST /x?a=status ses", "POST /x?a=login username password ses"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, tc := range []struct {
		uri, body string
		ok        bool
	}{
		{"/x?a=status", `ses=abc`, true},
		{"/x?a=status", ``, true},
		{"/x?a=login", `username=u&password=p`, true},
		{"/x?a=status", `ses=abc&clientid=1&remove=true`, false},
		{"/x?a=status&remove=1", `ses=abc`, false},
		{"/x?a=settings", `ses=abc`, false},
		{"/x", `a=status&ses=abc`, false},
	} {
		req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+tc.uri, strings.NewReader(tc.body))
		_, _, err := Do(c, req)
		if tc.ok && err != nil {
			t.Errorf("%s %s: %v", tc.uri, tc.body, err)
		}
		if !tc.ok && !errors.Is(err, ErrWriteRefused) {
			t.Errorf("%s %s: want refusal, got %v", tc.uri, tc.body, err)
		}
	}
	if len(seen) != 3 {
		t.Errorf("server saw %q, want the 3 allowed requests", seen)
	}
	names, err := RPCNames([]byte(`{"service":"smart","method":"getListBg","params":{"limit":-1}}`))
	if err != nil || len(names) != 1 || names[0] != "smart.getListBg" {
		t.Errorf("openmediavault call named %q, %v", names, err)
	}
}
