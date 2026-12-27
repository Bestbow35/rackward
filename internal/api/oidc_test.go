package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/oidc/oidctest"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/store"
)

const appSecret = "made-up-app-secret"

// signInLab is a password-mode server with the made-up sign-in app set up.
type signInLab struct {
	*tokenLab
	app *oidctest.App
}

func newSignInLab(t *testing.T) *signInLab {
	t.Helper()
	box, err := secret.New([]byte(strings.Repeat("k", 32)))
	if err != nil {
		t.Fatal(err)
	}
	l := &signInLab{app: &oidctest.App{ClientID: "rackward", ClientSecret: appSecret}}
	srv := httptest.NewServer(l.app)
	t.Cleanup(srv.Close)
	l.app.Issuer = srv.URL
	l.person("u-kim", "kim")
	l.tokenLab, _, _ = newViewerLab(t, func(d *Deps) { d.Auth.SignIn, d.Auth.Box = d.Data.(*store.Store), box })
	l.put(t, `{"name":"Pocket ID","issuer":"`+l.app.Issuer+`","client_id":"rackward","client_secret":"`+appSecret+`","redirect_url":"`+l.url+`/api/oidc/callback"}`)
	return l
}

func (l *signInLab) person(sub, name string, groups ...string) {
	l.app.Token = map[string]any{"sub": sub}
	l.app.Info = map[string]any{"sub": sub, "preferred_username": name, "groups": groups}
}

func (l *signInLab) put(t *testing.T, body string) {
	t.Helper()
	if resp, out := do(t, l.c, "PUT", l.url+"/api/sign-in-app", body); resp.StatusCode != 200 {
		t.Fatalf("save the app: %d %s", resp.StatusCode, out)
	}
}

// through signs a browser in with the app and returns it, with where it ended.
func (l *signInLab) through(t *testing.T) (*http.Client, string) {
	t.Helper()
	c := jarClient(t)
	resp, _ := do(t, c, "GET", l.url+"/api/oidc/start", "")
	return c, resp.Request.URL.RequestURI()
}

func (l *signInLab) session(t *testing.T, c *http.Client) sessionInfo {
	t.Helper()
	_, out := do(t, c, "GET", l.url+"/api/session", "")
	return decode[sessionInfo](t, out)
}

func (l *signInLab) user(t *testing.T, name string) UserDTO {
	t.Helper()
	_, out := do(t, l.c, "GET", l.url+"/api/users", "")
	for _, u := range decode[UserList](t, out).Users {
		if u.Name == name {
			return u
		}
	}
	t.Fatalf("no user %q in %s", name, out)
	return UserDTO{}
}

func path64(prefix string, id int64) string { return prefix + strconv.FormatInt(id, 10) }

func TestSignInWithApp(t *testing.T) {
	l := newSignInLab(t)
	if s := l.session(t, jarClient(t)); s.SignInApp != "Pocket ID" || s.Authenticated {
		t.Errorf("the sign-in page: %+v", s)
	}
	c, end := l.through(t)
	if s := l.session(t, c); end != "/" || s.User != "kim" || s.Role != store.RoleViewer || s.Via != "Pocket ID" || s.Account != "" || s.Recovery {
		t.Fatalf("signed in: %s %+v", end, s)
	}
	if l.code(t, c, "GET", "/api/summary", "") != 200 || l.code(t, c, "GET", "/api/users", "") != 403 {
		t.Error("someone new doesn't have view-only access")
	}
	kim := l.user(t, "kim")
	if kim.Via != "Pocket ID" || kim.Password || kim.Waiting || kim.LastLogin == nil {
		t.Errorf("on the list: %+v", kim)
	}

	// The same person under another name there is the same user here.
	l.person("u-kim", "kimberley")
	if c2, _ := l.through(t); l.session(t, c2).User != "kim" {
		t.Error("a new name in the app made a new user")
	}
	// Another person with a name that exists isn't that user.
	l.person("u-2", "Kim")
	if c2, _ := l.through(t); l.session(t, c2).User != "Kim-pocket-id" {
		t.Errorf("a second Kim: %+v", l.session(t, c2))
	}
	l.person("u-3", "admin")
	if c2, _ := l.through(t); l.session(t, c2).User != "admin-pocket-id" || l.session(t, c2).Role != store.RoleViewer {
		t.Errorf("someone called admin: %+v", l.session(t, c2))
	}
	l.person("u-4", "wall")
	if c2, _ := l.through(t); l.session(t, c2).User != "wall-pocket-id" {
		t.Errorf("a user of Rackward's name: %+v", l.session(t, c2))
	}

	// Their password isn't here, and can't be given here.
	id := path64("/api/users/", kim.ID)
	for body, want := range map[string]int{`{"password":"long enough"}`: 409, `{"stay":true}`: 409, `{"role":"boss"}`: 400, `{"comment":"sister"}`: 204} {
		if code := l.code(t, l.c, "PUT", id, body); code != want {
			t.Errorf("PUT %s: %d, want %d", body, code, want)
		}
	}
	if code := l.code(t, c, "POST", "/api/account/password", `{"current":"x","password":"long enough"}`); code != 409 {
		t.Errorf("their own password: %d", code)
	}

	// An admin made here is one at once; the admin account stays apart.
	if code := l.code(t, l.c, "PUT", id, `{"role":"admin"}`); code != 204 {
		t.Fatalf("make an admin: %d", code)
	}
	if l.session(t, c).Role != store.RoleAdmin || l.code(t, c, "GET", "/api/users", "") != 200 {
		t.Error("not an admin yet")
	}
	if code := l.code(t, c, "POST", "/api/account/recovery", `{"current":"correct horse"}`); code != 403 {
		t.Errorf("a recovery code for the admin account: %d", code)
	}
	if code := l.code(t, l.c, "PUT", id, `{"role":"viewer"}`); code != 204 || l.code(t, c, "GET", "/api/users", "") != 403 {
		t.Error("still an admin")
	}
	// Someone with a password here can't become one.
	if code := l.code(t, l.c, "PUT", path64("/api/users/", l.user(t, "wall").ID), `{"role":"admin"}`); code != 409 {
		t.Errorf("a view-only user made an admin: %d", code)
	}
	// Switched off: out, and not back in.
	l.code(t, l.c, "PUT", id, `{"enabled":false}`)
	l.person("u-kim", "kim")
	if _, end := l.through(t); l.session(t, c).Authenticated || end != "/?signin=waiting" {
		t.Errorf("switched off: %s", end)
	}
	if l.user(t, "kim").Waiting {
		t.Error("someone who was switched off counts as new")
	}
}

func TestNewPeopleWait(t *testing.T) {
	l := newSignInLab(t)
	l.put(t, `{"new_people":"wait"}`)
	c, end := l.through(t)
	if u := l.user(t, "kim"); end != "/?signin=waiting" || l.session(t, c).Authenticated || !u.Waiting || u.Enabled {
		t.Fatalf("new and waiting: %s %+v", end, u)
	}
	l.code(t, l.c, "PUT", path64("/api/users/", l.user(t, "kim").ID), `{"enabled":true}`)
	if c, end = l.through(t); end != "/" || l.session(t, c).User != "kim" {
		t.Errorf("after the OK: %s", end)
	}
}

func TestAdminGroup(t *testing.T) {
	l := newSignInLab(t)
	l.put(t, `{"admin_group":"homelab-admins"}`)
	l.person("u-kim", "kim", "family", "homelab-admins")
	c, _ := l.through(t)
	if l.session(t, c).Role != store.RoleAdmin {
		t.Fatal("not an admin")
	}
	if code := l.code(t, l.c, "PUT", path64("/api/users/", l.user(t, "kim").ID), `{"role":"viewer"}`); code != 409 {
		t.Errorf("the choice in the list still works: %d", code)
	}
	for _, groups := range [][]string{{"family"}, {"Homelab-Admins"}, nil} { // to the letter
		l.person("u-kim", "kim", groups...)
		again, _ := l.through(t)
		if l.session(t, again).Role != store.RoleViewer || l.session(t, c).Role != store.RoleViewer {
			t.Errorf("groups %v: still an admin", groups)
		}
	}
}

func TestSignInRefused(t *testing.T) {
	l := newSignInLab(t)
	for name, x := range map[string]struct {
		spoil func()
		end   string
	}{
		"nonce":    {func() { l.app.Break = func(c map[string]any) { c["nonce"] = "x" } }, "failed"},
		"alg none": {func() { l.app.Sign = oidctest.SignNone }, "failed"},
		"userinfo": {func() { l.app.Info["sub"] = "somebody" }, "failed"},
		"refused":  {func() { l.app.Refuse = "access_denied" }, "refused"},
	} {
		x.spoil()
		if c, end := l.through(t); end != "/?signin="+x.end || l.session(t, c).Authenticated {
			t.Errorf("%s: ended at %s", name, end)
		}
		l.app.Break, l.app.Sign, l.app.Refuse = nil, "", ""
		l.person("u-kim", "kim")
	}
	for _, e := range l.sink.all() {
		if strings.Contains(e.Message, "no entry") {
			t.Errorf("the app's text in the audit trail: %s", e.Message)
		}
	}

	// The state: missing, from another browser, used twice.
	stay := func(c *http.Client) *http.Client {
		return &http.Client{Jar: c.Jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	c := stay(jarClient(t))
	step := func(c *http.Client, to string) string {
		t.Helper()
		resp, _ := do(t, c, "GET", to, "")
		at, err := resp.Location()
		if err != nil {
			t.Fatalf("%s: %d", to, resp.StatusCode)
		}
		return at.String()
	}
	back := step(c, step(c, l.url+"/api/oidc/start"))
	u, _ := url.Parse(back)
	for name, got := range map[string]string{
		"another browser": step(stay(jarClient(t)), back),
		"no state":        step(c, l.url+"/api/oidc/callback?code="+u.Query().Get("code")),
	} {
		if got != l.url+"/?signin=expired" {
			t.Errorf("%s: %s", name, got)
		}
	}
	c = stay(jarClient(t))
	back = step(c, step(c, l.url+"/api/oidc/start"))
	jar := stay(jarClient(t)) // the cookies as they were before it came back
	at, _ := url.Parse(l.url + "/api/oidc/callback")
	jar.Jar.SetCookies(at, c.Jar.Cookies(at))
	if got := step(c, back); got != l.url+"/" {
		t.Fatalf("a good one: %s", got)
	}
	if got := step(jar, back); got != l.url+"/?signin=expired" {
		t.Errorf("used twice: %s", got)
	}

	// A sign-in started at another address of Rackward begins again at the
	// one the app knows, once.
	req := httptest.NewRequest("GET", "/api/oidc/start", nil)
	req.Host = "other.lan"
	c2 := stay(jarClient(t))
	r2, _ := http.NewRequestWithContext(context.Background(), "GET", l.url+"/api/oidc/start", nil)
	r2.Host = req.Host
	resp, err := c2.Do(r2)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got := resp.Header.Get("Location"); got != l.url+"/api/oidc/start?moved=1" {
		t.Errorf("from another address: %s", got)
	}
}

// Too old, and too many.
func TestSignInsUnderWay(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	a := newAuth(AuthConfig{Mode: AuthPassword})
	a.now = func() time.Time { return now }
	add := func(state, client string) {
		p := pendingSignIn{client: client, at: now}
		p.flow.State = state
		a.remember(p)
	}
	add("old", "a")
	now = now.Add(signInTime)
	if _, ok := a.take("old"); ok {
		t.Error("ten minutes later it still works")
	}
	add("victim", "b")
	for i := range 3 * maxSignIns {
		now = now.Add(time.Millisecond)
		add("a"+string(rune('0'+i%10))+time.Duration(i).String(), "a")
	}
	if n := len(a.signIns.pending); n > maxSignInsEach+1 {
		t.Errorf("%d kept from one address", n)
	}
	if _, ok := a.take("victim"); !ok {
		t.Error("one address pushed out another's sign-in")
	}
	if _, ok := a.take("victim"); ok {
		t.Error("taken twice")
	}
}

func TestSignInAppSettings(t *testing.T) {
	l := newSignInLab(t)
	kim, _ := l.through(t)
	_, out := do(t, l.c, "GET", l.url+"/api/sign-in-app", "")
	if d := decode[SignInAppDTO](t, out); !d.Set || !d.Enabled || !d.HasSecret || d.NewPeople != "look" || strings.Contains(out, appSecret) || strings.Contains(out, "v1:") {
		t.Errorf("settings: %s", out)
	}
	if kept, err := l.st.SignInApp(context.Background()); err != nil || strings.Contains(kept.ClientSecret, appSecret) || kept.ClientSecret == "" {
		t.Errorf("kept in the clear: %+v, %v", kept, err)
	}
	for body, want := range map[string]string{
		`{"name":""}`: "name on the button",
		`{"redirect_url":"https://x.example/other"}`:      "return address",
		`{"new_people":"maybe"}`:                          "look or wait",
		`{"issuer":"` + l.app.Issuer + `/nothing-there"}`: "not a sign-in app",
		`{"ca_cert":"nonsense"}`:                          "isn't a certificate",
	} {
		if resp, out := do(t, l.c, "PUT", l.url+"/api/sign-in-app", body); resp.StatusCode != 400 || !strings.Contains(out, want) {
			t.Errorf("PUT %s: %d %s", body, resp.StatusCode, out)
		}
	}
	// Another address never gets the secret that is kept.
	other := &oidctest.App{ClientID: "rackward"}
	srv := httptest.NewServer(other)
	defer srv.Close()
	other.Issuer = srv.URL
	if resp, out := do(t, l.c, "PUT", l.url+"/api/sign-in-app", `{"issuer":"`+srv.URL+`"}`); resp.StatusCode != 400 || !strings.Contains(out, "secret") {
		t.Errorf("a new address with the old secret: %d %s", resp.StatusCode, out)
	}
	if !l.session(t, kim).Authenticated {
		t.Fatal("changes that were refused signed someone out")
	}
	if resp, out := do(t, l.c, "POST", l.url+"/api/sign-in-app/check", `{"issuer":"`+srv.URL+`/"}`); resp.StatusCode != 200 || !strings.Contains(out, `"`+srv.URL+`"`) {
		t.Errorf("check: %d %s", resp.StatusCode, out)
	}

	// The app is gone: the password works, and so do the settings.
	issuer := l.app.Issuer
	l.app.Issuer = "https://elsewhere.example"
	l.signIn(t, "admin", "correct horse")
	l.put(t, `{"name":"Our login"}`)
	l.app.Issuer = issuer

	// Off, on again: whoever came in through it has to sign in anew.
	l.put(t, `{"enabled":false}`)
	if s := l.session(t, jarClient(t)); s.SignInApp != "" {
		t.Error("the button is still there")
	}
	if _, end := l.through(t); end != "/?signin=failed" {
		t.Errorf("switched off: %s", end)
	}
	l.put(t, `{"enabled":true}`)
	if l.session(t, kim).Authenticated {
		t.Error("a session from before is back")
	}
	kim, _ = l.through(t)
	if code := l.code(t, l.c, "DELETE", "/api/sign-in-app", ""); code != 204 || l.session(t, kim).Authenticated {
		t.Errorf("removed: %d", code)
	}
	if u := l.user(t, "kim"); u.Via != strings.TrimPrefix(issuer, "http://") {
		t.Errorf("after the app is gone: %+v", u)
	}
	l.signIn(t, "admin", "correct horse")
}

func TestPersonName(t *testing.T) {
	taken := []string{"Kim", "kim-pocket-id", "admin"}
	for _, x := range [][2]string{{"kim", "kim-pocket-id-2"}, {"Kim Doe", "Kim.Doe"}, {"kim@example.com", "kim@example.com"},
		{"żółć", "user"}, {"", "user"}, {"ADMIN", "ADMIN-pocket-id"}, {strings.Repeat("x", 50), strings.Repeat("x", 32)}} {
		if got := personName(x[0], "Pocket ID", taken); got != x[1] || !reUserName.MatchString(got) {
			t.Errorf("%q: %q, want %q", x[0], got, x[1])
		}
	}
	long := strings.Repeat("x", 32)
	if got := personName(long, "Ünser Login mit langem Namen", []string{long}); !reUserName.MatchString(got) || got == long {
		t.Errorf("long and taken: %q", got)
	}
}
