// Signing in with another app (decision 0146): the two open routes a browser
// passes through, and the admin's settings for it. internal/oidc talks to the
// app; here it becomes a user and a session. The secret is in no answer, and
// what the app says when it refuses is in the log only.
package api

import (
	"cmp"
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/oidc"
	"github.com/Bestbow35/rackward/internal/store"
)

const (
	signInCookie    = "rackward_signin"
	signInPath      = "/api/oidc"
	callbackPath    = signInPath + "/callback"
	signInTime      = 10 * time.Minute // to finish signing in over there
	maxSignIns      = 256              // under way at a time
	maxSignInsEach  = 10               // … from one address
	maxCACert       = 64 << 10
	defaultNameFrom = "preferred_username"
	defaultGroups   = "groups"
)

// How a sign-in that didn't work ends: /?signin=…, one sentence each on the page.
const (
	signInRefused = "refused" // the app said no, or the person cancelled
	signInExpired = "expired" // too old, used already, or started in another browser
	signInFailed  = "failed"  // the app can't be reached, or its answer isn't right
	signInWaiting = "waiting" // known here, but switched off
)

// SignInStore keeps the sign-in app (the store).
type SignInStore interface {
	SignInApp(ctx context.Context) (store.SignInApp, error)
	SaveSignInApp(ctx context.Context, a store.SignInApp) error
	DeleteSignInApp(ctx context.Context) error
}

// signIns is what auth keeps for the sign-in app.
type signIns struct {
	client oidc.Client

	mu      sync.Mutex
	app     *store.SignInApp // once read; Issuer "" = none set up
	pending map[string]pendingSignIn
}

// pendingSignIn is a browser that is over at the app. Kept by its state.
type pendingSignIn struct {
	flow   oidc.Flow
	cred   string // appCred when it started
	client string
	at     time.Time
}

// signInApp returns the app that is set up; false = none.
func (a *auth) signInApp(ctx context.Context) (store.SignInApp, bool, error) {
	if a.cfg.SignIn == nil || a.cfg.Users == nil || a.cfg.Box == nil || a.cfg.Mode != AuthPassword {
		return store.SignInApp{}, false, nil
	}
	a.signIns.mu.Lock()
	defer a.signIns.mu.Unlock()
	if a.signIns.app == nil {
		ctx, cancel := context.WithTimeout(ctx, dbTimeout)
		defer cancel()
		app, err := a.cfg.SignIn.SignInApp(ctx)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return store.SignInApp{}, false, err
		}
		a.signIns.app = &app
	}
	return *a.signIns.app, a.signIns.app.Issuer != "", nil
}

// appInUse is signInApp while it's switched on.
func (a *auth) appInUse(ctx context.Context) (store.SignInApp, bool, error) {
	app, set, err := a.signInApp(ctx)
	return app, set && app.Enabled, err
}

// appCred identifies the app the way credential identifies a password: a
// session opened through another one is over.
func appCred(app store.SignInApp) string {
	return fingerprint([]byte("sign-in-app\n" + app.Issuer + "\n" + app.ClientID))
}

// stands reports whether a user's session still rests on what it was opened
// with: their password, or the sign-in app.
func (a *auth) stands(ctx context.Context, x session, u store.User) (bool, error) {
	if u.Subject == "" {
		return u.PasswordHash != "" && x.cred == credential(u.PasswordHash), nil
	}
	app, on, err := a.appInUse(ctx)
	return on && u.Issuer == app.Issuer && x.cred == appCred(app), err
}

func sealContext(issuer string) string { return "sign-in-app:" + issuer }

// oidcApp is the app as internal/oidc wants it, with the secret opened.
func (a *auth) oidcApp(app store.SignInApp) (oidc.App, error) {
	out := oidc.App{Issuer: app.Issuer, ClientID: app.ClientID, RedirectURL: app.RedirectURL,
		UsernameClaim: app.UsernameClaim, GroupsClaim: app.GroupsClaim, CACert: app.CACert}
	if app.ClientSecret == "" {
		return out, nil
	}
	var err error
	out.ClientSecret, err = a.cfg.Box.Open(app.ClientSecret, sealContext(app.Issuer))
	return out, err
}

func (a *auth) signInCookie(w http.ResponseWriter, r *http.Request, state string, age time.Duration) {
	c := &http.Cookie{ // #nosec G124 -- Secure follows the deployment, as for the session
		Name: signInCookie, Value: state, Path: signInPath, MaxAge: int(age.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: a.cfg.SecureCookie || r.TLS != nil, // Lax: it has to come back from another site
	}
	if state == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

// backToPage ends on Rackward's own page, never on an address from the request.
func backToPage(w http.ResponseWriter, r *http.Request, problem string) {
	to := "/"
	if problem != "" {
		to = "/?signin=" + problem
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (a *auth) warn(msg string, args ...any) {
	if a.log != nil {
		a.log.Warn(msg, args...)
	}
}

// remember keeps a sign-in under way. When there are too many, the oldest of
// that address goes, then the oldest of all.
func (a *auth) remember(p pendingSignIn) {
	a.signIns.mu.Lock()
	defer a.signIns.mu.Unlock()
	if a.signIns.pending == nil {
		a.signIns.pending = map[string]pendingSignIn{}
	}
	all := a.signIns.pending
	dropOldest := func(limit int, of func(pendingSignIn) bool) {
		oldest, n := "", 0
		for state, x := range all {
			if of(x) {
				if n++; oldest == "" || x.at.Before(all[oldest].at) {
					oldest = state
				}
			}
		}
		if n >= limit {
			delete(all, oldest)
		}
	}
	for state, x := range all {
		if p.at.Sub(x.at) >= signInTime {
			delete(all, state)
		}
	}
	dropOldest(maxSignInsEach, func(x pendingSignIn) bool { return x.client == p.client })
	dropOldest(maxSignIns, func(pendingSignIn) bool { return true })
	all[p.flow.State] = p
}

// take returns a sign-in under way, once.
func (a *auth) take(state string) (pendingSignIn, bool) {
	a.signIns.mu.Lock()
	defer a.signIns.mu.Unlock()
	p, ok := a.signIns.pending[state]
	delete(a.signIns.pending, state)
	return p, ok && a.now().Sub(p.at) < signInTime
}

// GET /api/oidc/start sends the browser to the sign-in app.
func (a *auth) handleSignInStart(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	app, on, err := a.appInUse(r.Context())
	if _, _, ok := a.account(r.Context()); err != nil || !on || !ok {
		backToPage(w, r, signInFailed)
		return
	}
	// The cookie has to be there when the app sends the browser back, so begin
	// at the address it sends it to. Once: a proxy may change the Host header.
	if home, err := url.Parse(app.RedirectURL); err == nil && !strings.EqualFold(home.Host, r.Host) && !r.URL.Query().Has("moved") {
		http.Redirect(w, r, home.Scheme+"://"+home.Host+signInPath+"/start?moved=1", http.StatusSeeOther)
		return
	}
	conf, err := a.oidcApp(app)
	if err != nil {
		a.warn("sign-in app: enter its secret again on Users and access", "app", app.Name, "err", err)
		backToPage(w, r, signInFailed)
		return
	}
	to, flow, err := a.signIns.client.Start(r.Context(), conf)
	if err != nil {
		a.warn("sign-in app: could not start a sign-in", "app", app.Name, "err", err)
		backToPage(w, r, signInFailed)
		return
	}
	a.remember(pendingSignIn{flow: flow, cred: appCred(app), client: a.clientKey(r), at: a.now()})
	a.signInCookie(w, r, flow.State, signInTime)
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// GET /api/oidc/callback is where the app sends the browser back to.
func (a *auth) handleSignInBack(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	a.signInCookie(w, r, "", 0)
	backToPage(w, r, a.finishSignIn(w, r))
}

// finishSignIn opens the session, or says what to tell the person.
func (a *auth) finishSignIn(w http.ResponseWriter, r *http.Request) string {
	q := r.URL.Query()
	state := q.Get("state")
	c, err := r.Cookie(signInCookie)
	if err != nil || state == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(state)) != 1 {
		return signInExpired
	}
	p, ok := a.take(state)
	if !ok {
		return signInExpired
	}
	app, on, err := a.appInUse(r.Context())
	if err != nil || !on || appCred(app) != p.cred {
		return signInFailed
	}
	conf, err := a.oidcApp(app)
	if err != nil {
		a.warn("sign-in app: enter its secret again on Users and access", "app", app.Name, "err", err)
		return signInFailed
	}
	// Counted apart from wrong passwords: a broken app must not lock out the
	// password login.
	client := "app " + a.clientKey(r)
	if a.limited(client) {
		return signInFailed
	}
	person, err := a.signIns.client.Finish(r.Context(), conf, p.flow, q)
	if err != nil {
		a.failed(client)
		text := err.Error() // may hold the app's whole answer
		a.warn("sign-in app: a sign-in didn't work", "app", app.Name, "err", text[:min(len(text), 600)])
	}
	if errors.Is(err, oidc.ErrRefused) {
		a.signIn(r, "unknown", "login_failed", "Sign-in with "+app.Name+" refused by the app, or cancelled", false)
		return signInRefused
	}
	if err != nil {
		a.signIn(r, "unknown", "login_failed", "Sign-in with "+app.Name+" failed: its answer could not be used", false)
		return signInFailed
	}
	// From here on nobody else changes accounts: no name is given twice.
	a.changeMu.Lock()
	defer a.changeMu.Unlock()
	// The app may have been switched off or changed while it was answering.
	if now, on, err := a.appInUse(r.Context()); err != nil || !on || appCred(now) != p.cred {
		return signInFailed
	}
	acct, _, ok := a.account(r.Context())
	if !ok {
		return signInFailed
	}
	u, err := a.personUser(r, app, person, acct.Username)
	if err != nil {
		a.warn("sign-in app: could not keep who signed in", "app", app.Name, "err", err)
		return signInFailed
	}
	if !u.Enabled {
		a.signIn(r, u.Username, "login_failed", "Sign-in with "+app.Name+" refused: "+u.Username+" is switched off", false)
		return signInWaiting
	}
	if err := a.setCookie(w, r, u.ID, appCred(app), a.cfg.SessionTTL); err != nil {
		a.warn("sign-in app: could not open a session", "err", err)
		return signInFailed
	}
	a.signIn(r, u.Username, "login", "Signed in with "+app.Name, true)
	a.touchLogin(r.Context(), u.ID)
	return ""
}

// personUser is the user a person has here, made on their first sign-in. It
// goes by who they are in the app, never by a name (with changeMu held).
func (a *auth) personUser(r *http.Request, app store.SignInApp, p oidc.Person, admin string) (store.User, error) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	role := store.RoleViewer
	if app.AdminGroup != "" && slices.Contains(p.Groups, app.AdminGroup) {
		role = store.RoleAdmin
	}
	note := func(action string, u store.User, msg string) {
		a.record(model.LogEntry{Category: model.LogConfig, Action: action, Actor: u.Username, Remote: a.clientAddr(r),
			Subject: "user:" + strconv.FormatInt(u.ID, 10), Severity: model.SevNotice, Outcome: model.OutcomeSuccess, Message: msg})
	}
	u, err := a.cfg.Users.UserBySubject(ctx, app.Issuer, p.Subject)
	switch {
	case err == nil:
		if app.AdminGroup != "" && u.Role != role {
			u.Role = role
			if err := a.cfg.Users.UpdateUser(ctx, u); err != nil {
				return store.User{}, err
			}
			note("user_changed", u, roleChange(u)+", from the group "+app.AdminGroup+" in "+app.Name)
		}
		return u, nil
	case !errors.Is(err, store.ErrNotFound):
		return store.User{}, err
	}
	users, err := a.cfg.Users.Users(ctx)
	if err != nil {
		return store.User{}, err
	}
	if len(users) >= maxUsers {
		return store.User{}, errors.New("there are already " + strconv.Itoa(maxUsers) + " users: delete one on Users and access")
	}
	taken := []string{admin}
	for _, x := range users {
		taken = append(taken, x.Username)
	}
	u = store.User{Username: personName(p.Name, app.Name, taken), Role: role, Enabled: app.NewPeople != store.NewPeopleWait,
		Created: a.now().UTC(), By: app.Name, Issuer: app.Issuer, Subject: p.Subject}
	if u.ID, err = a.cfg.Users.AddUser(ctx, u); err != nil {
		return store.User{}, err
	}
	msg := "Added " + u.Username + ", who signed in with " + app.Name + " for the first time"
	if !u.Enabled {
		msg += " and waits for your OK"
	}
	note("user_added", u, msg)
	return u, nil
}

func roleChange(u store.User) string {
	if u.Role == store.RoleAdmin {
		return "Made " + u.Username + " an admin"
	}
	return "Made " + u.Username + " view-only"
}

// userName makes a name Rackward accepts out of what an app calls someone.
func userName(s string) string {
	return strings.Map(func(c rune) rune {
		switch {
		case c == ' ':
			return '.'
		case reUserName.MatchString(string(c)):
			return c
		}
		return -1
	}, strings.TrimSpace(s))
}

// personName is a free name for someone new. One that exists already gets the
// app's name behind it: the two are never the same user.
func personName(theirs, app string, taken []string) string {
	free := func(n string) bool {
		return !slices.ContainsFunc(taken, func(t string) bool { return strings.EqualFold(t, n) })
	}
	cut := func(s string, n int) string { return s[:min(len(s), n)] } // ASCII only
	base := cmp.Or(cut(userName(theirs), 32), "user")
	if free(base) {
		return base
	}
	end := "-" + cmp.Or(cut(strings.ToLower(strings.ReplaceAll(userName(app), ".", "-")), 14), "app")
	for n := 1; ; n++ {
		tail := end
		if n > 1 {
			tail += "-" + strconv.Itoa(n)
		}
		if name := cut(base, 32-len(tail)) + tail; free(name) {
			return name
		}
	}
}

// endAppSessions signs out everyone who came in through an app.
func (a *auth) endAppSessions(app store.SignInApp) {
	cred := appCred(app)
	var gone []string
	a.mu.Lock()
	for h, x := range a.sessions {
		if x.user != 0 && x.cred == cred {
			delete(a.sessions, h)
			gone = append(gone, h)
		}
	}
	a.mu.Unlock()
	if len(gone) > 0 {
		a.persist("end the sessions of the sign-in app", func(ctx context.Context, s SessionStore) error { return s.DeleteLoginSessions(ctx, gone...) })
	}
}

// --- the admin's settings ---

// SignInAppDTO is GET /api/sign-in-app.
type SignInAppDTO struct {
	Available     bool   `json:"available"` // false: only with server.auth: password
	Mode          string `json:"mode"`
	Set           bool   `json:"set"`
	Enabled       bool   `json:"enabled"`
	Name          string `json:"name"`
	Issuer        string `json:"issuer"`
	ClientID      string `json:"client_id"`
	HasSecret     bool   `json:"has_secret"` // the secret itself is never sent
	RedirectURL   string `json:"redirect_url"`
	UsernameClaim string `json:"username_claim"`
	GroupsClaim   string `json:"groups_claim"`
	AdminGroup    string `json:"admin_group"`
	NewPeople     string `json:"new_people"`
	CACert        string `json:"ca_cert"`
}

type signInAppBody struct {
	Enabled       *bool   `json:"enabled"`
	Name          *string `json:"name"`
	Issuer        *string `json:"issuer"`
	ClientID      *string `json:"client_id"`
	ClientSecret  *string `json:"client_secret"` // left out = as it is; "" = none (a public client)
	RedirectURL   *string `json:"redirect_url"`
	UsernameClaim *string `json:"username_claim"`
	GroupsClaim   *string `json:"groups_claim"`
	AdminGroup    *string `json:"admin_group"`
	NewPeople     *string `json:"new_people"`
	CACert        *string `json:"ca_cert"`
}

func (s *server) signInReady(w http.ResponseWriter) bool {
	c := s.auth.cfg
	if c.Mode != AuthPassword || c.SignIn == nil || c.Users == nil || c.Box == nil {
		writeError(w, http.StatusConflict, "signing in with another app needs server.auth: password (it is "+c.Mode+")")
		return false
	}
	return true
}

func (s *server) signInAppDTO(ctx context.Context) (SignInAppDTO, error) {
	c := s.auth.cfg
	out := SignInAppDTO{Mode: c.Mode, Available: c.Mode == AuthPassword && c.SignIn != nil && c.Users != nil && c.Box != nil,
		UsernameClaim: defaultNameFrom, GroupsClaim: defaultGroups, NewPeople: store.NewPeopleLook}
	app, set, err := s.auth.signInApp(ctx)
	if err != nil || !set {
		return out, err
	}
	out.Set, out.Enabled, out.Name, out.Issuer, out.ClientID, out.HasSecret = true, app.Enabled, app.Name, app.Issuer, app.ClientID, app.ClientSecret != ""
	out.RedirectURL, out.UsernameClaim, out.GroupsClaim = app.RedirectURL, app.UsernameClaim, app.GroupsClaim
	out.AdminGroup, out.NewPeople, out.CACert = app.AdminGroup, app.NewPeople, app.CACert
	return out, nil
}

// GET /api/sign-in-app
func (s *server) signInApp(w http.ResponseWriter, r *http.Request) {
	out, err := s.signInAppDTO(r.Context())
	if err != nil {
		s.signInFailed(w, "load the sign-in app", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) signInFailed(w http.ResponseWriter, what string, err error) {
	s.log.Error("api: sign-in app", "what", what, "err", err)
	writeError(w, http.StatusInternalServerError, "could not "+what)
}

// checkFailed answers with the sentence for the admin; the rest is in the log.
func (s *server) checkFailed(w http.ResponseWriter, err error) {
	s.log.Warn("sign-in app: the check failed", "err", err)
	var p *oidc.Problem
	if errors.As(err, &p) {
		writeError(w, http.StatusBadRequest, "That address doesn't work: "+p.Say+".")
		return
	}
	writeError(w, http.StatusBadRequest, "That address could not be checked; the log says why.")
}

// POST /api/sign-in-app/check {issuer, ca_cert?}: is there a sign-in app?
func (s *server) checkSignInApp(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Issuer string `json:"issuer"`
		CACert string `json:"ca_cert"`
	}
	if !s.signInReady(w) || !decodeStrict(w, r, &b) {
		return
	}
	if len(b.CACert) > maxCACert {
		writeError(w, http.StatusBadRequest, "the certificate is too long")
		return
	}
	found, err := s.auth.signIns.client.Check(r.Context(), b.Issuer, b.CACert)
	if err != nil {
		s.checkFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"issuer": found.Issuer, "pkce": found.PKCE, "groups": found.Groups})
}

// applySignIn puts what was sent into app, or says what is wrong with it. The
// issuer and the secret are the caller's.
func applySignIn(b signInAppBody, app *store.SignInApp) string {
	texts := []struct {
		from     *string
		to       *string
		what     string
		most     int
		optional bool
	}{
		{b.Name, &app.Name, "the name on the button", 40, false},
		{b.ClientID, &app.ClientID, "the client ID", 255, false},
		{b.RedirectURL, &app.RedirectURL, "the return address", 500, false},
		{b.UsernameClaim, &app.UsernameClaim, "the field for the name", 100, false},
		{b.GroupsClaim, &app.GroupsClaim, "the field for the groups", 100, false},
		{b.AdminGroup, &app.AdminGroup, "the admin group", 200, true},
		{b.CACert, &app.CACert, "the certificate", maxCACert, true},
	}
	for _, t := range texts {
		if t.from != nil {
			*t.to = strings.TrimSpace(*t.from)
		}
		if *t.to == "" && !t.optional {
			return "enter " + t.what
		}
		if len(*t.to) > t.most {
			return t.what + " is too long"
		}
	}
	if strings.ContainsFunc(app.Name, func(c rune) bool { return c < ' ' }) {
		return "the name on the button has to be one line"
	}
	u, err := url.Parse(app.RedirectURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.Path != callbackPath || u.RawQuery != "" || u.Fragment != "" {
		return "the return address is Rackward's own address with " + callbackPath + " behind it"
	}
	if b.NewPeople != nil {
		if app.NewPeople = *b.NewPeople; app.NewPeople != store.NewPeopleLook && app.NewPeople != store.NewPeopleWait {
			return "new_people is look or wait"
		}
	}
	if b.Enabled != nil {
		app.Enabled = *b.Enabled
	}
	return ""
}

// PUT /api/sign-in-app: what's left out stays. A new address is checked, and
// needs the secret again: a kept one would otherwise be sent to it.
func (s *server) putSignInApp(w http.ResponseWriter, r *http.Request) {
	var b signInAppBody
	if !s.signInReady(w) || !decodeStrict(w, r, &b) {
		return
	}
	s.auth.changeMu.Lock()
	defer s.auth.changeMu.Unlock()
	was, set, err := s.auth.signInApp(r.Context())
	if err != nil {
		s.signInFailed(w, "load the sign-in app", err)
		return
	}
	app := was
	if !set {
		app = store.SignInApp{Enabled: true, UsernameClaim: defaultNameFrom, GroupsClaim: defaultGroups, NewPeople: store.NewPeopleLook}
	}
	if msg := applySignIn(b, &app); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if !set && b.Issuer == nil {
		writeError(w, http.StatusBadRequest, "enter the app's address")
		return
	}
	if (b.Issuer != nil && *b.Issuer != was.Issuer) || app.CACert != was.CACert {
		typed := was.Issuer
		if b.Issuer != nil {
			typed = *b.Issuer
		}
		found, err := s.auth.signIns.client.Check(r.Context(), typed, app.CACert)
		if err != nil {
			s.checkFailed(w, err)
			return
		}
		app.Issuer = found.Issuer
	}
	switch {
	case b.ClientSecret != nil && len(*b.ClientSecret) > 1000:
		writeError(w, http.StatusBadRequest, "the client secret is too long")
		return
	case b.ClientSecret != nil:
		app.ClientSecret = ""
		if secret := strings.TrimSpace(*b.ClientSecret); secret != "" {
			if app.ClientSecret, err = s.auth.cfg.Box.Seal(secret, sealContext(app.Issuer)); err != nil {
				s.signInFailed(w, "encrypt the secret", err)
				return
			}
		}
	case !set || (app.Issuer != was.Issuer && was.ClientSecret != ""):
		writeError(w, http.StatusBadRequest, "enter the client secret: this is a new address")
		return
	}
	app.Updated = time.Now().UTC()
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := s.auth.cfg.SignIn.SaveSignInApp(ctx, app); err != nil {
		s.signInFailed(w, "save the sign-in app", err)
		return
	}
	s.auth.useSignInApp(app)
	if set && (!app.Enabled || appCred(app) != appCred(was)) {
		s.auth.endAppSessions(was)
	}
	what := "Changed how people sign in with " + app.Name
	switch {
	case !set:
		what = "Set up signing in with " + app.Name
	case was.Enabled && !app.Enabled:
		what = "Switched off signing in with " + app.Name
	case !was.Enabled && app.Enabled:
		what = "Switched on signing in with " + app.Name
	}
	s.recordSignInApp(r, what)
	s.signInApp(w, r)
}

func (a *auth) useSignInApp(app store.SignInApp) {
	a.signIns.mu.Lock()
	defer a.signIns.mu.Unlock()
	a.signIns.app = &app
}

// DELETE /api/sign-in-app forgets the app and its secret. Everyone who came in
// through it is signed out; they stay on the list, with their tokens.
func (s *server) deleteSignInApp(w http.ResponseWriter, r *http.Request) {
	if !s.signInReady(w) {
		return
	}
	s.auth.changeMu.Lock()
	defer s.auth.changeMu.Unlock()
	was, set, err := s.auth.signInApp(r.Context())
	if err != nil {
		s.signInFailed(w, "load the sign-in app", err)
		return
	}
	if set {
		ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
		defer cancel()
		if err := s.auth.cfg.SignIn.DeleteSignInApp(ctx); err != nil {
			s.signInFailed(w, "remove the sign-in app", err)
			return
		}
		s.auth.useSignInApp(store.SignInApp{})
		s.auth.endAppSessions(was)
		s.recordSignInApp(r, "Removed signing in with "+was.Name)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) recordSignInApp(r *http.Request, msg string) {
	s.auth.record(model.LogEntry{Category: model.LogConfig, Action: "sign_in_app_changed", Actor: requestUser(r), Remote: s.auth.clientAddr(r),
		Subject: "sign-in-app", Severity: model.SevNotice, Outcome: model.OutcomeSuccess, Message: msg})
}
