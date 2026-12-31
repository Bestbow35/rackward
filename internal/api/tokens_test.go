package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// tokenLab is a password-mode server over the lab store, with a person logged
// in (c) and the audit trail captured.
type tokenLab struct {
	url   string
	st    *store.Store
	state *diff.State
	c     *http.Client
	sink  *auditSink
	hash  []byte
}

func newTokenLab(t *testing.T, mut func(*Deps)) *tokenLab {
	t.Helper()
	st, state := labStore(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte("correct horse"), bcrypt.MinCost)
	l := &tokenLab{st: st, state: state, sink: &auditSink{}, hash: hash}
	d := Deps{Data: st, Audit: l.sink.record, Auth: AuthConfig{Mode: AuthPassword, PasswordHash: hash, Tokens: st}}
	if mut != nil {
		mut(&d)
	}
	srv := apiServer(t, d)
	l.url, l.c = srv.URL, jarClient(t)
	if resp, _ := do(t, l.c, "POST", l.url+"/api/login", `{"password":"correct horse"}`); resp.StatusCode != 200 {
		t.Fatalf("login: %d", resp.StatusCode)
	}
	return l
}

// mint makes a token as the logged-in person and returns its secret and ID.
func (l *tokenLab) mint(t *testing.T, name string) (string, int64) {
	t.Helper()
	return l.mintScopes(t, name, `"read"`)
}

// mintScopes is mint with the scopes given, already quoted: `"read","metrics"`.
func (l *tokenLab) mintScopes(t *testing.T, name, scopes string) (string, int64) {
	t.Helper()
	resp, body := do(t, l.c, "POST", l.url+"/api/tokens", `{"name":"`+name+`","scopes":[`+scopes+`]}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("make token: %d %s", resp.StatusCode, body)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Error("a response holding a secret must not be cached")
	}
	m := decode[TokenMade](t, body)
	return m.Token, m.Item.ID
}

func bearerOf(secret string) []string { return []string{"Authorization", "Bearer " + secret} }

func TestTokenLifecycle(t *testing.T) {
	l := newTokenLab(t, nil)
	secret, id := l.mint(t, "homepage")
	if !strings.HasPrefix(secret, "rwt_") || len(secret) < 40 {
		t.Fatalf("secret = %q", secret)
	}

	// Only the SHA-256 is stored, never the secret.
	sum := sha256.Sum256([]byte(secret))
	if tok, err := l.st.TokenByHash(context.Background(), hex.EncodeToString(sum[:])); err != nil || tok.ID != id || tok.Hint != secret[len(secret)-4:] {
		t.Fatalf("stored token = %+v, %v", tok, err)
	}

	// It feeds a widget.
	resp, body := do(t, nil, "GET", l.url+"/api/summary", "", bearerOf(secret)...)
	if resp.StatusCode != 200 {
		t.Fatalf("summary with token: %d %s", resp.StatusCode, body)
	}
	if s := decode[Summary](t, body); s.V != 1 || s.Devices.Total == 0 {
		t.Fatalf("summary = %+v", s)
	}
	// Its use is recorded.
	_, body = do(t, l.c, "GET", l.url+"/api/tokens", "")
	list := decode[TokenList](t, body)
	if !list.Enabled || len(list.Tokens) != 1 || list.Tokens[0].LastUsed == nil || list.Tokens[0].Status != "active" ||
		list.Tokens[0].LastFrom == "" || !slices.Equal(list.Tokens[0].Scopes, []string{"read"}) {
		t.Fatalf("list = %+v", list)
	}
	if strings.Contains(body, secret) {
		t.Fatal("the secret came back in the list")
	}

	// A wrong one is refused, a missing one too.
	if resp, _ := do(t, nil, "GET", l.url+"/api/summary", "", bearerOf("rwt_nope")...); resp.StatusCode != 401 {
		t.Errorf("wrong token: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "GET", l.url+"/api/summary", ""); resp.StatusCode != 401 {
		t.Errorf("no token: %d", resp.StatusCode)
	}
	// A token can't be a cookie login for something else: a bad one ends the request even with a good cookie.
	if resp, _ := do(t, l.c, "GET", l.url+"/api/summary", "", bearerOf("rwt_nope")...); resp.StatusCode != 401 {
		t.Errorf("bad token with a good cookie: %d", resp.StatusCode)
	}
	// Other schemes aren't ours (a proxy's Basic login passes through).
	if resp, _ := do(t, l.c, "GET", l.url+"/api/summary", "", "Authorization", "Basic Zm9vOmJhcg=="); resp.StatusCode != 200 {
		t.Errorf("basic header with a cookie: %d", resp.StatusCode)
	}

	// Duplicates, bad input.
	for body, want := range map[string]int{
		`{"name":"HomePage","scopes":["read"]}`:                        409,
		`{"name":"","scopes":["read"]}`:                                400,
		`{"name":"x","scopes":[]}`:                                     400,
		`{"name":"x","scopes":["write"]}`:                              400,
		`{"name":"x","scopes":["read"],"expires_days":3}`:              400,
		`{"name":"x","scopes":["read"],"surprise":1}`:                  400,
		`{"name":"` + strings.Repeat("a", 65) + `","scopes":["read"]}`: 400,
	} {
		if resp, b := do(t, l.c, "POST", l.url+"/api/tokens", body); resp.StatusCode != want {
			t.Errorf("POST %s: %d %s, want %d", body, resp.StatusCode, b, want)
		}
	}
	// A token with an expiry.
	resp, body = do(t, l.c, "POST", l.url+"/api/tokens", `{"name":"ha","scopes":["read","read"],"expires_days":30}`)
	if resp.StatusCode != 201 {
		t.Fatalf("with expiry: %d %s", resp.StatusCode, body)
	}
	if m := decode[TokenMade](t, body); m.Item.Expires == nil || !slices.Equal(m.Item.Scopes, []string{"read"}) ||
		m.Item.Expires.Before(time.Now().AddDate(0, 0, 29)) {
		t.Fatalf("made = %+v", m.Item)
	}

	// Revoking stops it on the next request.
	if resp, _ := do(t, l.c, "DELETE", l.url+"/api/tokens/"+itoa(id), ""); resp.StatusCode != 204 {
		t.Fatalf("revoke: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "GET", l.url+"/api/summary", "", bearerOf(secret)...); resp.StatusCode != 401 {
		t.Errorf("revoked token: %d", resp.StatusCode)
	}
	if resp, _ := do(t, l.c, "DELETE", l.url+"/api/tokens/9999", ""); resp.StatusCode != 404 {
		t.Errorf("revoke unknown: %d", resp.StatusCode)
	}
	_, body = do(t, l.c, "GET", l.url+"/api/tokens", "")
	var revoked int
	for _, tk := range decode[TokenList](t, body).Tokens {
		if tk.Status == "revoked" && tk.ID == id && tk.Revoked != nil {
			revoked++
		}
	}
	if revoked != 1 {
		t.Errorf("the list doesn't show the revoked token: %s", body)
	}
	// The name is free again once it is revoked.
	l.mint(t, "homepage")

	// Creating and revoking are logged by name, never with the secret.
	var actions []string
	for _, e := range l.sink.all() {
		if strings.Contains(e.Message, secret) {
			t.Fatalf("the secret reached the log: %+v", e)
		}
		if strings.HasPrefix(e.Action, "token_") {
			actions = append(actions, e.Action+"|"+e.Actor+"|"+e.Message)
		}
	}
	want := []string{`token_created|admin|Made API token "homepage" (read)`, `token_revoked|admin|Revoked API token "homepage"`}
	for _, w := range want {
		if !slices.Contains(actions, w) {
			t.Errorf("log lacks %q, has %q", w, actions)
		}
	}
}

func TestExpiredTokenIsRefused(t *testing.T) {
	l := newTokenLab(t, nil)
	secret, _ := l.mint(t, "old")
	// Make it already expired.
	past := time.Now().Add(-time.Hour)
	other := "rwt_expired-for-the-test"
	h := sha256.Sum256([]byte(other))
	if _, err := l.st.CreateToken(context.Background(), store.APIToken{Name: "gone", Hint: "test", Scopes: []string{"read"},
		Created: past.Add(-time.Hour), Expires: &past}, hex.EncodeToString(h[:])); err != nil {
		t.Fatal(err)
	}
	if resp, _ := do(t, nil, "GET", l.url+"/api/summary", "", bearerOf(other)...); resp.StatusCode != 401 {
		t.Errorf("expired token: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "GET", l.url+"/api/summary", "", bearerOf(secret)...); resp.StatusCode != 200 {
		t.Errorf("live token: %d", resp.StatusCode)
	}
}

func TestTokenNeverInAURL(t *testing.T) {
	l := newTokenLab(t, nil)
	secret, _ := l.mint(t, "homepage")
	for _, q := range []string{"token=", "access_token=", "key=", "x="} {
		// Even with a good login: the address would end up in logs and history.
		if resp, _ := do(t, l.c, "GET", l.url+"/api/summary?"+q+secret, ""); resp.StatusCode != 400 {
			t.Errorf("?%s<token>: %d, want 400", q, resp.StatusCode)
		}
	}
	if resp, _ := do(t, l.c, "GET", l.url+"/api/summary?window=24h", ""); resp.StatusCode != 200 {
		t.Errorf("an ordinary query: %d", resp.StatusCode)
	}
}

// Bad tokens count towards a limiter of their own: a dashboard with a stale
// token must not lock its owner out of the login page from the same address.
func TestBadTokensAreLimited(t *testing.T) {
	l := newTokenLab(t, nil)
	for i := range loginFailLimit {
		if resp, _ := do(t, nil, "GET", l.url+"/api/summary", "", bearerOf("rwt_bad"+string(rune('a'+i)))...); resp.StatusCode != 401 {
			t.Fatalf("bad token %d: %d", i, resp.StatusCode)
		}
	}
	resp, _ := do(t, nil, "GET", l.url+"/api/summary", "", bearerOf("rwt_bad")...)
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("after %d bad tokens: %d", loginFailLimit, resp.StatusCode)
	}
	if resp, _ := do(t, nil, "POST", l.url+"/api/login", `{"password":"correct horse"}`); resp.StatusCode != 200 {
		t.Errorf("login after bad tokens: %d", resp.StatusCode)
	}
	var failed, blocked int
	for _, e := range l.sink.all() {
		switch e.Action {
		case "token_failed":
			failed++
		case "token_blocked":
			blocked++
		}
	}
	if failed != loginFailLimit || blocked != 1 {
		t.Errorf("log: %d failed, %d blocked", failed, blocked)
	}
}

// In proxy mode a token works from any address (a dashboard doesn't come
// through the proxy), and without one the proxy's header is still needed.
func TestTokenInProxyMode(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthProxy, ProxyHeader: "Remote-User", Tokens: st,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}}}) // the test client isn't one
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/summary", "", "Remote-User", "alice"); resp.StatusCode != 401 {
		t.Fatalf("header from an untrusted address: %d", resp.StatusCode)
	}
	secret, _ := mintDirect(t, st, "dash")
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/summary", "", bearerOf(secret)...); resp.StatusCode != 200 {
		t.Errorf("token: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "POST", srv.URL+"/api/layout", `{}`, bearerOf(secret)...); resp.StatusCode != 403 {
		t.Errorf("token write: %d", resp.StatusCode)
	}
}

// With no login, nothing is asked for: tokens aren't needed and can't be made.
func TestTokensNeedALogin(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone, Tokens: st}})
	_, body := do(t, nil, "GET", srv.URL+"/api/tokens", "")
	if l := decode[TokenList](t, body); l.Enabled || l.Mode != AuthNone || len(l.Tokens) != 0 || len(l.Scopes) == 0 {
		t.Errorf("list = %+v", l)
	}
	if resp, _ := do(t, nil, "POST", srv.URL+"/api/tokens", `{"name":"x","scopes":["read"]}`); resp.StatusCode != 409 {
		t.Errorf("make with no login: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/summary", ""); resp.StatusCode != 200 {
		t.Errorf("summary with no login: %d", resp.StatusCode)
	}
}

// mintDirect stores a token without going through the API.
func mintDirect(t *testing.T, st *store.Store, name string) (string, int64) {
	t.Helper()
	secret, err := newTokenSecret()
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateToken(context.Background(), store.APIToken{Name: name, Hint: secret[len(secret)-4:], Scopes: []string{ScopeRead},
		Created: time.Now().UTC()}, hashToken(secret))
	if err != nil {
		t.Fatal(err)
	}
	return secret, id
}

// concrete turns a route pattern into a request: the method and a path with
// every {wildcard} filled in.
func concrete(pattern string, id string) (method, path string) {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		return "GET", pattern
	}
	for {
		i := strings.Index(path, "{")
		if i < 0 {
			break
		}
		j := strings.Index(path[i:], "}")
		path = path[:i] + id + path[i+j+1:]
	}
	return method, path
}

// TestTokensNeverWrite walks every route the server registers. A token is
// refused on all of them but the GETs on its scope's list, before the
// handler runs, and the lab is unchanged afterwards.
func TestTokensNeverWrite(t *testing.T) {
	st, state := labStore(t)
	d := Deps{Data: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Store: fakeStore{}, Web: site,
		Auth: AuthConfig{Mode: AuthPassword, PasswordHash: []byte("x"), Tokens: st}}
	h, patterns := build(d)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	secret, _ := mintDirect(t, st, "walker")

	if len(patterns) < 100 {
		t.Fatalf("only %d routes found: the walk is not seeing the mux", len(patterns))
	}
	// Every allowed route exists, is a GET on /api, and isn't one of the families that hold secrets.
	never := []string{"/api/session", "/api/login", "/api/logout", "/api/setup", "/api/account", "/api/tokens", "/api/sources",
		"/api/notes", "/api/attachments", "/api/credentials", "/api/configs", "/api/logs", "/api/dr", "/api/shares",
		"/api/showcase", "/api/actions", "/api/settings", "/api/stream", "/api/media/apps", "/api/media/test",
		"/api/media/suggestions", "/api/alerts/targets", "/api/alerts/test", "/api/alerts/rules", "/api/catalog", "/api/portmap",
		"/api/labels", "/api/scan", "/api/about", "/api/home/icon"}
	for p, scope := range tokenRoutes {
		if !slices.Contains(patterns, p) {
			t.Errorf("tokenRoutes lists %q, which no route has", p)
		}
		onAPI := strings.HasPrefix(p, "GET /api/") || (p == "GET /metrics" && scope == ScopeMetrics)
		if !onAPI || !scopeKnown(scope) {
			t.Errorf("tokenRoutes: %q → %q", p, scope)
		}
		for _, n := range never {
			if strings.Contains(p, n) {
				t.Errorf("tokenRoutes lists %q, under %s", p, n)
			}
		}
	}

	before := countThings(t, st)
	walked, allowed, readRoutes := 0, 0, 0
	for _, scope := range tokenRoutes {
		if scope == ScopeRead {
			readRoutes++
		}
	}
	for _, p := range patterns {
		method, path := concrete(p, "1")
		if (!strings.HasPrefix(path, "/api/") && path != "/metrics") || openAPIPath(path) {
			continue // not under the guard: the UI, healthz, public share and QR links; the login page's endpoints
		}
		walked++
		resp, body := do(t, nil, method, srv.URL+path, "{}", bearerOf(secret)...)
		// This token reads: the metrics route, which needs its own scope, is refused like the rest.
		if scope, ok := tokenRoutes[p]; ok && scope == ScopeRead {
			allowed++
			if resp.StatusCode == 401 || resp.StatusCode == 403 {
				t.Errorf("%s with a read token: %d %s", p, resp.StatusCode, body)
			}
			continue
		}
		if resp.StatusCode != 403 {
			t.Errorf("%s with a read token: %d %s, want 403", p, resp.StatusCode, body)
		}
	}
	if walked < 100 || allowed != readRoutes {
		t.Errorf("walked %d routes, %d of %d allowed ones", walked, allowed, readRoutes)
	}
	// Things that aren't routes at all, and every other method on an allowed one.
	for _, c := range [][2]string{{"GET", "/api/nope"}, {"GET", "/api/"}, {"POST", "/api/summary"}, {"PUT", "/api/summary"},
		{"DELETE", "/api/summary"}, {"PATCH", "/api/devices"}, {"HEAD", "/api/summary"}, {"OPTIONS", "/api/summary"}} {
		if resp, _ := do(t, nil, c[0], srv.URL+c[1], "{}", bearerOf(secret)...); resp.StatusCode != 403 {
			t.Errorf("%s %s with a read token: %d, want 403", c[0], c[1], resp.StatusCode)
		}
	}
	if after := countThings(t, st); after != before {
		t.Errorf("the lab changed under a token: %q → %q", before, after)
	}
	_ = state
}

// countThings is a cheap fingerprint of what a write could touch.
func countThings(t *testing.T, st *store.Store) string {
	t.Helper()
	ctx := context.Background()
	s, err := st.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	toks, _ := st.Tokens(ctx)
	srcs, _ := st.Sources(ctx)
	tgts, _ := st.AlertTargets(ctx)
	racks, _ := st.Racks(ctx)
	return strings.Join([]string{itoa(int64(len(s.Devices))), itoa(int64(len(s.Links))), itoa(int64(len(toks))),
		itoa(int64(len(srcs))), itoa(int64(len(tgts))), itoa(int64(len(racks)))}, ",")
}

// TestNoSecretsThroughTokens plants known secrets where Rackward keeps them
// and reads every route a read token may. None may show up.
func TestNoSecretsThroughTokens(t *testing.T) {
	const (
		srcPass  = "S0URCE-PASSWORD-9f3a1c"
		srcToken = "S0URCE-API-TOKEN-77be02"
		tgtURL   = "discord://TARGET-WEBHOOK-SECRET-5d41@12345"
		recovery = "RECOVERY-HASH-2c9e"
	)
	const widgetKey = "W1DGET-API-KEY-3e8d70"
	ctx := context.Background()
	var wm *widgets.Manager
	l := newTokenLab(t, func(d *Deps) {
		d.Widgets = widgetSetup(t, d.Data.(*store.Store))
		wm = d.Widgets.Manager
	})
	key := widgetKey
	if _, err := wm.Add(ctx, widgets.Config{Tile: "service:1", Slug: "sonarr", URL: "http://10.0.0.9:8989",
		Secrets: map[string]*string{"key": &key}}); err != nil {
		t.Fatal(err)
	}
	ws, _ := l.st.HomeWidgets(ctx)
	sealedKey := ws[0].Secrets["key"]
	if err := l.st.AddSource(ctx, store.Source{Name: "pve1", Kind: "proxmox", Enabled: true,
		Fields: map[string]any{"url": "https://10.0.0.5:8006", "user": "audit@pve"}, Secrets: map[string]string{"token_secret": srcToken, "password": srcPass}}); err != nil {
		t.Fatal(err)
	}
	if err := l.st.SaveAlertTarget(ctx, store.AlertTarget{Name: "phone", URL: tgtURL, Service: "discord"}); err != nil {
		t.Fatal(err)
	}
	if err := l.st.CreateAccount(ctx, store.Account{Username: "admin", PasswordHash: "ACCOUNT-BCRYPT-HASH", RecoveryHash: recovery}); err != nil {
		t.Fatal(err)
	}
	// What is written about an IP address, on one the MCP tools below ask for: only its name and status go out (decision 0199).
	const ipText, ipContact = "WR1TTEN-ABOUT-AN-IP-6b2f", "WH0-TO-ASK-90cd"
	if _, err := l.st.AddIPRecord(ctx, store.IPRecordInput{IP: "10.0.0.5", Name: "rec-name-01", Description: ipText, Contact: ipContact}, "admin", t0); err != nil {
		t.Fatal(err)
	}
	secret, _ := l.mintScopes(t, "reader", `"read","metrics"`) // every scope there is: every route a token can open
	_, ownHash := hashOfSecret(secret)
	secrets := []string{srcPass, srcToken, tgtURL, "TARGET-WEBHOOK-SECRET-5d41", recovery, "ACCOUNT-BCRYPT-HASH", string(l.hash), ownHash, secret,
		widgetKey, sealedKey, ipText, ipContact}

	dev := l.state.Devices[0].ID
	var seen int
	for p := range tokenRoutes {
		_, path := concrete(p, dev)
		resp, body := do(t, nil, "GET", l.url+path, "", bearerOf(secret)...)
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			t.Errorf("%s: %d", path, resp.StatusCode)
		}
		if resp.StatusCode == 200 {
			seen++
		}
		for _, s := range secrets {
			if strings.Contains(body, s) {
				t.Errorf("%s leaks %q", path, s)
			}
		}
	}
	if seen < 10 {
		t.Errorf("only %d routes answered 200: the scan isn't reading much", seen)
	}
	// M31: the same scan over every MCP tool's answer.
	mcpTok, _ := l.mintScopes(t, "assistant", `"mcp"`)
	secrets = append(secrets, mcpTok)
	for _, c := range mcpToolCalls(dev) {
		code, out := mcpPost(t, l.url, "tools/call", map[string]any{"name": c.name, "arguments": c.args}, bearerOf(mcpTok)...)
		if code != 200 || out["result"] == nil {
			t.Errorf("mcp %s: %d %v", c.name, code, out)
		}
		body := mustJSON(out)
		for _, s := range secrets {
			if strings.Contains(body, s) {
				t.Errorf("mcp %s leaks %q", c.name, s)
			}
		}
	}
	// Tokens read widget values, never their settings.
	for _, p := range []string{"/api/home/widgets", "/api/home/widget-defs"} {
		if resp, _ := do(t, nil, "GET", l.url+p, "", bearerOf(secret)...); resp.StatusCode != http.StatusForbidden {
			t.Errorf("a token read %s: %d", p, resp.StatusCode)
		}
	}
	// The same planted secrets are in the store, so a scan that found nothing proves something.
	if got, _ := l.st.Sources(ctx); len(got) != 1 || got[0].Secrets["password"] != srcPass {
		t.Fatalf("the planted source secret isn't in the store: %+v", got)
	}
	// And the page that lists tokens shows neither secrets nor hashes.
	_, body := do(t, l.c, "GET", l.url+"/api/tokens", "")
	if strings.Contains(body, secret) || strings.Contains(body, ownHash) {
		t.Errorf("the token list leaks: %s", body)
	}
}

func hashOfSecret(secret string) (string, string) { return secret, hashToken(secret) }

func TestSummaryCounts(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	soon, past, later := now.Add(5*24*time.Hour), now.Add(-time.Hour), now.Add(40*24*time.Hour)
	dev := func(id string, kind model.DeviceKind, st model.Status, present bool, guest model.GuestKind) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Kind: kind, Status: st, GuestKind: guest}, Present: present}
	}
	state := &diff.State{
		Devices: []diff.Device{
			dev("sw", model.KindSwitch, model.StatusUp, true, ""),
			dev("nas", model.KindServer, model.StatusDown, true, ""),
			dev("odd", model.KindServer, model.StatusUnknown, true, ""),
			dev("gone", model.KindServer, model.StatusDown, false, ""), // not present: not counted
			dev("phone", model.KindClient, model.StatusDown, true, ""), // a client: not counted
			dev("vm1", model.KindServer, model.StatusUp, true, "qemu"),
			dev("vm2", model.KindServer, model.StatusDown, true, "lxc"),
		},
		Health: []diff.HealthItem{
			{Health: model.Health{Kind: model.HealthCert, Name: "a", NotAfter: &soon}},
			{Health: model.Health{Kind: model.HealthCert, Name: "b", NotAfter: &past}},
			{Health: model.Health{Kind: model.HealthCert, Name: "c", NotAfter: &later}},
			{Health: model.Health{Kind: model.HealthDisk, Name: "d", NotAfter: &soon}}, // not a certificate
		},
	}
	s := &server{data: summaryData{state: state}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	sum, err := s.buildSummary(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	if sum.V != 1 || sum.Devices.Total != 3 || sum.Devices.Up != 1 || sum.Devices.Down != 1 || sum.Devices.Unknown != 1 {
		t.Errorf("devices = %+v", sum.Devices)
	}
	if sum.Guests.Total != 2 || sum.Guests.Running != 1 {
		t.Errorf("guests = %+v", sum.Guests)
	}
	if sum.Certificates.Expiring != 2 || sum.Certificates.Expired != 1 {
		t.Errorf("certificates = %+v", sum.Certificates)
	}
	// Parts the data can't count are named, and lists are [] never null.
	if !slices.Equal(sum.Missing, []string{"services", "alerts", "updates", "assets"}) || sum.Scan.FailedNames == nil || sum.Missing == nil {
		t.Errorf("missing = %v, failed = %v", sum.Missing, sum.Scan.FailedNames)
	}
}

// summaryData is a Data holding a made-up state and nothing else.
type summaryData struct{ state *diff.State }

func (d summaryData) LoadState(context.Context) (*diff.State, error) { return d.state, nil }
func (summaryData) Events(context.Context, store.EventQuery) ([]model.Event, error) {
	return nil, nil
}
func (summaryData) Layout(context.Context) (map[string]store.Position, error) { return nil, nil }
func (summaryData) EditLayout(context.Context, store.LayoutEdit) ([]string, error) {
	return nil, nil
}
func (summaryData) MapZones(context.Context) ([]store.MapZone, error)          { return nil, nil }
func (summaryData) NoZone(context.Context) ([]string, error)                   { return nil, nil }
func (summaryData) MapCards(context.Context) (map[string]store.MapCard, error) { return nil, nil }
func (summaryData) WiFiGroups(context.Context) ([]store.WiFiGroup, error) {
	return nil, nil
}
func (summaryData) SaveWiFiGroup(context.Context, store.WiFiGroup, []string) error { return nil }
func (summaryData) DeleteWiFiGroup(context.Context, string) error                  { return nil }
func (summaryData) SetWiFiGroupOut(context.Context, string, string, bool) error {
	return nil
}
func (summaryData) LastRuns(context.Context) ([]store.Run, error) { return nil, nil }

// The store-backed parts: services, open alerts and the sources that ran.
func TestSummaryFromTheStore(t *testing.T) {
	ctx := context.Background()
	st, state := labStore(t)
	var host string
	for _, d := range state.Devices {
		if d.GuestID == "100" {
			host = d.ID
		}
	}
	if _, err := st.SaveDiscovered(ctx, []store.Discovered{
		{DeviceID: host, Name: "SSH", Port: 22, Protocol: "tcp", Kind: "tcp", Target: "10.0.2.18:22"},
		{DeviceID: host, Name: "HTTP", Port: 3000, Protocol: "http", Kind: "http", Target: "http://10.0.2.18:3000/"},
	}, time.Now(), 60, 5); err != nil {
		t.Fatal(err)
	}
	svcs, _ := st.Services(ctx)
	if _, err := st.SaveCheckResults(ctx, []store.Outcome{{CheckID: svcs[0].Check.ID, TS: time.Now(), OK: true, Status: "up"},
		{CheckID: svcs[1].Check.ID, TS: time.Now(), OK: false, Status: "down"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveCycle(ctx, state, nil, []store.Run{{Collector: "pve", Started: t0, Finished: t0.Add(time.Minute), OK: false, Error: "boom"}}); err != nil {
		t.Fatal(err)
	}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone},
		Collectors: []CollectorInfo{{Name: "unifi", Kind: "unifi"}, {Name: "pve", Kind: "proxmox"}, {Name: "new", Kind: "snmp"}}})
	resp, body := do(t, nil, "GET", srv.URL+"/api/summary", "")
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	sum := decode[Summary](t, body)
	if sum.Services.Total != 2 || sum.Services.Up != 1 || sum.Services.Down != 1 {
		t.Errorf("services = %+v", sum.Services)
	}
	if sum.Scan.Sources != 3 || sum.Scan.Failed != 1 || !slices.Equal(sum.Scan.FailedNames, []string{"pve"}) ||
		sum.Scan.Last == nil || !sum.Scan.Last.Equal(t0.Add(time.Minute)) {
		t.Errorf("scan = %+v", sum.Scan)
	}
	if strings.Contains(body, "boom") {
		t.Error("a source's error text is not part of the summary")
	}
	if !slices.Equal(sum.Missing, []string{"updates"}) {
		t.Errorf("missing = %v", sum.Missing)
	}
	for _, f := range []string{`"failed_names":["pve"]`, `"missing":["updates"]`} {
		if !strings.Contains(body, f) {
			t.Errorf("body lacks %s: %s", f, body)
		}
	}
}
