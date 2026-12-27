// Package oidctest is a made-up sign-in app for tests (decision 0146): an
// OpenID Connect provider that lets in whoever it is told to, and can be made
// to answer wrongly.
package oidctest

import (
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"maps"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// Ways to sign the ID token other than right.
const (
	SignNone   = "none"   // alg none, no signature
	SignSecret = "HS256"  // with the client secret
	SignOther  = "stolen" // RS256 with a key the app doesn't publish
)

// App is the made-up sign-in app. Set the fields before a sign-in, never
// during one. It serves under any path: Issuer says where.
type App struct {
	Issuer       string
	ClientID     string
	ClientSecret string // "" = a public client

	Token  map[string]any       // claims of who signs in, in the ID token
	Info   map[string]any       // … and from UserInfo; nil = there is no UserInfo endpoint
	Break  func(map[string]any) // changes the finished ID token
	Sign   string               // how it's signed, "" = right
	Refuse string               // the error the app sends back instead of a code
	Meta   map[string]any       // on top of what the app says about itself

	mu    sync.Mutex
	key   *rsa.PrivateKey
	codes map[string]url.Values
	n     int
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func newKey() *rsa.PrivateKey {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return k
}

func answer(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.key == nil {
		a.key, a.codes = newKey(), map[string]url.Values{}
	}
	iss, _ := url.Parse(a.Issuer)
	at := iss.Scheme + "://" + iss.Host + "/oidc/"
	switch r.URL.Path {
	case trimSlash(iss.Path) + "/.well-known/openid-configuration":
		meta := map[string]any{"issuer": a.Issuer, "authorization_endpoint": at + "authorize", "token_endpoint": at + "token",
			"jwks_uri": at + "keys", "scopes_supported": []string{"openid", "profile", "email", "groups"},
			"code_challenge_methods_supported": []string{"S256"}, "id_token_signing_alg_values_supported": []string{"RS256"}}
		if a.Info != nil {
			meta["userinfo_endpoint"] = at + "userinfo"
		}
		maps.Copy(meta, a.Meta)
		answer(w, meta)
	case "/oidc/keys":
		pub := a.key.PublicKey
		answer(w, map[string]any{"keys": []any{map[string]any{"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
			"n": b64(pub.N.Bytes()), "e": b64(big.NewInt(int64(pub.E)).Bytes())}}})
	case "/oidc/authorize":
		a.authorize(w, r)
	case "/oidc/token":
		a.token(w, r)
	case "/oidc/userinfo":
		if r.Header.Get("Authorization") != "Bearer access" {
			http.Error(w, "who are you?", http.StatusUnauthorized)
			return
		}
		answer(w, a.Info)
	default:
		http.NotFound(w, r)
	}
}

func trimSlash(s string) string {
	for s != "" && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

// authorize is the page people sign in on; this one lets everybody through.
func (a *App) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || q.Get("client_id") != a.ClientID || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	out := url.Values{"state": {q.Get("state")}}
	if a.Refuse != "" {
		out.Set("error", a.Refuse)
		out.Set("error_description", "<b>no entry</b>")
	} else {
		a.n++
		code := "code-" + strconv.Itoa(a.n)
		a.codes[code] = q
		out.Set("code", code)
	}
	back.RawQuery = out.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound) // #nosec G710 -- a sign-in app sends people back to its client, and this one is only for tests
}

func (a *App) token(w http.ResponseWriter, r *http.Request) {
	fail := func(why string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant", "error_description": why})
	}
	id, secret, basic := r.BasicAuth()
	if !basic {
		id, secret = r.PostFormValue("client_id"), r.PostFormValue("client_secret")
	}
	if id != a.ClientID || secret != a.ClientSecret {
		fail("wrong client")
		return
	}
	code := r.PostFormValue("code")
	q, ok := a.codes[code]
	delete(a.codes, code)
	sum := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
	if !ok || b64(sum[:]) != q.Get("code_challenge") || r.PostFormValue("redirect_uri") != q.Get("redirect_uri") {
		fail("wrong code")
		return
	}
	now := time.Now()
	claims := map[string]any{"iss": a.Issuer, "aud": a.ClientID, "nonce": q.Get("nonce"), "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix()}
	maps.Copy(claims, a.Token)
	if a.Break != nil {
		a.Break(claims)
	}
	answer(w, map[string]any{"access_token": "access", "token_type": "Bearer", "expires_in": 300, "id_token": a.sign(claims)})
}

func (a *App) sign(claims map[string]any) string {
	head := map[string]any{"alg": "RS256", "kid": "k1", "typ": "JWT"}
	if a.Sign == SignNone || a.Sign == SignSecret {
		head = map[string]any{"alg": a.Sign, "typ": "JWT"}
	}
	h, _ := json.Marshal(head)
	c, _ := json.Marshal(claims)
	text := b64(h) + "." + b64(c)
	sum := sha256.Sum256([]byte(text))
	var sig []byte
	switch a.Sign {
	case SignNone:
	case SignSecret:
		m := hmac.New(sha256.New, []byte(a.ClientSecret))
		m.Write([]byte(text))
		sig = m.Sum(nil)
	default:
		key := a.key
		if a.Sign == SignOther {
			key = newKey()
		}
		var err error
		if sig, err = rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:]); err != nil {
			panic(err)
		}
	}
	return text + "." + b64(sig)
}
