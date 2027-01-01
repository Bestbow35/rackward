package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// API tokens (M27, decision 0055, rules in decision 0050). A token lets a
// dashboard, Prometheus, Home Assistant or an AI client read Rackward without
// a browser session. Tokens read and never write: a request made with one is
// refused on anything but GET, on every route that isn't on its scope's list,
// and on everything that holds a secret, an account, a session or an action.
// The list is an allow-list (tokenRoutes): a new route is closed to tokens
// until someone adds it here, and TestTokensNeverWrite walks every route.

// TokenStore keeps the tokens (the store).
type TokenStore interface {
	CreateToken(ctx context.Context, t store.APIToken, hash string) (int64, error)
	Tokens(ctx context.Context) ([]store.APIToken, error)
	TokenByHash(ctx context.Context, hash string) (store.APIToken, error)
	RevokeToken(ctx context.Context, id int64, at time.Time) error
	TouchToken(ctx context.Context, id int64, at time.Time, from string) error
}

// Token scopes. Only the ones in tokenScopes can be given out.
const (
	ScopeRead    = "read"
	ScopeMetrics = "metrics"
	ScopeMCP     = "mcp"
)

// TokenScope describes a scope for the token page.
type TokenScope struct {
	Name  string   `json:"name"`
	Label string   `json:"label"`
	About string   `json:"about"`
	Reads []string `json:"reads"` // the routes it may GET
}

// tokenScopes are the scopes that exist now, in the order the page shows them.
var tokenScopes = []TokenScope{
	{Name: ScopeRead, Label: "Read", About: "The same lab data the pages show, as JSON: devices, the map, services and their " +
		"uptime, alerts, health, domains, networks, exposure, backups, power, updates, racks and assets. Never notes, what is " +
		"written about an IP address besides its name, config backups, logs, sources, alert targets, accounts or settings, and never a change of any kind."},
	{Name: ScopeMetrics, Label: "Metrics", About: "The lab as Prometheus metrics at /metrics: whether each device, service and link is up, " +
		"UPS and power readings, disk and pool health, backup age, certificate expiry and how Rackward itself is running. Nothing else."},
	{Name: ScopeMCP, Label: "MCP (AI assistants)", About: "An AI assistant asks about the lab through Rackward's MCP server at /mcp: " +
		"devices, cables, what changed, what goes down with what, alerts, addresses, exposure, backups, updates, certificates, " +
		"notes and the recovery plan. Its tools only read. What the assistant reads goes to its AI provider."},
}

// tokenRoutes is every route a token may GET, and the scope that opens it.
// Anything not here answers a token with 403. Left out on purpose: sessions,
// accounts and tokens; sources, media apps and alert targets (credentials);
// notes, attachments, the DR document and config backups (they hold what
// people typed, and device configs hold secrets); logs; share links; actions;
// settings; the live stream; and the pages that fetch from the internet.
var tokenRoutes = map[string]string{
	"GET /api/summary":               ScopeRead,
	"GET /api/topology":              ScopeRead,
	"GET /api/devices":               ScopeRead,
	"GET /api/devices.csv":           ScopeRead,
	"GET /api/devices.md":            ScopeRead,
	"GET /api/devices/{id}":          ScopeRead,
	"GET /api/devices/{id}/versions": ScopeRead,
	"GET /api/events":                ScopeRead,
	"GET /api/collectors":            ScopeRead,
	"GET /api/services":              ScopeRead,
	"GET /api/services/{id}":         ScopeRead,
	"GET /api/alerts":                ScopeRead,
	"GET /api/alerts/{id}":           ScopeRead,
	"GET /api/health":                ScopeRead,
	"GET /api/routes":                ScopeRead,
	"GET /api/routers":               ScopeRead,
	"GET /api/private-nets":          ScopeRead,
	"GET /api/ipam":                  ScopeRead,
	"GET /api/exposure":              ScopeRead,
	"GET /api/backups":               ScopeRead,
	"GET /api/power":                 ScopeRead,
	"GET /api/updates":               ScopeRead,
	"GET /api/dns":                   ScopeRead,
	"GET /api/racks":                 ScopeRead,
	"GET /api/cluster-graph":         ScopeRead,
	"GET /api/bmcs":                  ScopeRead,
	"GET /api/floors":                ScopeRead,
	"GET /api/assets":                ScopeRead,
	"GET /api/impact":                ScopeRead,
	"GET /api/media":                 ScopeRead,
	"GET /api/home":                  ScopeRead,
	"GET /metrics":                   ScopeMetrics,
}

func scopeKnown(name string) bool {
	return slices.ContainsFunc(tokenScopes, func(s TokenScope) bool { return s.Name == name })
}

// Token secrets: "rwt_" and 32 random bytes. Only the SHA-256 is stored.
const (
	tokenPrefix    = "rwt_"
	maxTokenLen    = 128 // anything longer is not a token; not looked up
	maxLiveTokens  = 50
	maxTokenName   = 64
	tokenTouchSpan = time.Minute
)

func newTokenSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return tokenPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

// bearer returns the token in an Authorization header, and whether the header
// is a Bearer one at all (others, like a proxy's Basic login, are not ours).
func bearer(r *http.Request) (secret string, ok bool) {
	h := r.Header.Get("Authorization")
	scheme, rest, found := strings.Cut(h, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// tokenInURL: a token must never be in a URL (it ends up in logs and history).
func tokenInURL(r *http.Request) bool {
	for _, vs := range r.URL.Query() {
		for _, v := range vs {
			if strings.HasPrefix(strings.TrimSpace(v), tokenPrefix) {
				return true
			}
		}
	}
	return false
}

// tokenRequest handles a request that carries a Bearer token. It always
// ends the request: a bad token is never quietly turned into a cookie login.
func (a *auth) tokenRequest(w http.ResponseWriter, r *http.Request, secret string, next http.Handler) {
	// Bad tokens are counted apart from bad passwords: a dashboard with a
	// stale token must not lock its owner out of the login page.
	limitKey := "token|" + a.clientKey(r)
	if a.limited(limitKey) {
		if a.firstBlock(limitKey) {
			a.record(model.LogEntry{Category: model.LogLogin, Action: "token_blocked", Remote: a.clientAddr(r),
				Severity: model.SevWarning, Outcome: model.OutcomeFailure, Message: "API token refused: too many bad tokens in a minute",
				Attrs: userAgent(r)})
		}
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "too many bad tokens; wait a minute")
		return
	}
	tok, ok := a.findToken(r.Context(), secret)
	if !ok {
		a.failed(limitKey)
		a.record(model.LogEntry{Category: model.LogLogin, Action: "token_failed", Remote: a.clientAddr(r),
			Severity: model.SevWarning, Outcome: model.OutcomeFailure, Message: "API token refused: unknown, revoked or expired",
			Attrs: userAgent(r)})
		w.Header().Set("WWW-Authenticate", `Bearer realm="rackward"`)
		writeError(w, http.StatusUnauthorized, "invalid, revoked or expired token")
		return
	}
	if r.URL.Path == "/mcp" {
		// The MCP server (M31) is the one route a token POSTs to: its tools
		// only read (internal/mcp, mcpRoutes). Its own scope, nothing else's.
		if !slices.Contains(tok.Scopes, ScopeMCP) {
			writeError(w, http.StatusForbidden, "this token has no mcp scope")
			return
		}
		if tok.UserID != 0 && tok.UserRole != store.RoleAdmin {
			writeError(w, http.StatusForbidden, noViewerMCP)
			return
		}
		a.touchToken(r, tok)
		next.ServeHTTP(w, r.WithContext(forProgram(context.WithValue(r.Context(), sessionKey, "token:"+tok.Name))))
		return
	}
	if r.Method != http.MethodGet {
		a.record(model.LogEntry{Category: model.LogLogin, Action: "token_refused", Actor: "token:" + tok.Name,
			Remote: a.clientAddr(r), Severity: model.SevWarning, Outcome: model.OutcomeFailure,
			Message: "API token " + strconv.Quote(tok.Name) + " tried " + r.Method + " " + r.URL.Path + ": tokens only read",
			Attrs:   userAgent(r)})
		writeError(w, http.StatusForbidden, "tokens only read: this request would change something")
		return
	}
	if scope, listed := tokenRoutes[a.route(r)]; !listed || !slices.Contains(tok.Scopes, scope) {
		writeError(w, http.StatusForbidden, "this token can't read that")
		return
	}
	a.touchToken(r, tok)
	ctx := forProgram(context.WithValue(r.Context(), sessionKey, "token:"+tok.Name))
	next.ServeHTTP(w, r.WithContext(ctx))
}

// noViewerMCP: AI assistants also read notes and the recovery plan, which a
// view-only user can't open (decision 0145).
const noViewerMCP = "a view-only user's token can't be used for AI assistants: they also read notes and the recovery plan"

// findToken looks a secret up. A token that was revoked or has expired, or
// whose user is switched off, is the same as one that never existed.
func (a *auth) findToken(ctx context.Context, secret string) (store.APIToken, bool) {
	if a.cfg.Tokens == nil || !strings.HasPrefix(secret, tokenPrefix) || len(secret) > maxTokenLen {
		return store.APIToken{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	tok, err := a.cfg.Tokens.TokenByHash(ctx, hashToken(secret))
	if err != nil || !tok.Live(a.now()) || tok.UserOff {
		return store.APIToken{}, false
	}
	return tok, true
}

// touchToken records a use at most once a minute per token.
func (a *auth) touchToken(r *http.Request, tok store.APIToken) {
	now := a.now()
	a.mu.Lock()
	if a.touched == nil || len(a.touched) > 1024 {
		a.touched = map[int64]time.Time{}
	}
	last, seen := a.touched[tok.ID]
	skip := seen && now.Sub(last) < tokenTouchSpan
	if !skip {
		a.touched[tok.ID] = now
	}
	a.mu.Unlock()
	if skip {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), dbTimeout)
	defer cancel()
	_ = a.cfg.Tokens.TouchToken(ctx, tok.ID, now.UTC(), a.clientAddr(r))
}

// --- the token page's endpoints (a person's login only: a token can't reach them) ---

// TokenDTO is a token as the page lists it. The secret is never here.
type TokenDTO struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	Hint     string     `json:"hint"` // the last characters of the secret
	Scopes   []string   `json:"scopes"`
	Status   string     `json:"status"`  // active | off (its user is) | expired | revoked
	UserID   int64      `json:"user_id"` // whose it is; 0 = the admin (decision 0145)
	User     string     `json:"user,omitempty"`
	Created  time.Time  `json:"created_at"`
	By       string     `json:"created_by,omitempty"`
	Expires  *time.Time `json:"expires_at"`
	LastUsed *time.Time `json:"last_used_at"`
	LastFrom string     `json:"last_used_from,omitempty"`
	Revoked  *time.Time `json:"revoked_at"`
}

func tokenDTO(t store.APIToken, now time.Time) TokenDTO {
	d := TokenDTO{ID: t.ID, Name: t.Name, Hint: t.Hint, Scopes: t.Scopes, Status: "active", Created: t.Created, By: t.By,
		Expires: t.Expires, LastUsed: t.LastUsed, LastFrom: t.LastFrom, Revoked: t.Revoked, UserID: t.UserID, User: t.User}
	switch {
	case t.Revoked != nil:
		d.Status = "revoked"
	case !t.Live(now):
		d.Status = "expired"
	case t.UserOff:
		d.Status = "off"
	}
	return d
}

// TokenList is GET /api/tokens.
type TokenList struct {
	// Enabled: tokens can be made and used. False with server.auth: none,
	// where nothing is asked for in the first place.
	Enabled bool         `json:"enabled"`
	Mode    string       `json:"mode"`
	Max     int          `json:"max"`
	Scopes  []TokenScope `json:"scopes"`
	Tokens  []TokenDTO   `json:"tokens"`
}

func (s *server) tokensEnabled() bool {
	return s.auth.cfg.Tokens != nil && (s.auth.cfg.Mode == AuthPassword || s.auth.cfg.Mode == AuthProxy)
}

// scopeList is the scopes with the routes each one opens.
func scopeList() []TokenScope {
	out := make([]TokenScope, len(tokenScopes))
	for i, sc := range tokenScopes {
		if sc.Name == ScopeMCP {
			sc.Reads = []string{"POST /mcp"}
			out[i] = sc
			continue
		}
		sc.Reads = []string{}
		for p, scope := range tokenRoutes {
			if scope == sc.Name {
				sc.Reads = append(sc.Reads, strings.TrimPrefix(p, "GET "))
			}
		}
		slices.Sort(sc.Reads)
		out[i] = sc
	}
	return out
}

// GET /api/tokens
func (s *server) tokenList(w http.ResponseWriter, r *http.Request) {
	out := TokenList{Enabled: s.tokensEnabled(), Mode: s.auth.cfg.Mode, Max: maxLiveTokens, Scopes: scopeList(), Tokens: []TokenDTO{}}
	if out.Enabled {
		ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
		defer cancel()
		list, err := s.auth.cfg.Tokens.Tokens(ctx)
		if err != nil {
			s.log.Error("api: tokens", "err", err)
			writeError(w, http.StatusInternalServerError, "could not load the tokens")
			return
		}
		now := time.Now()
		for _, t := range list {
			out.Tokens = append(out.Tokens, tokenDTO(t, now))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type tokenBody struct {
	Name        string   `json:"name"`
	Scopes      []string `json:"scopes"`
	ExpiresDays int      `json:"expires_days"` // 0 = never
	UserID      int64    `json:"user_id"`      // whose it is; 0 = the admin
}

// TokenMade is the answer to POST /api/tokens: the only time the secret is shown.
type TokenMade struct {
	Token string   `json:"token"`
	Item  TokenDTO `json:"item"`
}

// POST /api/tokens
func (s *server) addToken(w http.ResponseWriter, r *http.Request) {
	if !s.tokensEnabled() {
		writeError(w, http.StatusConflict, "tokens need a login: server.auth is "+s.auth.cfg.Mode+", so nothing is asked for")
		return
	}
	var b tokenBody
	if !decodeStrict(w, r, &b) {
		return
	}
	b.Name = strings.TrimSpace(b.Name)
	switch {
	case b.Name == "":
		writeError(w, http.StatusBadRequest, "give the token a name, like the app that will use it")
		return
	case len([]rune(b.Name)) > maxTokenName:
		writeError(w, http.StatusBadRequest, "the name can be at most 64 characters")
		return
	case len(b.Scopes) == 0:
		writeError(w, http.StatusBadRequest, "choose what the token may read")
		return
	}
	for _, sc := range b.Scopes {
		if !scopeKnown(sc) {
			writeError(w, http.StatusBadRequest, "unknown scope "+strconv.Quote(sc))
			return
		}
	}
	switch b.ExpiresDays {
	case 0, 30, 90, 365:
	default:
		writeError(w, http.StatusBadRequest, "expires_days: 0 (never), 30, 90 or 365")
		return
	}
	scopes := slices.Compact(slices.Sorted(slices.Values(b.Scopes)))
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	owner := ""
	if b.UserID != 0 {
		u, ok := s.tokenUser(ctx, w, b.UserID)
		if !ok {
			return
		}
		if u.Role != store.RoleAdmin && slices.Contains(scopes, ScopeMCP) {
			writeError(w, http.StatusBadRequest, noViewerMCP)
			return
		}
		owner = u.Username
	}
	list, err := s.auth.cfg.Tokens.Tokens(ctx)
	if err != nil {
		s.log.Error("api: tokens", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the tokens")
		return
	}
	now := time.Now().UTC()
	live := 0
	for _, t := range list {
		if t.Live(now) {
			live++
			if strings.EqualFold(t.Name, b.Name) {
				writeError(w, http.StatusConflict, "a token called "+strconv.Quote(t.Name)+" already exists")
				return
			}
		}
	}
	if live >= maxLiveTokens {
		writeError(w, http.StatusConflict, "there are already "+strconv.Itoa(maxLiveTokens)+" tokens: revoke one first")
		return
	}
	secret, err := newTokenSecret()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not make a token")
		return
	}
	t := store.APIToken{Name: b.Name, Hint: secret[len(secret)-4:], Scopes: scopes, Created: now, By: requestUser(r), UserID: b.UserID, User: owner}
	if b.ExpiresDays > 0 {
		e := now.AddDate(0, 0, b.ExpiresDays)
		t.Expires = &e
	}
	id, err := s.auth.cfg.Tokens.CreateToken(ctx, t, hashToken(secret))
	if err != nil {
		s.log.Error("api: create token", "err", err)
		writeError(w, http.StatusInternalServerError, "could not save the token")
		return
	}
	t.ID = id
	made := "Made API token " + strconv.Quote(t.Name) + " (" + strings.Join(scopes, ", ") + ")"
	if owner != "" {
		made += " for " + owner
	}
	s.auth.record(model.LogEntry{Category: model.LogConfig, Action: "token_created", Actor: t.By, Remote: s.auth.clientAddr(r),
		Subject: "token:" + strconv.FormatInt(id, 10), Severity: model.SevNotice, Outcome: model.OutcomeSuccess,
		Message: made})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, TokenMade{Token: secret, Item: tokenDTO(t, now)})
}

// DELETE /api/tokens/{id}: revoke. The token stops working on its next request.
func (s *server) revokeToken(w http.ResponseWriter, r *http.Request) {
	if !s.tokensEnabled() {
		writeError(w, http.StatusConflict, "tokens need a login: server.auth is "+s.auth.cfg.Mode)
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	name := ""
	if list, err := s.auth.cfg.Tokens.Tokens(ctx); err == nil {
		for _, t := range list {
			if t.ID == id {
				name = t.Name
			}
		}
	}
	if err := s.auth.cfg.Tokens.RevokeToken(ctx, id, time.Now().UTC()); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such token")
		return
	} else if err != nil {
		s.log.Error("api: revoke token", "err", err)
		writeError(w, http.StatusInternalServerError, "could not revoke the token")
		return
	}
	s.auth.record(model.LogEntry{Category: model.LogConfig, Action: "token_revoked", Actor: requestUser(r), Remote: s.auth.clientAddr(r),
		Subject: "token:" + strconv.FormatInt(id, 10), Severity: model.SevNotice, Outcome: model.OutcomeSuccess,
		Message: "Revoked API token " + strconv.Quote(name)})
	w.WriteHeader(http.StatusNoContent)
}
