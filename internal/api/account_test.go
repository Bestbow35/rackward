package api

import (
	"context"
	"errors"
	"net/http"
	neturl "net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/store"
)

type memAccounts struct {
	mu sync.Mutex
	a  *store.Account
}

func (m *memAccounts) Account(context.Context) (store.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.a == nil {
		return store.Account{}, store.ErrNotFound
	}
	return *m.a, nil
}

func (m *memAccounts) CreateAccount(_ context.Context, a store.Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.a != nil {
		return store.ErrExists
	}
	m.a = &a
	return nil
}

func (m *memAccounts) UpdateAccount(_ context.Context, a store.Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.a == nil {
		return store.ErrNotFound
	}
	m.a = &a
	return nil
}

// First run (decision 0027): no account → setup; the first visitor creates it
// and is logged in; nobody can create a second one; login takes the username.
func TestFirstRunAccount(t *testing.T) {
	st, _ := labStore(t)
	accts := &memAccounts{}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthPassword, Accounts: accts}})
	c := jarClient(t)

	_, body := do(t, c, "GET", srv.URL+"/api/session", "")
	if s := decode[sessionInfo](t, body); !s.Setup || s.Authenticated {
		t.Fatalf("fresh install session: %+v", s)
	}
	if resp, _ := do(t, c, "GET", srv.URL+"/api/topology", ""); resp.StatusCode != 401 {
		t.Fatalf("topology before setup: %d", resp.StatusCode)
	}
	if resp, _ := do(t, c, "POST", srv.URL+"/api/login", `{"username":"x","password":"whatever1"}`); resp.StatusCode != 409 {
		t.Errorf("login before setup: %d, want 409", resp.StatusCode)
	}
	for _, bad := range []string{
		`{"username":"owner","password":"short"}`,
		`{"username":"","password":"correct horse"}`,
		`{"username":"owner","password":"correct horse","confirm":"other horse"}`,
	} {
		if resp, _ := do(t, c, "POST", srv.URL+"/api/setup", bad); resp.StatusCode != 400 {
			t.Errorf("setup %s: %d, want 400", bad, resp.StatusCode)
		}
	}
	resp, body := do(t, c, "POST", srv.URL+"/api/setup", `{"username":"owner","password":"correct horse","confirm":"correct horse"}`)
	if resp.StatusCode != 200 {
		t.Fatalf("setup: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, c, "GET", srv.URL+"/api/topology", ""); resp.StatusCode != 200 {
		t.Errorf("setup must log in: topology %d", resp.StatusCode)
	}
	_, body = do(t, c, "GET", srv.URL+"/api/session", "")
	if s := decode[sessionInfo](t, body); s.User != "owner" || s.Account != "app" || s.Setup {
		t.Errorf("session after setup: %+v", s)
	}
	other := jarClient(t)
	if resp, _ := do(t, other, "POST", srv.URL+"/api/setup", `{"username":"intruder","password":"correct horse"}`); resp.StatusCode != 409 {
		t.Errorf("second setup: %d, want 409", resp.StatusCode)
	}
	if resp, _ := do(t, other, "POST", srv.URL+"/api/login", `{"username":"intruder","password":"correct horse"}`); resp.StatusCode != 401 {
		t.Errorf("wrong username: %d", resp.StatusCode)
	}
	if resp, _ := do(t, other, "POST", srv.URL+"/api/login", `{"username":"Owner","password":"correct horse"}`); resp.StatusCode != 200 {
		t.Errorf("login (username case-insensitive): %d", resp.StatusCode)
	}

	// Change the password: wrong current refused; then other browsers are logged out.
	if resp, _ := do(t, c, "POST", srv.URL+"/api/account/password", `{"current":"nope","password":"new password 1"}`); resp.StatusCode != 403 {
		t.Errorf("wrong current password: %d", resp.StatusCode)
	}
	if resp, body := do(t, c, "POST", srv.URL+"/api/account/password", `{"current":"correct horse","password":"new password 1","confirm":"new password 1"}`); resp.StatusCode != 200 {
		t.Fatalf("change password: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, c, "GET", srv.URL+"/api/topology", ""); resp.StatusCode != 200 {
		t.Errorf("this browser stays logged in: %d", resp.StatusCode)
	}
	if resp, _ := do(t, other, "GET", srv.URL+"/api/topology", ""); resp.StatusCode != 401 {
		t.Errorf("other browser must be logged out: %d", resp.StatusCode)
	}
	if resp, _ := do(t, other, "POST", srv.URL+"/api/login", `{"username":"owner","password":"new password 1"}`); resp.StatusCode != 200 {
		t.Errorf("login with the new password: %d", resp.StatusCode)
	}
}

// A hash in the config is the account "admin" and setup is off. Changing the
// password in the app (decision 0044) replaces it, for as long as the config
// keeps that hash.
func TestConfigPasswordAccount(t *testing.T) {
	st, _ := labStore(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("from the config"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	accts := &memAccounts{}
	auth := AuthConfig{Mode: AuthPassword, PasswordHash: hash, Accounts: accts}
	srv := apiServer(t, Deps{Data: st, Auth: auth})
	c := jarClient(t)

	_, body := do(t, c, "GET", srv.URL+"/api/session", "")
	if s := decode[sessionInfo](t, body); s.Setup {
		t.Errorf("config hash: no setup, got %+v", s)
	}
	if resp, _ := do(t, c, "POST", srv.URL+"/api/setup", `{"username":"x","password":"correct horse"}`); resp.StatusCode != 409 {
		t.Errorf("setup with a config hash: %d, want 409", resp.StatusCode)
	}
	login := func(srvURL, user, pw string) int {
		resp, _ := do(t, jarClient(t), "POST", srvURL+"/api/login", `{"username":"`+user+`","password":"`+pw+`"}`)
		return resp.StatusCode
	}
	_, body = do(t, c, "POST", srv.URL+"/api/login", `{"password":"from the config"}`)
	if s := decode[sessionInfo](t, body); s.Account != "config" || s.User != "admin" {
		t.Fatalf("config login: %+v", s)
	}
	// Saving without changing anything leaves the password in the config.
	do(t, c, "POST", srv.URL+"/api/account/password", `{"current":"from the config"}`)
	if accts.a != nil {
		t.Fatalf("nothing changed, yet stored: %+v", accts.a)
	}
	resp, body := do(t, c, "POST", srv.URL+"/api/account/password",
		`{"current":"from the config","password":"set in the app","confirm":"set in the app"}`)
	if resp.StatusCode != 200 {
		t.Fatalf("change a config password: %d %s", resp.StatusCode, body)
	}
	if s := decode[sessionInfo](t, body); s.Account != "app" || s.User != "admin" {
		t.Errorf("after the change: %+v", s)
	}
	if code := login(srv.URL, "admin", "from the config"); code != 401 {
		t.Errorf("the replaced config password still works: %d", code)
	}
	if code := login(srv.URL, "admin", "set in the app"); code != 200 {
		t.Errorf("the new password: %d", code)
	}
	// A restart keeps the replacement; a new hash in the config takes over.
	again := apiServer(t, Deps{Data: st, Auth: auth})
	if code := login(again.URL, "admin", "set in the app"); code != 200 {
		t.Errorf("after a restart: %d", code)
	}
	other, _ := bcrypt.GenerateFromPassword([]byte("new in the config"), bcrypt.MinCost)
	auth.PasswordHash = other
	changed := apiServer(t, Deps{Data: st, Auth: auth})
	if code := login(changed.URL, "admin", "set in the app"); code != 401 {
		t.Errorf("a new config hash must win: %d", code)
	}
	if code := login(changed.URL, "admin", "new in the config"); code != 200 {
		t.Errorf("the new config password: %d", code)
	}
}

// A password rotation takes back the password, not a name chosen on Account (#61).
func TestConfigAdminRename(t *testing.T) {
	st, _ := labStore(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte("from the config"), bcrypt.MinCost)
	cfg := AuthConfig{Mode: AuthPassword, PasswordHash: hash, Accounts: st, Sessions: st, Users: st, Tokens: st}
	var sink auditSink
	start := func() string { return apiServer(t, Deps{Data: st, Auth: cfg, Audit: sink.record}).URL }
	url := start()
	owner := jarClient(t)
	if r, _ := do(t, owner, "POST", url+"/api/login", `{"password":"from the config"}`); r.StatusCode != 200 {
		t.Fatalf("login: %d", r.StatusCode)
	}
	_, body := do(t, owner, "POST", url+"/api/account/password", `{"current":"from the config","username":"lab-owner"}`)
	if s := decode[sessionInfo](t, body); s.User != "lab-owner" || s.Account != "app" {
		t.Fatalf("rename only: %+v", s)
	}
	url = start()
	_, body = do(t, owner, "GET", url+"/api/session", "")
	if s := decode[sessionInfo](t, body); s.User != "lab-owner" || s.Account != "app" {
		t.Fatalf("same hash: %+v", s)
	}

	// Generating a fresh hash for the same password is enough to reproduce #61.
	cfg.PasswordHash, _ = bcrypt.GenerateFromPassword([]byte("from the config"), bcrypt.MinCost)
	url = start()
	if r, _ := do(t, owner, "GET", url+"/api/topology", ""); r.StatusCode != 401 {
		t.Errorf("old session: %d", r.StatusCode)
	}
	_, body = do(t, owner, "POST", url+"/api/login", `{"username":"lab-owner","password":"from the config"}`)
	if s := decode[sessionInfo](t, body); s.User != "lab-owner" || s.Account != "config" {
		t.Fatalf("fresh hash: %s", body)
	}
	if r, _ := do(t, nil, "POST", url+"/api/login", `{"username":"admin","password":"from the config"}`); r.StatusCode != 401 {
		t.Errorf("unexpected alias for the renamed admin: %d", r.StatusCode)
	}
	if r, msg := do(t, owner, "POST", url+"/api/users", `{"name":"LAB-OWNER","password":"view only"}`); r.StatusCode != 409 || !strings.Contains(msg, "the admin has that name") {
		t.Errorf("the saved name should still be reserved: %d %s", r.StatusCode, msg)
	}
	var notices int
	for _, e := range sink.all() {
		if e.Action == "config_password_active" {
			notices++
		}
	}
	if notices != 1 {
		t.Errorf("got %d config password notices, want one", notices)
	}

	// A later change binds to the current hash. Only the name survives the next rotation.
	_, body = do(t, owner, "POST", url+"/api/account/recovery", `{"current":"from the config"}`)
	code := decode[accountResult](t, body).RecoveryCode
	if code == "" {
		t.Fatal("no recovery code")
	}
	cfg.PasswordHash, _ = bcrypt.GenerateFromPassword([]byte("new in the config"), bcrypt.MinCost)
	url = start()
	_, body = do(t, owner, "POST", url+"/api/login", `{"password":"new in the config"}`)
	if s := decode[sessionInfo](t, body); s.User != "lab-owner" || s.Account != "config" || s.Recovery {
		t.Errorf("password-only client after rotation: %+v", s)
	}
	if r, _ := do(t, nil, "POST", url+"/api/login", `{"username":"lab-owner","password":"from the config"}`); r.StatusCode != 401 {
		t.Errorf("old password: %d", r.StatusCode)
	}
	if r, _ := do(t, nil, "POST", url+"/api/account/reset", `{"username":"lab-owner","code":"`+code+`","password":"another password"}`); r.StatusCode != 403 {
		t.Errorf("old recovery code: %d", r.StatusCode)
	}
	if err := st.DeleteAccount(t.Context()); err != nil {
		t.Fatal(err)
	}
	_, body = do(t, nil, "POST", start()+"/api/login", `{"username":"admin","password":"new in the config"}`)
	if s := decode[sessionInfo](t, body); s.User != "admin" || s.Account != "config" {
		t.Errorf("reset-login: %+v", s)
	}
}

// A first-run account is unrelated to a new config login. Older versions
// also let another user take a renamed admin's name after a hash change.
func TestConfigAdminFallback(t *testing.T) {
	st, _ := labStore(t)
	ctx := t.Context()
	stored := store.Account{Username: "owner", PasswordHash: "old"}
	if err := st.CreateAccount(ctx, stored); err != nil {
		t.Fatal(err)
	}
	cfg := AuthConfig{Mode: AuthPassword, PasswordHash: []byte("current"), Accounts: st, Users: st}
	var sink auditSink
	check := func() *auth {
		t.Helper()
		a := newAuth(cfg)
		a.audit = sink.record
		got, fromConfig, ok := a.account(ctx)
		if !ok || !fromConfig || got.Username != "admin" || got.PasswordHash != "current" {
			t.Errorf("expected the default config login, got %q", got.Username)
		}
		return a
	}
	check()
	stored.ReplacesConfig = fingerprint([]byte("previous"))
	if err := st.UpdateAccount(ctx, stored); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddUser(ctx, store.User{Username: "OWNER", Role: store.RoleViewer, Enabled: true, Created: t0}); err != nil {
		t.Fatal(err)
	}
	a := check()
	admin, fromConfig, ok := a.account(ctx)
	if u := a.loginAccount(ctx, "owner", admin, fromConfig, ok); u.ID == 0 || u.Role != store.RoleViewer {
		t.Error("name conflict hid the existing viewer")
	}
	if es := sink.all(); len(es) != 1 || es[0].Action != "config_password_active" || !strings.Contains(es[0].Message, "another user") {
		t.Errorf("expected only the name conflict in the audit trail: %+v", es)
	}
	if got, err := st.Account(ctx); err != nil || got != stored {
		t.Error("resolving a name conflict changed the saved account")
	}
}

// Login sessions outlive a restart (decision 0061): an update doesn't sign
// anyone out. Only the token's hash is kept. Logging out, a new password, a
// new hash in the config and a removed account each end them for good.
func TestSessionsSurviveARestart(t *testing.T) {
	ctx := context.Background()
	st, _ := labStore(t)
	auth := AuthConfig{Mode: AuthPassword, Accounts: st, Sessions: st}
	restart := func() string { return apiServer(t, Deps{Data: st, Auth: auth}).URL }
	signedIn := func(c *http.Client, url string) bool {
		resp, _ := do(t, c, "GET", url+"/api/topology", "")
		return resp.StatusCode == 200
	}
	login := func(url, pw string) *http.Client {
		c := jarClient(t)
		if resp, body := do(t, c, "POST", url+"/api/login", `{"username":"owner","password":"`+pw+`"}`); resp.StatusCode != 200 {
			t.Fatalf("login: %d %s", resp.StatusCode, body)
		}
		return c
	}

	url := restart()
	owner := jarClient(t)
	if resp, body := do(t, owner, "POST", url+"/api/setup", `{"username":"owner","password":"correct horse"}`); resp.StatusCode != 200 {
		t.Fatalf("setup: %d %s", resp.StatusCode, body)
	}
	phone, laptop := login(url, "correct horse"), login(url, "correct horse")

	// The database holds hashes, never a token a copy of it could sign in with.
	kept, err := st.LoginSessions(ctx, time.Now())
	if err != nil || len(kept) != 3 {
		t.Fatalf("kept sessions: %v, %v", kept, err)
	}
	stored := map[string]bool{}
	for _, x := range kept {
		stored[x.Hash] = true
	}
	u, _ := neturl.Parse(url)
	for _, c := range []*http.Client{owner, phone, laptop} {
		for _, k := range c.Jar.Cookies(u) {
			if k.Name == sessionCookie && (stored[k.Value] || !stored[tokenHash(k.Value)]) {
				t.Fatal("the database must hold each token's hash, never the token")
			}
		}
	}

	url = restart()
	if !signedIn(owner, url) || !signedIn(phone, url) || !signedIn(laptop, url) {
		t.Fatal("a restart signed someone out")
	}
	// Logging out is for good.
	do(t, laptop, "POST", url+"/api/logout", "")
	if url = restart(); signedIn(laptop, url) {
		t.Error("signed out, yet back after a restart")
	}
	// A new password ends the other browsers, before and after a restart; the
	// one that changed it stays in.
	if resp, body := do(t, owner, "POST", url+"/api/account/password", `{"current":"correct horse","password":"new password 1"}`); resp.StatusCode != 200 {
		t.Fatalf("change password: %d %s", resp.StatusCode, body)
	}
	if signedIn(phone, url) || !signedIn(owner, url) {
		t.Fatal("after a new password: only the browser that changed it stays in")
	}
	if url = restart(); signedIn(phone, url) || !signedIn(owner, url) {
		t.Error("after a new password and a restart: only the browser that changed it stays in")
	}
	// reset-login removes the account; a new one made with the same name and
	// password doesn't bring the old sessions back.
	if err := st.DeleteAccount(ctx); err != nil {
		t.Fatal(err)
	}
	url = restart()
	if signedIn(owner, url) {
		t.Error("signed in with no account")
	}
	again := jarClient(t)
	if resp, _ := do(t, again, "POST", url+"/api/setup", `{"username":"owner","password":"new password 1"}`); resp.StatusCode != 200 {
		t.Fatalf("setup again: %d", resp.StatusCode)
	}
	if signedIn(owner, url) || !signedIn(again, url) {
		t.Error("a session from the removed account works for the new one")
	}
}

// A new hash in the config ends the sessions opened with the old one, though
// they're kept across the restart that brings it in.
func TestNewConfigPasswordEndsKeptSessions(t *testing.T) {
	st, _ := labStore(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte("from the config"), bcrypt.MinCost)
	auth := AuthConfig{Mode: AuthPassword, PasswordHash: hash, Accounts: st, Sessions: st}
	url := apiServer(t, Deps{Data: st, Auth: auth}).URL
	c := jarClient(t)
	if resp, _ := do(t, c, "POST", url+"/api/login", `{"password":"from the config"}`); resp.StatusCode != 200 {
		t.Fatalf("login: %d", resp.StatusCode)
	}
	if resp, _ := do(t, c, "GET", apiServer(t, Deps{Data: st, Auth: auth}).URL+"/api/topology", ""); resp.StatusCode != 200 {
		t.Fatalf("same config after a restart: %d", resp.StatusCode)
	}
	auth.PasswordHash, _ = bcrypt.GenerateFromPassword([]byte("new in the config"), bcrypt.MinCost)
	if resp, _ := do(t, c, "GET", apiServer(t, Deps{Data: st, Auth: auth}).URL+"/api/topology", ""); resp.StatusCode != 401 {
		t.Errorf("new config hash: %d, want 401", resp.StatusCode)
	}
}

// brokenAccounts can't be read.
type brokenAccounts struct{ memAccounts }

func (*brokenAccounts) Account(context.Context) (store.Account, error) {
	return store.Account{}, errors.New("disk on fire")
}

// If the database can't say whether the config password was replaced, it
// isn't accepted.
func TestUnreadableAccountLocksOut(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("from the config"), bcrypt.MinCost)
	srv := apiServer(t, Deps{Auth: AuthConfig{Mode: AuthPassword, PasswordHash: hash, Accounts: &brokenAccounts{}}})
	if resp, _ := do(t, nil, "POST", srv.URL+"/api/login", `{"password":"from the config"}`); resp.StatusCode != 401 {
		t.Errorf("login with an unreadable account: %d, want 401", resp.StatusCode)
	}
}

// A forgotten password is reset with the recovery code, without logging in:
// the code works once, and every other browser is logged out.
func TestRecoveryCodeReset(t *testing.T) {
	st, _ := labStore(t)
	accts := &memAccounts{}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthPassword, Accounts: accts}})
	owner := jarClient(t)
	resp, body := do(t, owner, "POST", srv.URL+"/api/setup", `{"username":"owner","password":"correct horse"}`)
	if resp.StatusCode != 200 {
		t.Fatalf("setup: %d %s", resp.StatusCode, body)
	}
	first := decode[accountResult](t, body)
	if len(first.RecoveryCode) != 23 || !first.Recovery {
		t.Fatalf("setup must answer with a recovery code: %+v", first)
	}
	if strings.Contains(accts.a.RecoveryHash, strings.ReplaceAll(first.RecoveryCode, "-", "")) {
		t.Error("the code itself is stored")
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/session", "")
	if s := decode[sessionInfo](t, body); !s.Recovery || s.Authenticated || s.User != "" || s.Account != "" {
		t.Errorf("signed-out session: %+v", s)
	}

	// A new code needs the current password, and retires the old one.
	if resp, _ := do(t, owner, "POST", srv.URL+"/api/account/recovery", `{"current":"nope"}`); resp.StatusCode != 403 {
		t.Errorf("new code with a wrong password: %d", resp.StatusCode)
	}
	if resp, _ := do(t, jarClient(t), "POST", srv.URL+"/api/account/recovery", `{"current":"correct horse"}`); resp.StatusCode != 401 {
		t.Errorf("new code without a session: %d", resp.StatusCode)
	}
	_, body = do(t, owner, "POST", srv.URL+"/api/account/recovery", `{"current":"correct horse"}`)
	code := decode[accountResult](t, body).RecoveryCode
	if code == "" || code == first.RecoveryCode {
		t.Fatalf("new code: %q", code)
	}

	reset := func(c *http.Client, user, code, pw string) (int, accountResult) {
		resp, body := do(t, c, "POST", srv.URL+"/api/account/reset",
			`{"username":"`+user+`","code":"`+code+`","password":"`+pw+`","confirm":"`+pw+`"}`)
		var out accountResult
		if resp.StatusCode == 200 {
			out = decode[accountResult](t, body)
		}
		return resp.StatusCode, out
	}
	me := jarClient(t)
	if status, _ := reset(me, "owner", first.RecoveryCode, "brand new pass"); status != 403 {
		t.Errorf("retired code: %d, want 403", status)
	}
	if status, _ := reset(me, "somebody", code, "brand new pass"); status != 403 {
		t.Errorf("wrong username: %d, want 403", status)
	}
	if status, _ := reset(me, "owner", code, "short"); status != 400 {
		t.Errorf("short password: %d, want 400", status)
	}
	// Typed in lower case, with spaces for dashes: still the code.
	typed := strings.ToLower(strings.ReplaceAll(code, "-", " "))
	status, out := reset(me, "Owner", typed, "brand new pass")
	if status != 200 || out.RecoveryCode == "" || out.RecoveryCode == code || out.User != "owner" {
		t.Fatalf("reset: %d %+v", status, out)
	}
	if resp, _ := do(t, me, "GET", srv.URL+"/api/topology", ""); resp.StatusCode != 200 {
		t.Errorf("reset must log in: %d", resp.StatusCode)
	}
	if resp, _ := do(t, owner, "GET", srv.URL+"/api/topology", ""); resp.StatusCode != 401 {
		t.Errorf("reset must log other browsers out: %d", resp.StatusCode)
	}
	if status, _ := reset(jarClient(t), "owner", code, "another pass 1"); status != 403 {
		t.Errorf("a used code: %d, want 403", status)
	}
	if resp, _ := do(t, jarClient(t), "POST", srv.URL+"/api/login", `{"username":"owner","password":"brand new pass"}`); resp.StatusCode != 200 {
		t.Errorf("login after the reset: %d", resp.StatusCode)
	}
	// Guessing is rate limited like signing in.
	var last int
	for range loginFailLimit + 1 {
		last, _ = reset(jarClient(t), "owner", "AAAAA-AAAAA-AAAAA-AAAAA", "another pass 1")
	}
	if last != 429 {
		t.Errorf("guessing: %d, want 429", last)
	}
}

// An account without a recovery code (made before decision 0044) can't be
// reset from outside.
func TestResetNeedsACode(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("correct horse"), bcrypt.MinCost)
	accts := &memAccounts{a: &store.Account{Username: "owner", PasswordHash: string(hash)}}
	srv := apiServer(t, Deps{Auth: AuthConfig{Mode: AuthPassword, Accounts: accts}})
	_, body := do(t, nil, "GET", srv.URL+"/api/session", "")
	if s := decode[sessionInfo](t, body); s.Recovery {
		t.Errorf("no code, yet %+v", s)
	}
	for _, code := range []string{"", "AAAAA-AAAAA-AAAAA-AAAAA"} {
		resp, _ := do(t, nil, "POST", srv.URL+"/api/account/reset",
			`{"username":"owner","code":"`+code+`","password":"another pass 1"}`)
		if resp.StatusCode != 403 {
			t.Errorf("reset with %q: %d, want 403", code, resp.StatusCode)
		}
	}
}
