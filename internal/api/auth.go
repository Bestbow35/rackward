package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/model"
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
	Mode           string // password | proxy | none; anything else locks /api
	PasswordHash   []byte // bcrypt, for password mode
	SessionTTL     time.Duration
	SecureCookie   bool // set the cookie's Secure flag (base_url is https)
	ProxyHeader    string
	TrustedProxies []netip.Prefix
	Demo           bool // reported by /api/session so the UI can say it's the demo lab
	// Accounts keeps the admin account made in the app on first run (decision
	// 0027), used in password mode when PasswordHash is empty. nil = no setup.
	Accounts AccountStore
}

// AccountStore is the admin account in the database (decision 0027).
type AccountStore interface {
	Account(ctx context.Context) (store.Account, error)
	CreateAccount(ctx context.Context, a store.Account) error
	UpdateAccount(ctx context.Context, a store.Account) error
}

// configUser is the account name when the password hash comes from the config.
const configUser = "admin"

// Account rules (decision 0027). bcrypt reads at most 72 bytes.
const (
	minPasswordLen = 8
	maxPasswordLen = 72
)

var reUsername = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,63}$`)

const (
	sessionCookie  = "rackward_session"
	maxSessions    = 256
	loginFailLimit = 5           // failed logins per client address …
	loginFailSpan  = time.Minute // … within this window, then 429 until it ends
)

type ctxKey int

const sessionKey ctxKey = iota

// auth holds the in-memory sessions. A restart logs everyone out (decision 0009).
type auth struct {
	cfg AuthConfig
	now func() time.Time

	mu       sync.Mutex
	sessions map[string]time.Time // token → expiry
	fails    map[string][]time.Time

	audit func(model.LogEntry) // the log's audit trail (decision 0021); nil = not recorded
	proxy proxySeen

	acctMu sync.Mutex     // guards acct and setup
	acct   *store.Account // the in-app account once read (nil = not read yet or none)
}

// account returns the admin account: the config's hash (user "admin") or the
// one made in the app. ok is false when there is none yet.
func (a *auth) account(ctx context.Context) (acct store.Account, fromConfig, ok bool) {
	if len(a.cfg.PasswordHash) > 0 {
		return store.Account{Username: configUser, PasswordHash: string(a.cfg.PasswordHash)}, true, true
	}
	if a.cfg.Accounts == nil {
		return store.Account{}, false, false
	}
	a.acctMu.Lock()
	defer a.acctMu.Unlock()
	if a.acct != nil {
		return *a.acct, false, true
	}
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	x, err := a.cfg.Accounts.Account(ctx)
	if err != nil {
		return store.Account{}, false, false
	}
	a.acct = &x
	return x, false, true
}

// setupNeeded: password login is on and no account exists yet, so the first
// visitor creates it.
func (a *auth) setupNeeded(ctx context.Context) bool {
	if a.cfg.Mode != AuthPassword || a.cfg.Accounts == nil || len(a.cfg.PasswordHash) > 0 {
		return false
	}
	_, _, ok := a.account(ctx)
	return !ok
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
	return &auth{cfg: cfg, now: time.Now, sessions: map[string]time.Time{}, fails: map[string][]time.Time{}}
}

// user returns who the request is, or "" if it isn't authenticated.
func (a *auth) user(r *http.Request) string {
	switch a.cfg.Mode {
	case AuthNone:
		return "anonymous"
	case AuthProxy:
		if !a.fromTrustedProxy(r) {
			return ""
		}
		return strings.TrimSpace(r.Header.Get(a.cfg.ProxyHeader))
	case AuthPassword:
		if c, err := r.Cookie(sessionCookie); err == nil && a.valid(c.Value) {
			if acct, _, ok := a.account(r.Context()); ok {
				return acct.Username
			}
			return configUser
		}
	}
	return ""
}

func (a *auth) fromTrustedProxy(r *http.Request) bool {
	ip, ok := remoteIP(r)
	if !ok {
		return false
	}
	for _, p := range a.cfg.TrustedProxies {
		if p.Contains(ip) {
			return true
		}
	}
	return false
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

func (a *auth) valid(token string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.sessions[token]
	if !ok {
		return false
	}
	if !a.now().Before(exp) {
		delete(a.sessions, token)
		return false
	}
	return true
}

// stillValid is checked by long-lived requests (SSE) so a logout or an
// expired session ends them.
func (a *auth) stillValid(r *http.Request) bool { return a.user(r) != "" }

func (a *auth) newSession() (string, time.Time, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", time.Time{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	now := a.now()
	exp := now.Add(a.cfg.SessionTTL)
	a.mu.Lock()
	defer a.mu.Unlock()
	for t, e := range a.sessions {
		if !now.Before(e) {
			delete(a.sessions, t)
		}
	}
	for len(a.sessions) >= maxSessions { // drop the one closest to expiry
		var oldest string
		for t, e := range a.sessions {
			if oldest == "" || e.Before(a.sessions[oldest]) {
				oldest = t
			}
		}
		delete(a.sessions, oldest)
	}
	a.sessions[token] = exp
	return token, exp, nil
}

// limited reports whether the client has used up its failed logins.
func (a *auth) limited(client string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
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
	return len(keep) >= loginFailLimit
}

func (a *auth) failed(client string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.fails) > 4096 { // bound memory under a spray of addresses
		a.fails = map[string][]time.Time{}
	}
	a.fails[client] = append(a.fails[client], a.now())
}

// middleware guards /api/*, except the endpoints the login page needs.
func (a *auth) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		open := r.URL.Path == "/api/session" || r.URL.Path == "/api/login" || r.URL.Path == "/api/logout" ||
			r.URL.Path == "/api/setup"
		if !strings.HasPrefix(r.URL.Path, "/api/") || open {
			next.ServeHTTP(w, r)
			return
		}
		u := a.user(r)
		if u == "" {
			writeError(w, http.StatusUnauthorized, "not logged in")
			return
		}
		if a.cfg.Mode == AuthProxy {
			a.noteProxyUser(r, u)
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey, u)))
	})
}

type sessionInfo struct {
	Mode          string `json:"mode"`
	Authenticated bool   `json:"authenticated"`
	User          string `json:"user,omitempty"`
	Demo          bool   `json:"demo,omitempty"` // serve --demo: the built-in fake lab (M9)
	// Setup: no admin account yet; the UI shows "create your account" (0027).
	Setup bool `json:"setup,omitempty"`
	// Account: where the password lives: "app" (can be changed in the UI) or
	// "config" (admin_password_hash). Password mode only, once logged in.
	Account string `json:"account,omitempty"`
}

func (a *auth) info(r *http.Request) sessionInfo {
	u := a.user(r)
	out := sessionInfo{Mode: a.cfg.Mode, Authenticated: u != "", User: u, Demo: a.cfg.Demo}
	if a.cfg.Mode == AuthPassword {
		if u == "" {
			out.Setup = a.setupNeeded(r.Context())
		} else if _, fromConfig, ok := a.account(r.Context()); ok {
			out.Account = "app"
			if fromConfig {
				out.Account = "config"
			}
		}
	}
	return out
}

func (a *auth) handleSession(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.info(r))
}

// setCookie starts a session for this browser.
func (a *auth) setCookie(w http.ResponseWriter, r *http.Request) error {
	token, exp, err := a.newSession()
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

// handleSetup is POST /api/setup {username, password}: create the admin
// account on first run (decision 0027). Only while none exists; it logs the
// browser in.
func (a *auth) handleSetup(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Mode != AuthPassword || a.cfg.Accounts == nil {
		writeError(w, http.StatusBadRequest, "account setup is not available (server.auth is "+a.cfg.Mode+")")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Confirm  string `json:"confirm"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `body must be JSON: {"username": "…", "password": "…"}`)
		return
	}
	body.Username = strings.TrimSpace(body.Username)
	if !reUsername.MatchString(body.Username) {
		writeError(w, http.StatusBadRequest, "username: letters, digits and . _ @ - (up to 64), starting with a letter or digit")
		return
	}
	if msg := checkNewPassword(body.Password, body.Confirm); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	a.acctMu.Lock()
	defer a.acctMu.Unlock()
	if len(a.cfg.PasswordHash) > 0 || a.acct != nil {
		writeError(w, http.StatusConflict, "an admin account already exists: log in")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not hash the password")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	acct := store.Account{Username: body.Username, PasswordHash: string(hash)}
	switch err := a.cfg.Accounts.CreateAccount(ctx, acct); {
	case errors.Is(err, store.ErrExists):
		writeError(w, http.StatusConflict, "an admin account already exists: log in")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "could not save the account")
		return
	}
	a.acct = &acct
	a.record(model.LogEntry{Category: model.LogLogin, Action: "account_created", Actor: acct.Username,
		Remote: a.clientAddr(r), Message: "Admin account created", Attrs: userAgent(r), Severity: model.SevInfo,
		Outcome: model.OutcomeSuccess})
	if err := a.setCookie(w, r); err != nil {
		writeError(w, http.StatusInternalServerError, "could not create a session")
		return
	}
	writeJSON(w, http.StatusOK, sessionInfo{Mode: a.cfg.Mode, Authenticated: true, User: acct.Username, Account: "app"})
}

// handlePassword is POST /api/account/password {current, password, username?}:
// change the in-app account. Other sessions are logged out.
func (a *auth) handlePassword(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Mode != AuthPassword {
		writeError(w, http.StatusBadRequest, "password login is not enabled")
		return
	}
	acct, fromConfig, ok := a.account(r.Context())
	if !ok {
		writeError(w, http.StatusConflict, "no account yet")
		return
	}
	if fromConfig {
		writeError(w, http.StatusConflict, "the password is set in the config (server.admin_password_hash): change it there")
		return
	}
	var body struct {
		Current  string `json:"current"`
		Password string `json:"password"`
		Confirm  string `json:"confirm"`
		Username string `json:"username"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `body must be JSON: {"current": "…", "password": "…"}`)
		return
	}
	client := "?"
	if ip, ok := remoteIP(r); ok {
		client = ip.String()
	}
	if a.limited(client) {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "too many failed attempts; wait a minute")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(acct.PasswordHash), []byte(body.Current)) != nil {
		a.failed(client)
		writeError(w, http.StatusForbidden, "the current password is wrong")
		return
	}
	next := acct
	if u := strings.TrimSpace(body.Username); u != "" {
		if !reUsername.MatchString(u) {
			writeError(w, http.StatusBadRequest, "username: letters, digits and . _ @ - (up to 64)")
			return
		}
		next.Username = u
	}
	if body.Password != "" {
		if msg := checkNewPassword(body.Password, body.Confirm); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not hash the password")
			return
		}
		next.PasswordHash = string(hash)
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	if err := a.cfg.Accounts.UpdateAccount(ctx, next); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save the account")
		return
	}
	a.acctMu.Lock()
	a.acct = &next
	a.acctMu.Unlock()
	if body.Password != "" { // log out every other browser
		keep := ""
		if c, err := r.Cookie(sessionCookie); err == nil {
			keep = c.Value
		}
		a.mu.Lock()
		for t := range a.sessions {
			if t != keep {
				delete(a.sessions, t)
			}
		}
		a.mu.Unlock()
	}
	a.record(model.LogEntry{Category: model.LogLogin, Action: "account_changed", Actor: next.Username,
		Remote: a.clientAddr(r), Message: "Admin account changed", Attrs: userAgent(r), Severity: model.SevInfo,
		Outcome: model.OutcomeSuccess})
	writeJSON(w, http.StatusOK, a.info(r))
}

func (a *auth) handleLogin(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Mode != AuthPassword {
		writeError(w, http.StatusBadRequest, "password login is not enabled (server.auth is "+a.cfg.Mode+")")
		return
	}
	client := "?"
	if ip, ok := remoteIP(r); ok {
		client = ip.String()
	}
	if a.limited(client) {
		a.signIn(r, "login_blocked", "Sign-in refused: too many failed attempts in a minute", false)
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "too many failed logins; wait a minute")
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
	// The config's account is "admin"; an empty username is accepted for it
	// (older clients send only the password).
	user := strings.TrimSpace(body.Username)
	userOK := strings.EqualFold(user, acct.Username) || (fromConfig && user == "")
	if !ok || bcrypt.CompareHashAndPassword([]byte(acct.PasswordHash), []byte(body.Password)) != nil || !userOK {
		a.failed(client)
		a.signIn(r, "login_failed", "Sign-in failed: wrong username or password", false)
		writeError(w, http.StatusUnauthorized, "wrong username or password")
		return
	}
	if err := a.setCookie(w, r); err != nil {
		writeError(w, http.StatusInternalServerError, "could not create a session")
		return
	}
	a.signIn(r, "login", "Signed in", true)
	out := sessionInfo{Mode: a.cfg.Mode, Authenticated: true, User: acct.Username, Account: "app"}
	if fromConfig {
		out.Account = "config"
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *auth) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		a.mu.Lock()
		_, had := a.sessions[c.Value]
		delete(a.sessions, c.Value)
		a.mu.Unlock()
		if had {
			a.signIn(r, "logout", "Signed out", true)
		}
	}
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- clears the cookie; flags as on login
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: a.cfg.SecureCookie || r.TLS != nil,
	})
	writeJSON(w, http.StatusOK, sessionInfo{Mode: a.cfg.Mode})
}
