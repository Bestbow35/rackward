package api

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/actions"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

const viewerPass = "look but not touch"

// newViewerLab is a tokenLab that keeps users and sessions, with the
// view-only user "wall" signed in (the client returned).
func newViewerLab(t *testing.T, mut func(*Deps)) (*tokenLab, *http.Client, int64) {
	t.Helper()
	l := newTokenLab(t, func(d *Deps) {
		st := d.Data.(*store.Store)
		d.Auth.Users, d.Auth.Sessions = st, st
		if mut != nil {
			mut(d)
		}
	})
	id := l.addUser(t, `{"name":"wall","password":"`+viewerPass+`"}`)
	return l, l.signIn(t, "wall", viewerPass), id
}

func (l *tokenLab) addUser(t *testing.T, body string) int64 {
	t.Helper()
	resp, out := do(t, l.c, "POST", l.url+"/api/users", body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add user: %d %s", resp.StatusCode, out)
	}
	return decode[UserDTO](t, out).ID
}

func (l *tokenLab) signIn(t *testing.T, name, pw string) *http.Client {
	t.Helper()
	c := jarClient(t)
	if resp, out := do(t, c, "POST", l.url+"/api/login", `{"username":"`+name+`","password":"`+pw+`"}`); resp.StatusCode != 200 {
		t.Fatalf("sign in as %s: %d %s", name, resp.StatusCode, out)
	}
	return c
}

func (l *tokenLab) code(t *testing.T, c *http.Client, method, path, body string, hdr ...string) int {
	t.Helper()
	resp, _ := do(t, c, method, l.url+path, body, hdr...)
	return resp.StatusCode
}

// TestViewersNeverWrite walks every route the server registers. A view-only
// user is refused on all of them but the ones on the lists, before the handler
// runs, and the lab is unchanged afterwards.
func TestViewersNeverWrite(t *testing.T) {
	st, _ := labStore(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte(viewerPass), bcrypt.MinCost)
	if _, err := st.AddUser(context.Background(), store.User{Username: "wall", Role: store.RoleViewer, PasswordHash: string(hash), Enabled: true, Created: t0}); err != nil {
		t.Fatal(err)
	}
	h, patterns := build(Deps{Data: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Store: fakeStore{}, Web: site,
		Auth: AuthConfig{Mode: AuthPassword, PasswordHash: []byte("x"), Tokens: st, Users: st, Sessions: st}})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	l := &tokenLab{url: srv.URL, st: st}
	c := l.signIn(t, "Wall", viewerPass)

	// Every listed route exists; reads are GETs, and none is in a family that holds what people typed, or secrets.
	never := []string{"/api/login", "/api/setup", "/api/tokens", "/api/users", "/api/sources", "/api/notes", "/api/attachments",
		"/api/credentials", "/api/configs", "/api/logs", "/api/dr", "/api/shares", "/api/showcase", "/api/actions", "/api/media/test",
		"/api/media/suggestions", "/api/alerts/targets", "/api/alerts/test", "/api/alerts/rules", "/api/alerts/choices", "/api/labels",
		"/api/scan", "/api/home/widget-defs", "/api/home/yaml", "/api/home/export", "/api/home/versions"}
	for _, p := range slices.Concat(viewerPageReads, viewerWrites) {
		if !slices.Contains(patterns, p) {
			t.Errorf("a list has %q, which no route has", p)
		}
		if slices.Contains(viewerPageReads, p) && !strings.HasPrefix(p, "GET ") {
			t.Errorf("viewerPageReads: %q isn't a read", p)
		}
		for _, n := range never {
			if strings.Contains(p, n) {
				t.Errorf("a list has %q, under %s", p, n)
			}
		}
	}

	before := countThings(t, st)
	walked := 0
	for _, p := range patterns {
		method, path := concrete(p, "1")
		if (!strings.HasPrefix(path, "/api/") && path != "/metrics") || openAPIPath(path) {
			continue
		}
		walked++
		if p == "GET /api/stream" {
			continue // never ends: TestViewerStream
		}
		resp, body := do(t, c, method, srv.URL+path, "{}")
		if resp.StatusCode == 401 {
			t.Fatalf("%s: signed out", p)
		}
		if refused := resp.StatusCode == 403 && strings.Contains(body, onlyLooks); refused == viewerMay(p) {
			t.Errorf("%s as a view-only user: %d %s", p, resp.StatusCode, body)
		}
	}
	if walked < 100 {
		t.Errorf("walked %d routes", walked)
	}
	for _, q := range [][2]string{{"GET", "/api/nope"}, {"GET", "/api/"}, {"POST", "/api/summary"}, {"DELETE", "/api/summary"},
		{"PATCH", "/api/devices"}, {"OPTIONS", "/api/summary"}} {
		if code := l.code(t, c, q[0], q[1], "{}"); code != 403 {
			t.Errorf("%s %s as a view-only user: %d, want 403", q[0], q[1], code)
		}
	}
	// An AI assistant's server needs a token, whoever is signed in.
	if code := l.code(t, c, "POST", "/mcp", "{}"); code != 401 {
		t.Errorf("/mcp as a view-only user: %d", code)
	}
	if after := countThings(t, st); after != before {
		t.Errorf("the lab changed under a view-only user: %q → %q", before, after)
	}
}

// Updating Rackward (decision 0164) is for admins: a view-only user is refused, and not told that it can be done.
func TestViewersCantUpdate(t *testing.T) {
	dir := t.TempDir()
	files := actions.UpgradeFiles{Service: filepath.Join(dir, "s"), Unit: filepath.Join(dir, "u"), Request: filepath.Join(dir, "req"), Result: filepath.Join(dir, "res")}
	if err := os.WriteFile(files.Unit, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l, wall, _ := newViewerLab(t, func(d *Deps) {
		d.Actions = actions.New(config.Actions{}, actions.Options{Version: "v1.1.0", Upgrade: files})
	})
	offered := func(c *http.Client) bool {
		resp, b := do(t, c, "GET", l.url+"/api/about", "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("about: %d %s", resp.StatusCode, b)
		}
		return decode[AboutReport](t, b).OneClick != nil
	}
	if !offered(l.c) || offered(wall) {
		t.Errorf("offered to the admin: %v, to a view-only user: %v", offered(l.c), offered(wall))
	}
	resp, b := do(t, wall, "POST", l.url+"/api/actions", `{"subject":"rackward","kind":"rackward_upgrade","verb":"upgrade","arg":"v1.2.0"}`)
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(b, onlyLooks) {
		t.Errorf("update as a view-only user: %d %s", resp.StatusCode, b)
	}
	if code := l.code(t, wall, "GET", "/api/actions?subject=rackward", ""); code != http.StatusForbidden {
		t.Errorf("actions as a view-only user: %d", code)
	}
	if _, err := os.Stat(files.Request); err == nil {
		t.Error("asked for an update")
	}
}

// A route nobody decided about is closed to view-only users.
func TestNewRoutesAreClosedToViewers(t *testing.T) {
	for _, p := range []string{"GET /api/something-new", "POST /api/something-new", "", "/", "/api/"} {
		if viewerMay(p) {
			t.Errorf("%q is open", p)
		}
	}
	for p := range tokenRoutes {
		if !viewerMay(p) {
			t.Errorf("a token may read %q and its view-only user may not", p)
		}
	}
}

// TestNoSecretsForViewers plants known secrets where Rackward keeps them and
// reads everything a view-only user may. None may show up.
func TestNoSecretsForViewers(t *testing.T) {
	const (
		srcToken  = "S0URCE-API-TOKEN-77be02"
		hook      = "TARGET-WEBHOOK-SECRET-5d41"
		widgetKey = "W1DGET-API-KEY-3e8d70"
		noteText  = "N0TE-TEXT-41aa"
	)
	ctx := context.Background()
	var wm *widgets.Manager
	l, c, _ := newViewerLab(t, func(d *Deps) {
		d.Widgets = widgetSetup(t, d.Data.(*store.Store))
		wm = d.Widgets.Manager
	})
	key := widgetKey
	if _, err := wm.Add(ctx, widgets.Config{Tile: "service:1", Slug: "sonarr", URL: "http://10.0.0.9:8989", Secrets: map[string]*string{"key": &key}}); err != nil {
		t.Fatal(err)
	}
	if err := l.st.AddSource(ctx, store.Source{Name: "pve1", Kind: "proxmox", Enabled: true,
		Fields: map[string]any{"url": "https://10.0.0.5:8006"}, Secrets: map[string]string{"token_secret": srcToken}}); err != nil {
		t.Fatal(err)
	}
	if err := l.st.SaveAlertTarget(ctx, store.AlertTarget{Name: "phone", URL: "discord://" + hook + "@12345", Service: "discord"}); err != nil {
		t.Fatal(err)
	}
	dev := l.state.Devices[0].ID
	if _, err := l.st.AddNote(ctx, store.NoteInput{Subject: "device:" + dev, Kind: "note", Title: noteText, Body: noteText}, "admin", t0); err != nil {
		t.Fatal(err)
	}
	secret, _ := l.mint(t, "reader")
	ws, _ := l.st.HomeWidgets(ctx)
	wall, _ := l.st.UserByName(ctx, "wall")
	secrets := []string{srcToken, hook, widgetKey, ws[0].Secrets["key"], noteText, string(l.hash), wall.PasswordHash, secret, hashToken(secret)}

	seen := 0
	reads := slices.Clone(viewerPageReads)
	for p := range tokenRoutes {
		reads = append(reads, p)
	}
	for _, p := range reads {
		if p == "GET /api/stream" {
			continue
		}
		_, path := concrete(p, dev)
		resp, body := do(t, c, "GET", l.url+path, "")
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
	if seen < 15 {
		t.Errorf("only %d routes answered 200: the scan isn't reading much", seen)
	}
	// The admin's list of users holds no hash either.
	if _, body := do(t, l.c, "GET", l.url+"/api/users", ""); strings.Contains(body, wall.PasswordHash) || !strings.Contains(body, `"wall"`) {
		t.Errorf("users: %s", body)
	}
}

func TestUserPages(t *testing.T) {
	l, _, id := newViewerLab(t, nil)
	path := "/api/users/" + itoa(id)
	for body, want := range map[string]int{
		`{"name":"WALL"}`:      409,
		`{"name":"Admin"}`:     409, // the admin's, whatever the case
		`{"name":""}`:          400,
		`{}`:                   400,
		`{"name":"two words"}`: 400,
		`{"name":"` + strings.Repeat("a", 33) + `"}`:   400,
		`{"name":"x","password":"short"}`:              400,
		`{"name":"x","role":"admin"}`:                  409, // with a password one only looks (decision 0146)
		`{"name":"tablet@hall","stay":true}`:           201,
		`{"name":"monitoring","comment":"Prometheus"}`: 201,
	} {
		if code := l.code(t, l.c, "POST", "/api/users", body); code != want {
			t.Errorf("POST %s: %d, want %d", body, code, want)
		}
	}
	if code := l.code(t, l.c, "PUT", path, `{"name":"admin"}`); code != 409 {
		t.Errorf("rename to the admin's name: %d", code)
	}
	if code := l.code(t, l.c, "PUT", "/api/users/9999", `{"enabled":false}`); code != 404 {
		t.Errorf("no such user: %d", code)
	}
	// No password: can't sign in, not with an empty one either.
	for _, pw := range []string{"", "anything at all"} {
		if code := l.code(t, nil, "POST", "/api/login", `{"username":"monitoring","password":"`+pw+`"}`); code != 401 {
			t.Errorf("signing in without a password (%q): %d", pw, code)
		}
	}
	_, body := do(t, l.c, "GET", l.url+"/api/users", "")
	list := decode[UserList](t, body)
	if !list.Enabled || list.Admin != "admin" || len(list.Users) != 3 {
		t.Fatalf("list = %+v", list)
	}
	for _, u := range list.Users {
		if u.Role != store.RoleViewer || u.By != "admin" || u.Password != (u.Name == "wall") || (u.LastLogin != nil) != (u.Name == "wall") {
			t.Errorf("user = %+v", u)
		}
	}
	// Without a login there are no users.
	open := apiServer(t, Deps{Data: l.st, Auth: AuthConfig{Mode: AuthNone, Tokens: l.st, Users: l.st}})
	if _, body := do(t, nil, "GET", open.URL+"/api/users", ""); decode[UserList](t, body).Enabled {
		t.Errorf("users with no login: %s", body)
	}
	if resp, _ := do(t, nil, "POST", open.URL+"/api/users", `{"name":"x"}`); resp.StatusCode != 409 {
		t.Errorf("add a user with no login: %d", resp.StatusCode)
	}
}

func TestViewerSignIn(t *testing.T) {
	l, c, id := newViewerLab(t, nil)
	_, body := do(t, c, "GET", l.url+"/api/session", "")
	if s := decode[sessionInfo](t, body); s.User != "wall" || s.Role != store.RoleViewer || s.Recovery || s.Account != "app" {
		t.Errorf("session = %+v", s)
	}
	_, body = do(t, l.c, "GET", l.url+"/api/session", "")
	if s := decode[sessionInfo](t, body); s.Role != store.RoleAdmin {
		t.Errorf("the admin's session = %+v", s)
	}
	if l.code(t, l.signIn(t, "WALL", viewerPass), "GET", "/api/topology", "") != 200 {
		t.Error("the name in capitals")
	}

	// Their own password: the current one is needed, the name isn't theirs to change, only their other browsers go.
	other := l.signIn(t, "wall", viewerPass)
	if code := l.code(t, c, "POST", "/api/account/password", `{"current":"nope","password":"another one 1"}`); code != 403 {
		t.Errorf("wrong current password: %d", code)
	}
	if code := l.code(t, c, "POST", "/api/account/password", `{"current":"`+viewerPass+`","username":"boss"}`); code != 403 {
		t.Errorf("renaming oneself: %d", code)
	}
	if code := l.code(t, c, "POST", "/api/account/password", `{"current":"`+viewerPass+`","password":"another one 1"}`); code != 200 {
		t.Fatalf("own password: %d", code)
	}
	if l.code(t, c, "GET", "/api/topology", "") != 200 || l.code(t, other, "GET", "/api/topology", "") != 401 || l.code(t, l.c, "GET", "/api/topology", "") != 200 {
		t.Error("a new password must end this user's other browsers, and nobody else's")
	}

	// Switched off, and on again: the old session doesn't come back.
	path := "/api/users/" + itoa(id)
	if l.code(t, l.c, "PUT", path, `{"enabled":false}`) != 204 || l.code(t, c, "GET", "/api/topology", "") != 401 {
		t.Error("switched off, yet still signed in")
	}
	if l.code(t, l.c, "PUT", path, `{"enabled":true}`) != 204 || l.code(t, c, "GET", "/api/topology", "") != 401 {
		t.Error("switching on brought a session back")
	}
	c = l.signIn(t, "wall", "another one 1")
	if l.code(t, l.c, "DELETE", path, "") != 204 || l.code(t, c, "GET", "/api/topology", "") != 401 {
		t.Error("deleted, yet still signed in")
	}
}

func TestRefusedSignIns(t *testing.T) {
	l, _, _ := newViewerLab(t, nil)
	// Four ways to be refused, one answer. The log has a name only when it exists.
	l.addUser(t, `{"name":"tokens-only"}`)
	l.addUser(t, `{"name":"off","password":"`+viewerPass+`","enabled":false}`)
	var answers []string
	for _, b := range []string{`{"username":"hunter2-typed-as-name","password":"x"}`, `{"username":"tokens-only","password":"x"}`,
		`{"username":"off","password":"` + viewerPass + `"}`, `{"username":"wall","password":"wrong"}`} {
		resp, out := do(t, nil, "POST", l.url+"/api/login", b)
		answers = append(answers, itoa(int64(resp.StatusCode))+out)
	}
	if len(slices.Compact(answers)) != 1 || !strings.HasPrefix(answers[0], "401") {
		t.Errorf("the refusals differ: %q", answers)
	}
	var actors []string
	for _, e := range l.sink.all() {
		if e.Action == "login_failed" {
			actors = append(actors, e.Actor)
		}
		if strings.Contains(e.Message+e.Actor, "hunter2") {
			t.Errorf("what was typed as a name reached the log: %+v", e)
		}
	}
	if !slices.Equal(actors, []string{"unknown", "tokens-only", "off", "wall"}) {
		t.Errorf("who failed to sign in: %q", actors)
	}
}

// The admin's own changes: a taken name is refused, users stay signed in.
func TestAdminAndUsers(t *testing.T) {
	accts := &memAccounts{}
	l, c, _ := newViewerLab(t, func(d *Deps) { d.Auth.Accounts = accts })
	if code := l.code(t, l.c, "POST", "/api/account/password", `{"current":"correct horse","username":"Wall"}`); code != 409 {
		t.Errorf("the admin took a user's name: %d", code)
	}
	if code := l.code(t, l.c, "POST", "/api/account/password", `{"current":"correct horse","password":"battery staple"}`); code != 200 {
		t.Fatalf("the admin's new password: %d", code)
	}
	if l.code(t, c, "GET", "/api/topology", "") != 200 {
		t.Error("the admin's new password signed a user out")
	}
}

func TestStaySignedIn(t *testing.T) {
	l, short, _ := newViewerLab(t, nil)
	id := l.addUser(t, `{"name":"tablet","password":"`+viewerPass+`","stay":true}`)
	tablet := l.signIn(t, "tablet", viewerPass)
	expires := func(user string) time.Duration {
		u, _ := l.st.UserByName(context.Background(), user)
		kept, _ := l.st.LoginSessions(context.Background(), time.Now())
		for _, x := range kept {
			if x.UserID == u.ID {
				return time.Until(x.Expires)
			}
		}
		return 0
	}
	if d := expires("tablet"); d < 364*24*time.Hour {
		t.Errorf("the tablet stays signed in for %s", d)
	}
	if d := expires("wall"); d > 8*24*time.Hour {
		t.Errorf("wall stays signed in for %s", d)
	}
	// A restart, with a shorter session_ttl.
	a := newAuth(AuthConfig{Mode: AuthPassword, PasswordHash: l.hash, SessionTTL: time.Hour, Users: l.st, Sessions: l.st})
	if err := a.loadSessions(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, x := range a.sessions {
		if long := time.Until(x.exp) > 364*24*time.Hour; long != (x.user == id) {
			t.Errorf("after a restart, a session of user %d lasts %s", x.user, time.Until(x.exp))
		}
	}
	// Switched off again: a week from now at the latest, without signing out.
	if code := l.code(t, l.c, "PUT", "/api/users/"+itoa(id), `{"stay":false}`); code != 204 {
		t.Fatalf("stay off: %d", code)
	}
	if d := expires("tablet"); d > 8*24*time.Hour || l.code(t, tablet, "GET", "/api/topology", "") != 200 || l.code(t, short, "GET", "/api/topology", "") != 200 {
		t.Errorf("after switching it off: %s", d)
	}
}

func TestUserTokens(t *testing.T) {
	l, _, id := newViewerLab(t, nil)
	user := itoa(id)
	mint := func(name, scopes string) (int, TokenMade) {
		resp, body := do(t, l.c, "POST", l.url+"/api/tokens", `{"name":"`+name+`","scopes":[`+scopes+`],"user_id":`+user+`}`)
		if resp.StatusCode != 201 {
			return resp.StatusCode, TokenMade{}
		}
		return 201, decode[TokenMade](t, body)
	}
	for _, scopes := range []string{`"mcp"`, `"read","mcp"`} {
		if code, _ := mint("assistant", scopes); code != 400 {
			t.Errorf("a view-only user's token with %s: %d", scopes, code)
		}
	}
	code, made := mint("prometheus", `"read","metrics"`)
	if code != 201 || made.Item.UserID != id || made.Item.User != "wall" {
		t.Fatalf("made = %d %+v", code, made.Item)
	}
	get := func() int { return l.code(t, nil, "GET", "/api/summary", "", bearerOf(made.Token)...) }
	if get() != 200 {
		t.Fatal("the token doesn't work")
	}
	// One that has the scope all the same (made some other way) is refused when used.
	secret, _ := newTokenSecret()
	if _, err := l.st.CreateToken(context.Background(), store.APIToken{Name: "odd", Scopes: []string{ScopeMCP}, Created: t0, UserID: id}, hashToken(secret)); err != nil {
		t.Fatal(err)
	}
	if code := l.code(t, nil, "POST", "/mcp", "{}", bearerOf(secret)...); code != 403 {
		t.Errorf("a view-only user's mcp token: %d", code)
	}
	path := "/api/users/" + user
	if l.code(t, l.c, "PUT", path, `{"enabled":false}`) != 204 || get() != 401 {
		t.Error("the user is off and the token works")
	}
	if code, _ := mint("late", `"read"`); code != 409 {
		t.Errorf("a token for a user who is off: %d", code)
	}
	if l.code(t, l.c, "PUT", path, `{"enabled":true}`) != 204 || get() != 200 {
		t.Error("the user is on again and the token doesn't work")
	}
	if l.code(t, l.c, "DELETE", path, "") != 204 || get() != 401 {
		t.Error("the user is gone and the token works")
	}
	// Someone new with the same name gets none of it.
	again := l.addUser(t, `{"name":"wall"}`)
	if again == id || get() != 401 {
		t.Errorf("a new user %d got the tokens of %d", again, id)
	}
	if code, _ := mint("ghost", `"read"`); code != 400 {
		t.Errorf("a token for a user who is gone: %d", code)
	}
}

// The live stream never has log entries for a view-only user, and ends once
// they are switched off.
func TestViewerStream(t *testing.T) {
	broker := NewBroker()
	l, c, id := newViewerLab(t, func(d *Deps) { d.Broker = broker })
	lines := func(c *http.Client) <-chan string {
		req, err := http.NewRequestWithContext(t.Context(), "GET", l.url+"/api/stream", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.Do(req) //nolint:bodyclose // closed below, with the test
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("stream: %v %v", resp, err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		out := make(chan string, 100)
		go func() {
			defer close(out)
			for sc := bufio.NewScanner(resp.Body); sc.Scan(); {
				if kind, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
					out <- kind
				}
			}
		}()
		return out
	}
	viewer, admin := lines(c), lines(l.c)
	next := func(ch <-chan string) string {
		select {
		case k := <-ch:
			return k
		case <-time.After(5 * time.Second):
			return "nothing"
		}
	}
	if a, b := next(viewer), next(admin); a != msgHello || b != msgHello {
		t.Fatalf("first messages: %s, %s", a, b)
	}
	broker.PublishLogs([]model.LogEntry{{Message: "secret things"}}, func(s string) string { return s })
	broker.PublishHome()
	if k := next(viewer); k != msgHome {
		t.Errorf("a view-only user got %q", k)
	}
	if a, b := next(admin), next(admin); a != msgLogs || b != msgHome {
		t.Errorf("the admin got %q, %q", a, b)
	}

	// What the stream asks every 25 seconds.
	a := newAuth(AuthConfig{Mode: AuthPassword, PasswordHash: l.hash, Users: l.st, Sessions: l.st})
	if err := a.loadSessions(context.Background()); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/stream", nil)
	u, _ := http.NewRequest("GET", l.url, nil)
	for _, k := range c.Jar.Cookies(u.URL) {
		req.AddCookie(k)
	}
	req = withIdentity(req, a.who(req))
	if !a.stillValid(req) {
		t.Fatal("the stream of someone signed in ends")
	}
	if l.code(t, l.c, "PUT", "/api/users/"+itoa(id), `{"enabled":false}`) != 204 || a.stillValid(req) {
		t.Error("switched off, yet the stream goes on")
	}
}

func TestProxyGroups(t *testing.T) {
	st, _ := labStore(t)
	loop := []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}
	cfg := AuthConfig{Mode: AuthProxy, ProxyHeader: "Remote-User", TrustedProxies: loop, ProxyGroupsHeader: "Remote-Groups",
		ProxyAdminGroups: []string{"admins", "home lab"}}
	srv := apiServer(t, Deps{Data: st, Auth: cfg})
	role := func(url string, hdr ...string) string {
		_, body := do(t, nil, "GET", url+"/api/session", "", append([]string{"Remote-User", "alice"}, hdr...)...)
		return decode[sessionInfo](t, body).Role
	}
	for groups, want := range map[string]string{
		"admins": store.RoleAdmin, "family,admins": store.RoleAdmin, "family|home lab": store.RoleAdmin, "family, admins ": store.RoleAdmin,
		"": store.RoleViewer, "family": store.RoleViewer, "not-admins": store.RoleViewer, "Admins": store.RoleViewer,
	} {
		if got := role(srv.URL, "Remote-Groups", groups); got != want {
			t.Errorf("groups %q: %s, want %s", groups, got, want)
		}
	}
	if got := role(srv.URL); got != store.RoleViewer {
		t.Errorf("no groups header: %s", got)
	}
	if resp, _ := do(t, nil, "PUT", srv.URL+"/api/layout", `{"positions":[]}`, "Remote-User", "alice", "Remote-Groups", "family"); resp.StatusCode != 403 {
		t.Errorf("a write from outside the group: %d", resp.StatusCode)
	}
	// Nothing set: everyone the proxy lets in is an admin, as before.
	old := cfg
	old.ProxyGroupsHeader, old.ProxyAdminGroups = "", nil
	if got := role(apiServer(t, Deps{Data: st, Auth: old}).URL); got != store.RoleAdmin {
		t.Errorf("no groups configured: %s", got)
	}
	// From an address that isn't a trusted proxy the headers count for nothing.
	cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
	if got := role(apiServer(t, Deps{Data: st, Auth: cfg}).URL, "Remote-Groups", "admins"); got != "" {
		t.Errorf("groups from an untrusted address: %q", got)
	}
}
