package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/store"
)

// Auth modes (decision 0001 D3, 0009). They match config.Auth*.
const (
	AuthPassword = "password"
	AuthProxy    = "proxy"
	AuthNone     = "none"
)

// AuthConfig says how /api is protected.
type AuthConfig struct {
	Mode         string // password | proxy | none; anything else locks /api
	PasswordHash []byte // bcrypt, for password mode
	SessionTTL   time.Duration
	SecureCookie bool // set the cookie's Secure flag (base_url is https)
	ProxyHeader  string
	// Who is an admin in proxy mode (decision 0145): people in one of
	// ProxyAdminGroups, as ProxyGroupsHeader says. Both empty: everyone.
	ProxyGroupsHeader string
	ProxyAdminGroups  []string
	TrustedProxies    []netip.Prefix // who may say whom a request is from (ProxyHeader, X-Forwarded-For)
	Hosts             []string       // names Rackward is opened under, from the config (origin.go)
	Demo              bool           // reported by /api/session so the UI can say it's the demo lab
	// Accounts keeps the admin account made in the app on first run (decision
	// 0027), used in password mode when PasswordHash is empty. nil = no setup.
	Accounts AccountStore
	// Tokens keeps the API tokens (M27, decision 0055); nil = none can exist.
	// Used in password and proxy modes only.
	Tokens TokenStore
	// Users keeps the view-only users (decision 0145); nil = none can exist.
	Users UserStore
	// SignIn keeps the app people sign in with, and Box opens its secret
	// (decision 0146); nil = there is no such app. Password mode only.
	SignIn SignInStore
	Box    *secret.Box
	// Sessions keeps the login sessions so a restart doesn't sign anyone out
	// (decision 0061); nil = in memory only, a restart ends them.
	Sessions SessionStore
	// MetricsPublic lets /metrics answer without a token (metrics.public,
	// M28, decision 0056). Off by default.
	MetricsPublic bool
}

// AccountStore is the admin account in the database (decision 0027).
type AccountStore interface {
	Account(ctx context.Context) (store.Account, error)
	CreateAccount(ctx context.Context, a store.Account) error
	UpdateAccount(ctx context.Context, a store.Account) error
}

// SessionStore keeps the login sessions in the database (decision 0061), by
// the SHA-256 of their token.
type SessionStore interface {
	LoginSessions(ctx context.Context, now time.Time) ([]store.LoginSession, error)
	SaveLoginSession(ctx context.Context, x store.LoginSession) error
	DeleteLoginSessions(ctx context.Context, hashes ...string) error
	DeleteLoginSessionsExcept(ctx context.Context, user int64, keep string) error
}

// UserStore keeps the view-only users (the store).
type UserStore interface {
	Users(ctx context.Context) ([]store.User, error)
	User(ctx context.Context, id int64) (store.User, error)
	UserByName(ctx context.Context, name string) (store.User, error)
	UserBySubject(ctx context.Context, issuer, subject string) (store.User, error)
	AddUser(ctx context.Context, u store.User) (int64, error)
	UpdateUser(ctx context.Context, u store.User) error
	DeleteUser(ctx context.Context, id int64) error
	TouchUserLogin(ctx context.Context, id int64, at time.Time) error
}

// configUser is the default name for a password set in the config.
const configUser = "admin"

// Account rules (decision 0027). bcrypt reads at most 72 bytes.
const (
	minPasswordLen = 8
	maxPasswordLen = 72
)

var reUsername = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,63}$`)

const (
	sessionCookie  = "rackward_session"
	maxSessions    = 256                  // for each account
	stayTTL        = 365 * 24 * time.Hour // a user with "stay signed in for a year"
	loginFailLimit = 5                    // failed logins per client address …
	loginFailSpan  = time.Minute          // … within this window, then 429 until it ends
)

type ctxKey int

const sessionKey ctxKey = iota

// session is one signed-in browser, kept by the SHA-256 of its token.
type session struct {
	exp  time.Time
	cred string // credential(password hash) or appCred when it was opened: another password or app ends it
	user int64  // who signed in: 0 = the admin account
}

// auth holds the sessions: in memory, and in cfg.Sessions when set, so a
// restart doesn't sign anyone out (decision 0061, amending 0009).
type auth struct {
	cfg AuthConfig
	now func() time.Time

	mu       sync.Mutex
	sessions map[string]session // tokenHash(token) → session
	fails    map[string][]time.Time
	told     map[string]time.Time // blocked clients in the log, once per loginFailSpan

	audit func(model.LogEntry) // the log's audit trail (decision 0021); nil = not recorded
	proxy proxySeen

	acctMu sync.Mutex     // guards acct and absent
	acct   *store.Account // the stored account once read (nil = not read yet or none)
	absent bool           // there's a config password and nothing stored beside it

	changeMu sync.Mutex // one account change at a time

	signIns signIns // the sign-in app (oidc.go)

	touched map[int64]time.Time // token ID → last recorded use (guarded by mu)
	// route says which route pattern a request will reach (set by New, from
	// the mux): a token may only read the routes on its scope's list.
	route func(*http.Request) string

	ui string // the web build's ID, sent with every session answer (indexPage)

	log *slog.Logger // nil = not logged
}

// account returns the admin account. A new config hash takes back the
// password (decision 0044). Keep only the name chosen for that config login,
// never the replaced password or recovery code. A first-run account is separate.
func (a *auth) account(ctx context.Context) (acct store.Account, fromConfig, ok bool) {
	x, found, err := a.stored(ctx)
	if len(a.cfg.PasswordHash) == 0 {
		return x, false, found
	}
	switch {
	case err != nil:
		// The stored account may have replaced this password: let nobody in
		// rather than accept the old one.
		return store.Account{}, false, false
	case found && x.ReplacesConfig == fingerprint(a.cfg.PasswordHash):
		return x, false, true
	}
	name := configUser
	if found && x.ReplacesConfig != "" {
		name = x.Username
	}
	return store.Account{Username: name, PasswordHash: string(a.cfg.PasswordHash)}, true, true
}

// stored reads the account kept in the database, once.
func (a *auth) stored(ctx context.Context) (store.Account, bool, error) {
	if a.cfg.Accounts == nil {
		return store.Account{}, false, nil
	}
	a.acctMu.Lock()
	defer a.acctMu.Unlock()
	if a.acct != nil {
		return *a.acct, true, nil
	}
	if a.absent {
		return store.Account{}, false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	x, err := a.cfg.Accounts.Account(ctx)
	if errors.Is(err, store.ErrNotFound) {
		// Without a config password the account can still appear (first-run
		// setup), so only the other case is remembered.
		a.absent = len(a.cfg.PasswordHash) > 0
		return store.Account{}, false, nil
	}
	if err != nil {
		return store.Account{}, false, err
	}
	if a.cfg.Mode == AuthPassword && len(a.cfg.PasswordHash) > 0 &&
		x.ReplacesConfig != "" && x.ReplacesConfig != fingerprint(a.cfg.PasswordHash) {
		// Older releases freed the renamed login on rotation. Don't hide
		// someone who has since been given that name (decision 0145).
		msg := "Using the configured password and keeping the saved admin username"
		if a.cfg.Users != nil && x.Username != configUser {
			switch _, err := a.cfg.Users.UserByName(ctx, x.Username); {
			case err == nil:
				x.Username = configUser
				msg = "Using admin and the configured password because another user has the saved name"
			case !errors.Is(err, store.ErrNotFound):
				return store.Account{}, false, err
			}
		}
		// Report the active setting once when loading the account, not on every request.
		a.record(model.LogEntry{Category: model.LogLogin, Action: "config_password_active", Message: msg, Severity: model.SevInfo})
	}
	a.acct = &x
	return x, true, nil
}

// setupNeeded: password login is on and no account exists yet, so the first
// visitor creates it.
func (a *auth) setupNeeded(ctx context.Context) bool {
	if a.cfg.Mode != AuthPassword || a.cfg.Accounts == nil || len(a.cfg.PasswordHash) > 0 {
		return false
	}
	_, found, err := a.stored(ctx)
	return !found && err == nil
}

// SetupNeeded reports whether the first visitor still has to create the admin
// account (for the start-up log line).
func SetupNeeded(ctx context.Context, cfg AuthConfig) bool {
	return newAuth(cfg).setupNeeded(ctx)
}

func newAuth(cfg AuthConfig) *auth {
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = 7 * 24 * time.Hour
	}
	return &auth{cfg: cfg, now: time.Now, sessions: map[string]session{}, fails: map[string][]time.Time{},
		told: map[string]time.Time{}}
}

// tokenHash is how a session is kept: never the token itself.
func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// credential identifies the password an account has now. A session opened
// with another one (changed in the config, or the account removed and made
// again) is over.
func credential(passwordHash string) string { return fingerprint([]byte(passwordHash)) }

// loadSessions reads the kept sessions back after a restart (decision 0061).
// None are lost to a shorter session_ttl: each ends by the new TTL at the
// latest, except for users who stay signed in for a year.
func (a *auth) loadSessions(ctx context.Context) error {
	if a.cfg.Sessions == nil || a.cfg.Mode != AuthPassword {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	now := a.now()
	kept, err := a.cfg.Sessions.LoginSessions(ctx, now)
	if err != nil {
		return err
	}
	last := now.Add(a.cfg.SessionTTL)
	stay := map[int64]bool{}
	if a.cfg.Users != nil {
		users, err := a.cfg.Users.Users(ctx)
		if err != nil {
			return err
		}
		for _, u := range users {
			stay[u.ID] = u.Stay
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, x := range kept {
		exp := x.Expires
		if exp.After(last) && !stay[x.UserID] {
			exp = last
		}
		a.sessions[x.Hash] = session{exp: exp, cred: x.Cred, user: x.UserID}
	}
	return nil
}

// persist runs a write to the kept sessions, if there are any. A failure only
// means the change doesn't outlive a restart, so it's logged, not returned.
func (a *auth) persist(what string, f func(ctx context.Context, s SessionStore) error) {
	if a.cfg.Sessions == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	if err := f(ctx, a.cfg.Sessions); err != nil && a.log != nil {
		a.log.Warn("login sessions: could not "+what, "err", err)
	}
}

// who returns who the request is from; no name = nobody.
func (a *auth) who(r *http.Request) identity {
	switch a.cfg.Mode {
	case AuthNone:
		return identity{Name: "anonymous", Role: store.RoleAdmin}
	case AuthProxy:
		if !a.fromTrustedProxy(r) {
			return identity{}
		}
		if name := strings.TrimSpace(r.Header.Get(a.cfg.ProxyHeader)); name != "" {
			return identity{Name: name, Role: a.proxyRole(r)}
		}
	case AuthPassword:
		if c, err := r.Cookie(sessionCookie); err == nil {
			return a.signedInAs(r.Context(), c.Value)
		}
	}
	return identity{}
}

// signedInAs returns whose session a cookie's token is. One that has expired,
// was opened with another password, or belongs to a user who is gone or
// switched off is ended.
func (a *auth) signedInAs(ctx context.Context, token string) identity {
	h, x, ok := a.findSession(token)
	if !ok {
		return identity{}
	}
	// No account (removed with reset-login), or one the database can't read:
	// no session stands, a user's neither.
	acct, _, ok := a.account(ctx)
	if !ok {
		return identity{}
	}
	if x.user == 0 {
		if x.cred != credential(acct.PasswordHash) {
			a.endSession(h)
			return identity{}
		}
		return identity{Name: acct.Username, Role: store.RoleAdmin}
	}
	if a.cfg.Users == nil {
		return identity{}
	}
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	u, err := a.cfg.Users.User(ctx, x.user)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return identity{} // not known now; the session stays
	}
	ok = err == nil && u.Enabled
	if ok {
		if ok, err = a.stands(ctx, x, u); err != nil {
			return identity{} // as above
		}
	}
	if !ok {
		a.endSession(h)
		return identity{}
	}
	return identity{Name: u.Username, UserID: u.ID, Role: u.Role, App: u.Subject != ""}
}

func (a *auth) fromTrustedProxy(r *http.Request) bool {
	ip, ok := remoteIP(r)
	if !ok {
		return false
	}
	return a.trusted(ip)
}

func remoteIP(r *http.Request) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return ip.Unmap().WithZone(""), true
}

// findSession returns the live session of a token, with its hash.
func (a *auth) findSession(token string) (string, session, bool) {
	h := tokenHash(token)
	a.mu.Lock()
	x, ok := a.sessions[h]
	a.mu.Unlock()
	if ok && !a.now().Before(x.exp) {
		a.endSession(h)
		ok = false
	}
	return h, x, ok
}

// endSession signs one browser out.
func (a *auth) endSession(h string) {
	a.mu.Lock()
	delete(a.sessions, h)
	a.mu.Unlock()
	a.persist("end a session", func(ctx context.Context, s SessionStore) error { return s.DeleteLoginSessions(ctx, h) })
}

// stillValid is checked by long-lived requests (SSE, cameras) so a logout, an
// expired session or a user who was switched off ends them.
func (a *auth) stillValid(r *http.Request) bool {
	id := a.who(r)
	return id.Name != "" && id.Role == identityOf(r).Role
}

// newSession opens a session for an account (0 = the admin's) with the
// password cred identifies, and keeps it.
func (a *auth) newSession(user int64, cred string, ttl time.Duration) (string, time.Time, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", time.Time{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	h := tokenHash(token)
	now := a.now()
	exp := now.Add(ttl)
	var gone []string
	a.mu.Lock()
	mine := 0
	for t, x := range a.sessions {
		if !now.Before(x.exp) {
			delete(a.sessions, t)
			gone = append(gone, t)
		} else if x.user == user {
			mine++
		}
	}
	for ; mine >= maxSessions; mine-- { // drop the account's one closest to expiry: nobody can push someone else out
		oldest := ""
		for t, x := range a.sessions {
			if x.user == user && (oldest == "" || x.exp.Before(a.sessions[oldest].exp)) {
				oldest = t
			}
		}
		delete(a.sessions, oldest)
		gone = append(gone, oldest)
	}
	a.sessions[h] = session{exp: exp, cred: cred, user: user}
	a.mu.Unlock()
	a.persist("keep a session", func(ctx context.Context, s SessionStore) error {
		if err := s.DeleteLoginSessions(ctx, gone...); err != nil {
			return err
		}
		return s.SaveLoginSession(ctx, store.LoginSession{Hash: h, Cred: cred, Expires: exp, UserID: user})
	})
	return token, exp, nil
}

// limited reports whether the client has used up its failed logins.
func (a *auth) limited(client string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.used(client) >= loginFailLimit
}

// used counts the client's failures within loginFailSpan (with mu held).
func (a *auth) used(client string) int {
	cut := a.now().Add(-loginFailSpan)
	var keep []time.Time
	for _, t := range a.fails[client] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(a.fails, client)
	} else {
		a.fails[client] = keep
	}
	return len(keep)
}

func (a *auth) failed(client string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.count(client)
}

func (a *auth) count(client string) {
	if len(a.fails) > 4096 { // bound memory under a spray of addresses
		a.fails = map[string][]time.Time{}
	}
	a.fails[client] = append(a.fails[client], a.now())
}

// attempt counts a guess as a failure before it is checked, so that many sent
// at once can't get past the limit; passed takes a right one back. False: the
// client has none left.
func (a *auth) attempt(client string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.used(client) >= loginFailLimit {
		return false
	}
	a.count(client)
	return true
}

func (a *auth) passed(client string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if f := a.fails[client]; len(f) > 1 {
		a.fails[client] = f[:len(f)-1]
	} else {
		delete(a.fails, client)
	}
}

// firstBlock is true for the first refusal of a client in loginFailSpan: the
// log says it once, however often the client goes on.
func (a *auth) firstBlock(client string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if t, ok := a.told[client]; ok && now.Sub(t) < loginFailSpan {
		return false
	}
	if len(a.told) > 4096 {
		a.told = map[string]time.Time{}
	}
	a.told[client] = now
	return true
}

// clientKey is whom a guess is counted against.
func (a *auth) clientKey(r *http.Request) string { return cmp.Or(a.clientAddr(r), "?") }

// openAPIPath: the endpoints the login page needs, answered without a user.
func openAPIPath(p string) bool {
	return p == "/api/session" || p == "/api/login" || p == "/api/logout" || p == "/api/setup" || p == "/api/account/reset" ||
		p == signInPath+"/start" || p == callbackPath
}

// middleware guards /api/*, except the endpoints the login page needs.
func (a *auth) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// /metrics is guarded like /api (M28): it answers a token with the
		// metrics scope, a signed-in person, or anyone with metrics.public.
		if r.URL.Path == "/mcp" {
			a.mcpRequest(w, r, next)
			return
		}
		metricsPath := r.URL.Path == "/metrics"
		if (!strings.HasPrefix(r.URL.Path, "/api/") && !metricsPath) || openAPIPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if a.cfg.Mode == AuthPassword || a.cfg.Mode == AuthProxy {
			if tokenInURL(r) {
				writeError(w, http.StatusBadRequest, "send a token in the Authorization header (Bearer), never in the address")
				return
			}
			if secret, ok := bearer(r); ok {
				a.tokenRequest(w, r, secret, next)
				return
			}
		}
		if metricsPath && a.cfg.MetricsPublic && a.knownMode() {
			next.ServeHTTP(w, r)
			return
		}
		id := a.who(r)
		if id.Name == "" {
			if metricsPath {
				w.Header().Set("WWW-Authenticate", `Bearer realm="rackward"`)
				writeError(w, http.StatusUnauthorized, "send an API token with the metrics scope: Authorization: Bearer rwt_…")
				return
			}
			writeError(w, http.StatusUnauthorized, "not logged in")
			return
		}
		if a.cfg.Mode == AuthProxy {
			a.noteProxyUser(r, id.Name)
		}
		if id.viewer() && !viewerMay(a.route(r)) {
			writeError(w, http.StatusForbidden, onlyLooks)
			return
		}
		next.ServeHTTP(w, withIdentity(r, id))
	})
}

// mcpRequest guards /mcp (M31): a token with the mcp scope, sent as a
// Bearer header. A browser session isn't enough: an MCP client is a program
// with its own key, revocable on its own. With server.auth: none it's open,
// like the rest of the API.
func (a *auth) mcpRequest(w http.ResponseWriter, r *http.Request, next http.Handler) {
	switch {
	case a.cfg.Mode == AuthNone:
		next.ServeHTTP(w, withIdentity(r, identity{Name: "mcp", Role: store.RoleAdmin}))
		return
	case a.cfg.Mode != AuthPassword && a.cfg.Mode != AuthProxy:
		writeError(w, http.StatusUnauthorized, "not logged in")
		return
	case tokenInURL(r):
		writeError(w, http.StatusBadRequest, "send a token in the Authorization header (Bearer), never in the address")
		return
	}
	if secret, ok := bearer(r); ok {
		a.tokenRequest(w, r, secret, next)
		return
	}
	w.Header().Set("WWW-Authenticate", `Bearer realm="rackward"`)
	writeError(w, http.StatusUnauthorized, "send an API token with the mcp scope: Authorization: Bearer rwt_…")
}

// knownMode: an unknown server.auth locks everything (validation refuses one,
// this is the backstop), metrics.public included.
func (a *auth) knownMode() bool {
	return a.cfg.Mode == AuthPassword || a.cfg.Mode == AuthProxy || a.cfg.Mode == AuthNone
}

type sessionInfo struct {
	Mode          string `json:"mode"`
	Authenticated bool   `json:"authenticated"`
	User          string `json:"user,omitempty"`
	Role          string `json:"role,omitempty"` // admin | viewer (decision 0145), once signed in
	Demo          bool   `json:"demo,omitempty"` // serve --demo: the built-in fake lab (M9)
	// Setup: no admin account yet; the UI shows "create your account" (0027).
	Setup bool `json:"setup,omitempty"`
	// Account: where the password in use lives: "app" or "config"
	// (admin_password_hash). Password mode only, once logged in.
	Account string `json:"account,omitempty"`
	// SignInApp: the app people can sign in with, by its name, for the button on
	// the sign-in page. Via: the one this person came in with (decision 0146).
	SignInApp string `json:"sign_in_app,omitempty"`
	Via       string `json:"via,omitempty"`
	// Recovery: a recovery code exists, so a forgotten password can be reset in
	// the UI (decision 0044).
	Recovery bool `json:"recovery,omitempty"`
	// UI: the web build this server serves. A page showing another build loads
	// this one (after an update, signing in again would otherwise keep the old).
	UI string `json:"ui,omitempty"`
}

func (a *auth) info(r *http.Request) sessionInfo {
	id := a.who(r)
	out := sessionInfo{Mode: a.cfg.Mode, Authenticated: id.Name != "", User: id.Name, Role: id.Role, Demo: a.cfg.Demo, UI: a.ui}
	if a.cfg.Mode == AuthPassword {
		acct, fromConfig, ok := a.account(r.Context())
		out.Recovery = ok && acct.RecoveryHash != ""
		switch {
		case id.Name == "":
			out.Setup = a.setupNeeded(r.Context())
			if app, on, err := a.appInUse(r.Context()); err == nil && on && ok {
				out.SignInApp = app.Name
			}
		case id.App:
			out.Recovery = false
			if app, _, err := a.signInApp(r.Context()); err == nil {
				out.Via = app.Name
			}
		case id.UserID != 0:
			out.Account, out.Recovery = accountPlace(false), false // the code is the admin's
		case ok:
			out.Account = accountPlace(fromConfig)
		}
	}
	return out
}

func accountPlace(fromConfig bool) string {
	if fromConfig {
		return "config"
	}
	return "app"
}

func (a *auth) handleSession(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.info(r))
}

// setCookie starts a session for this browser, signed in to an account (0 =
// the admin's) with what cred identifies: a password or the sign-in app.
func (a *auth) setCookie(w http.ResponseWriter, r *http.Request, user int64, cred string, ttl time.Duration) error {
	token, exp, err := a.newSession(user, cred, ttl)
	if err != nil {
		return err
	}
	// Secure follows the deployment: https base_url or a TLS request. A plain-http
	// LAN install can't use Secure cookies at all.
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure is conditional on purpose, see above
		Name: sessionCookie, Value: token, Path: "/", Expires: exp,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: a.cfg.SecureCookie || r.TLS != nil,
	})
	return nil
}

func checkNewPassword(pw, confirm string) string {
	switch {
	case len(pw) < minPasswordLen:
		return "the password needs at least 8 characters"
	case len(pw) > maxPasswordLen:
		return "the password can be at most 72 bytes (a bcrypt limit)"
	case confirm != "" && confirm != pw:
		return "the two passwords don't match"
	}
	return ""
}

func (a *auth) handleLogin(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Mode != AuthPassword {
		writeError(w, http.StatusBadRequest, "password login is not enabled (server.auth is "+a.cfg.Mode+")")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "body must be JSON: {\"username\": \"…\", \"password\": \"…\"}")
		return
	}
	acct, fromConfig, ok := a.account(r.Context())
	if !ok && a.setupNeeded(r.Context()) {
		writeError(w, http.StatusConflict, "no admin account yet: create one first")
		return
	}
	client := a.clientKey(r)
	who := a.loginAccount(r.Context(), strings.TrimSpace(body.Username), acct, fromConfig, ok)
	if !a.attempt(client) {
		if a.firstBlock(client) {
			a.signIn(r, who.actor(), "login_blocked", "Sign-in refused: too many failed attempts in a minute", false)
		}
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "too many failed logins; wait a minute")
		return
	}
	// An unknown name, a user without a password or switched off, and a wrong
	// password give one answer after the same work, so names can't be guessed.
	hash := noHash()
	if who.hash != "" {
		hash = []byte(who.hash)
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(body.Password)) != nil || who.hash == "" {
		a.signIn(r, who.actor(), "login_failed", "Sign-in failed: wrong username or password", false)
		writeError(w, http.StatusUnauthorized, "wrong username or password")
		return
	}
	a.passed(client)
	if err := a.setCookie(w, r, who.ID, credential(who.hash), who.ttl); err != nil {
		writeError(w, http.StatusInternalServerError, "could not create a session")
		return
	}
	a.signIn(r, who.Name, "login", "Signed in", true)
	out := sessionInfo{Mode: a.cfg.Mode, Authenticated: true, User: who.Name, Role: who.Role, Demo: a.cfg.Demo, Account: accountPlace(false), UI: a.ui}
	if who.ID == 0 {
		out.Account, out.Recovery = accountPlace(fromConfig), acct.RecoveryHash != ""
	} else {
		a.touchLogin(r.Context(), who.ID)
	}
	writeJSON(w, http.StatusOK, out)
}

// loginAs is the account someone signs in to. No hash = it can't be signed in to.
type loginAs struct {
	ID         int64
	Name, Role string
	hash       string
	ttl        time.Duration
}

// actor is the name for the log. Never what was typed when nobody is called
// that: people type their password there.
func (l loginAs) actor() string { return cmp.Or(l.Name, "unknown") }

// loginAccount finds whom a typed name belongs to. The admin's comes first.
// Without an admin account nobody signs in.
func (a *auth) loginAccount(ctx context.Context, typed string, acct store.Account, fromConfig, ok bool) loginAs {
	// Older clients send only the password when it comes from the config.
	if ok && (strings.EqualFold(typed, acct.Username) || (fromConfig && typed == "")) {
		return loginAs{Name: acct.Username, Role: store.RoleAdmin, hash: acct.PasswordHash, ttl: a.cfg.SessionTTL}
	}
	if !ok || a.cfg.Users == nil || typed == "" {
		return loginAs{}
	}
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	u, err := a.cfg.Users.UserByName(ctx, typed)
	if err != nil {
		return loginAs{}
	}
	l := loginAs{ID: u.ID, Name: u.Username, Role: u.Role, ttl: a.cfg.SessionTTL}
	if u.Stay {
		l.ttl = stayTTL
	}
	if u.Enabled {
		l.hash = u.PasswordHash
	}
	return l
}

// noHash is what a password is compared with when there is none to compare.
var noHash = sync.OnceValue(func() []byte {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	h, _ := bcrypt.GenerateFromPassword(b, bcrypt.DefaultCost)
	return h
})

// touchLogin records a user's sign-in; not worth refusing one for.
func (a *auth) touchLogin(ctx context.Context, id int64) {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	if err := a.cfg.Users.TouchUserLogin(ctx, id, a.now()); err != nil && a.log != nil {
		a.log.Warn("users: could not record a sign-in", "err", err)
	}
}

func (a *auth) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if h, _, ok := a.findSession(c.Value); ok {
			id := a.signedInAs(r.Context(), c.Value)
			a.endSession(h)
			a.signIn(r, cmp.Or(id.Name, "unknown"), "logout", "Signed out", true)
		}
	}
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- clears the cookie; flags as on login
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: a.cfg.SecureCookie || r.TLS != nil,
	})
	writeJSON(w, http.StatusOK, sessionInfo{Mode: a.cfg.Mode})
}
