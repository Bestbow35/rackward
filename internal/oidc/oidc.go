// Package oidc signs people in with another app: Pocket ID, authentik,
// Authelia or any other OpenID Connect provider (decision 0146). It talks to
// that app and says who came back. It has no store and opens no session.
//
// The signature, issuer, audience and expiry of an ID token are checked by
// go-oidc; state, nonce and PKCE are made and checked here.
package oidc

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	timeout   = 10 * time.Second // for everything one step asks of the app
	maxAnswer = 1 << 20
	keepFor   = 10 * time.Minute // how long what the app says about itself is kept
	retryAt   = 5 * time.Second  // an app that didn't answer isn't asked again before
	wellKnown = "/.well-known/openid-configuration"
)

// App is the app people sign in with, as Rackward is set up for it.
type App struct {
	Issuer        string
	ClientID      string
	ClientSecret  string // "" = a public client: PKCE alone
	RedirectURL   string
	UsernameClaim string
	GroupsClaim   string
	CACert        string // PEM: the home's own CA, trusted besides the system's
}

// Person is who signed in. Issuer and Subject say who it is; the name can
// change, or be somebody else's tomorrow.
type Person struct {
	Subject string
	Name    string
	Groups  []string
}

// Flow is one sign-in under way: what has to come back with it.
type Flow struct {
	State    string
	nonce    string
	verifier string
}

// Found is what an app says about itself.
type Found struct {
	Issuer string // exactly as the app writes it
	PKCE   bool   // it says it supports S256
	Groups bool   // it says it sends groups: a scope or a claim of that name (authentik has them in the profile)
}

// Problem is an error with a sentence for the admin. The rest is for the log.
type Problem struct {
	Say string
	Err error
}

func (p *Problem) Error() string {
	if p.Err == nil {
		return p.Say
	}
	return p.Say + ": " + p.Err.Error()
}
func (p *Problem) Unwrap() error { return p.Err }

// ErrRefused: the app itself said no (the person cancelled, or may not use Rackward).
var ErrRefused = errors.New("oidc: the app refused the sign-in")

// Client talks to the apps. The zero value is ready to use.
type Client struct {
	Now func() time.Time // nil = time.Now

	mu   sync.Mutex
	key  string // issuer + CA of what is kept
	kept *provider
	err  error
	at   time.Time
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// provider is an app that answered.
type provider struct {
	*gooidc.Provider
	http *http.Client
	meta metadata
}

type metadata struct {
	Issuer      string   `json:"issuer"`
	AuthURL     string   `json:"authorization_endpoint"`
	TokenURL    string   `json:"token_endpoint"`
	JWKSURL     string   `json:"jwks_uri"`
	UserInfoURL string   `json:"userinfo_endpoint"`
	Scopes      []string `json:"scopes_supported"`
	Claims      []string `json:"claims_supported"`
	PKCE        []string `json:"code_challenge_methods_supported"`
	Algs        []string `json:"id_token_signing_alg_values_supported"`
	TokenAuth   []string `json:"token_endpoint_auth_methods_supported"`
	IssInAnswer bool     `json:"authorization_response_iss_parameter_supported"`
}

// CleanIssuer is an address as typed or pasted, without what doesn't belong to
// an issuer: the discovery document's path, spaces.
func CleanIssuer(typed string) (string, error) {
	s := strings.TrimSpace(typed)
	s = strings.TrimSuffix(s, wellKnown)
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", &Problem{Say: "enter the app's address, like https://id.example.com"}
	}
	return s, nil
}

// CheckCA says whether text is one or more CA certificates.
func CheckCA(pem string) error {
	if strings.TrimSpace(pem) == "" {
		return nil
	}
	if !x509.NewCertPool().AppendCertsFromPEM([]byte(pem)) {
		return &Problem{Say: "that isn't a certificate: paste it with its BEGIN CERTIFICATE and END CERTIFICATE lines"}
	}
	return nil
}

// httpClient trusts the system's certificates and the home's own CA. It
// follows no redirect: a sign-in app doesn't need any, and the client's secret
// would go along.
func httpClient(ca string) (*http.Client, error) {
	conf := &tls.Config{MinVersion: tls.VersionTLS12}
	if strings.TrimSpace(ca) != "" {
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM([]byte(ca)) {
			return nil, CheckCA(ca)
		}
		conf.RootCAs = pool
	}
	return &http.Client{
		Timeout:       timeout,
		Transport:     limited{&http.Transport{TLSClientConfig: conf, Proxy: http.ProxyFromEnvironment, TLSHandshakeTimeout: timeout, IdleConnTimeout: time.Minute, ForceAttemptHTTP2: true}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

// limited cuts answers off at maxAnswer: go-oidc reads them whole.
type limited struct{ next http.RoundTripper }

func (l limited) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := l.next.RoundTrip(r)
	if err == nil {
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.LimitReader(resp.Body, maxAnswer), resp.Body}
	}
	return resp, err
}

// discover reads what the app at issuer says about itself.
func discover(ctx context.Context, issuer, ca string) (*provider, error) {
	hc, err := httpClient(ca)
	if err != nil {
		return nil, err
	}
	p, err := gooidc.NewProvider(gooidc.ClientContext(ctx, hc), issuer)
	if err != nil {
		return nil, err
	}
	out := &provider{Provider: p, http: hc}
	if err := p.Claims(&out.meta); err != nil {
		return nil, err
	}
	// Nothing of a sign-in may go over plain http when the app itself has https.
	if len(out.meta.Algs) > 0 && !slices.ContainsFunc(out.meta.Algs, func(alg string) bool { return !strings.HasPrefix(alg, "HS") && alg != "none" }) {
		return nil, &Problem{Say: "it signs with the client secret (HS256), which Rackward doesn't accept: choose a signing key in the app's provider"}
	}
	secure := strings.HasPrefix(issuer, "https://")
	for what, addr := range map[string]string{"authorization_endpoint": out.meta.AuthURL, "token_endpoint": out.meta.TokenURL, "jwks_uri": out.meta.JWKSURL, "userinfo_endpoint": out.meta.UserInfoURL} {
		if addr == "" && what == "userinfo_endpoint" {
			continue
		}
		u, err := url.Parse(addr)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, &Problem{Say: "the app's own description has no usable " + what}
		}
		if secure && u.Scheme != "https" {
			return nil, &Problem{Say: "it has https, but its " + what + " goes over plain http: change that in the app"}
		}
	}
	return out, nil
}

// Check looks whether a sign-in app answers at an address, and how it writes
// that address itself: the two have to match to the letter, and a missing "/"
// at the end is the usual difference.
func (c *Client) Check(ctx context.Context, typed, ca string) (Found, error) {
	issuer, err := CleanIssuer(typed)
	if err != nil {
		return Found{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	p, err := discover(ctx, issuer, ca)
	var other *gooidc.IssuerMismatchError
	if errors.As(err, &other) {
		if !sameAddress(issuer, other.Discovered) {
			return Found{}, &Problem{Say: "the app there calls itself " + short(other.Discovered) + ": enter that address, or correct it in the app"}
		}
		issuer = other.Discovered
		p, err = discover(ctx, issuer, ca)
	}
	if err != nil {
		return Found{}, explain(err)
	}
	return Found{Issuer: issuer, PKCE: slices.Contains(p.meta.PKCE, "S256"), Groups: slices.Contains(p.meta.Scopes, "groups") || slices.Contains(p.meta.Claims, "groups")}, nil
}

// sameAddress: equal but for the case of the host and slashes at the end.
func sameAddress(a, b string) bool {
	norm := func(s string) string {
		u, err := url.Parse(s)
		if err != nil {
			return s
		}
		return strings.ToLower(u.Scheme+"://"+u.Host) + strings.TrimRight(u.EscapedPath(), "/") + "?" + u.RawQuery + "#" + u.Fragment
	}
	return norm(a) == norm(b)
}

func short(s string) string {
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return s
}

// explain turns a failed request into a sentence.
func explain(err error) error {
	var known *Problem
	var unknown x509.UnknownAuthorityError
	var name x509.HostnameError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &known):
		return err
	case errors.As(err, &unknown):
		return &Problem{Say: "its certificate isn't from a known authority: paste your own CA's certificate below", Err: err}
	case errors.As(err, &name):
		return &Problem{Say: "its certificate is for another name", Err: err}
	case errors.As(err, &invalid):
		return &Problem{Say: "its certificate isn't valid (expired?)", Err: err}
	case errors.Is(err, context.DeadlineExceeded):
		return &Problem{Say: "it didn't answer within 10 seconds", Err: err}
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return &Problem{Say: "Rackward can't reach it", Err: err}
	}
	if strings.HasPrefix(err.Error(), "30") { // "301 Moved Permanently: …"
		return &Problem{Say: "it sends Rackward on to another address: enter that one (https instead of http, for example)", Err: err}
	}
	return &Problem{Say: "something answers there, but not a sign-in app (nothing usable at " + wellKnown + ")", Err: err}
}

// app returns the app's description, read again every ten minutes.
func (c *Client) app(ctx context.Context, a App) (*provider, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key, now := a.Issuer+"\n"+a.CACert, c.now()
	if c.key == key {
		if age := now.Sub(c.at); (c.err == nil && age < keepFor) || (c.err != nil && age < retryAt) {
			return c.kept, c.err
		}
	}
	// Kept for everyone, so it doesn't end with this one's request.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	p, err := discover(ctx, a.Issuer, a.CACert)
	if err != nil {
		err = explain(err)
	}
	c.key, c.kept, c.err, c.at = key, p, err, c.now()
	return p, err
}

func (p *provider) config(a App) *oauth2.Config {
	ep := p.Endpoint()
	// Said by the app, not tried out: a second try would find the code used up.
	ep.AuthStyle = oauth2.AuthStyleInHeader
	if a.ClientSecret == "" || (len(p.meta.TokenAuth) > 0 && !slices.Contains(p.meta.TokenAuth, "client_secret_basic")) {
		ep.AuthStyle = oauth2.AuthStyleInParams
	}
	scopes := []string{"openid"}
	for _, s := range []string{"profile", "email", "groups"} {
		if len(p.meta.Scopes) == 0 && s != "groups" || slices.Contains(p.meta.Scopes, s) {
			scopes = append(scopes, s)
		}
	}
	return &oauth2.Config{ClientID: a.ClientID, ClientSecret: a.ClientSecret, Endpoint: ep, RedirectURL: a.RedirectURL, Scopes: scopes}
}

func random() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Start begins a sign-in: the address to send the browser to, and what to keep
// until it comes back.
func (c *Client) Start(ctx context.Context, a App) (string, Flow, error) {
	p, err := c.app(ctx, a)
	if err != nil {
		return "", Flow{}, err
	}
	var f Flow
	for _, s := range []*string{&f.State, &f.nonce, &f.verifier} {
		if *s, err = random(); err != nil {
			return "", Flow{}, err
		}
	}
	return p.config(a).AuthCodeURL(f.State, gooidc.Nonce(f.nonce), oauth2.S256ChallengeOption(f.verifier)), f, nil
}

// Finish says who came back, from the answer in the callback's address. The
// caller has matched the state.
func (c *Client) Finish(ctx context.Context, a App, f Flow, answer url.Values) (Person, error) {
	p, err := c.app(ctx, a)
	if err != nil {
		return Person{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// Who answers names itself (RFC 9207), if it says it does.
	if iss := answer.Get("iss"); (iss != "" || p.meta.IssInAnswer) && iss != a.Issuer {
		return Person{}, fmt.Errorf("oidc: the answer is from %q", short(iss))
	}
	if e := answer.Get("error"); e != "" {
		return Person{}, fmt.Errorf("%w: %q %q", ErrRefused, short(e), short(answer.Get("error_description")))
	}
	code := answer.Get("code")
	if code == "" {
		return Person{}, errors.New("oidc: the answer has no code")
	}
	ctx = gooidc.ClientContext(ctx, p.http)
	tok, err := p.config(a).Exchange(ctx, code, oauth2.VerifierOption(f.verifier))
	if err != nil {
		return Person{}, fmt.Errorf("oidc: exchange the code: %w", err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return Person{}, errors.New("oidc: the app sent no ID token")
	}
	id, err := p.VerifierContext(ctx, &gooidc.Config{ClientID: a.ClientID, Now: c.now}).Verify(ctx, raw)
	if err != nil {
		return Person{}, err
	}
	if f.nonce == "" || subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(f.nonce)) != 1 {
		return Person{}, errors.New("oidc: the ID token belongs to another sign-in (nonce)")
	}
	if id.Subject == "" || len(id.Subject) > 255 {
		return Person{}, errors.New("oidc: the ID token doesn't say who it is (sub)")
	}
	if id.AccessTokenHash != "" {
		if err := id.VerifyAccessToken(tok.AccessToken); err != nil {
			return Person{}, err
		}
	}
	claims := map[string]any{}
	if err := id.Claims(&claims); err != nil {
		return Person{}, err
	}
	if azp, ok := claims["azp"].(string); ok && azp != a.ClientID {
		return Person{}, fmt.Errorf("oidc: the ID token was made for %q", short(azp))
	}
	if p.UserInfoEndpoint() != "" {
		// Authelia sends names and groups only here.
		info, err := p.UserInfo(ctx, oauth2.StaticTokenSource(tok))
		if err != nil {
			return Person{}, fmt.Errorf("oidc: userinfo: %w", err)
		}
		if info.Subject != id.Subject {
			return Person{}, errors.New("oidc: userinfo is about somebody else")
		}
		if err := info.Claims(&claims); err != nil { // on top of the token's
			return Person{}, err
		}
	}
	return Person{Subject: id.Subject, Name: name(claims, a.UsernameClaim), Groups: groups(claims[a.GroupsClaim])}, nil
}

// name is what to call someone: the claim that was chosen, else the next best.
func name(claims map[string]any, claim string) string {
	for _, k := range []string{claim, "preferred_username", "name", "email"} {
		if s, ok := claims[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// groups reads a list of names, or a single one.
func groups(v any) []string {
	switch v := v.(type) {
	case string:
		if v != "" {
			return []string{v}
		}
	case []any:
		var out []string
		for _, x := range v {
			if s, ok := x.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
