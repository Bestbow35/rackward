package oidc

import (
	"context"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/oidc/oidctest"
)

func newApp(t *testing.T) (*oidctest.App, App) {
	t.Helper()
	fake := &oidctest.App{ClientID: "rackward", ClientSecret: "made-up-secret",
		Token: map[string]any{"sub": "u-1", "preferred_username": "kim"}, Info: map[string]any{"sub": "u-1"}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	fake.Issuer = srv.URL
	return fake, App{Issuer: fake.Issuer, ClientID: "rackward", ClientSecret: "made-up-secret",
		RedirectURL: "http://rackward.test/api/oidc/callback", UsernameClaim: "preferred_username", GroupsClaim: "groups"}
}

// trip goes to the app and returns what it sends back.
func trip(t *testing.T, c *Client, a App) (Flow, url.Values) {
	t.Helper()
	to, flow, err := c.Start(context.Background(), a)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := hc.Get(to)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	back, err := resp.Location()
	if err != nil {
		t.Fatalf("the app sent nobody back: %d", resp.StatusCode)
	}
	if back.Query().Get("state") != flow.State {
		t.Fatalf("state %q", back.Query().Get("state"))
	}
	return flow, back.Query()
}

func TestSignIn(t *testing.T) {
	fake, a := newApp(t)
	fake.Token["groups"] = []string{"old"}
	fake.Info["groups"], fake.Info["preferred_username"] = []string{"family", "homelab-admins"}, "kim.new"
	var c Client
	flow, back := trip(t, &c, a)
	p, err := c.Finish(context.Background(), a, flow, back)
	if err != nil || p.Subject != "u-1" || p.Name != "kim.new" || !slices.Equal(p.Groups, []string{"family", "homelab-admins"}) {
		t.Fatalf("person = %+v, %v", p, err)
	}
	if _, err := c.Finish(context.Background(), a, flow, back); err == nil {
		t.Error("a code worked twice")
	}

	fake.Info = nil // an app without UserInfo; nothing kept from before
	c = Client{}
	flow, back = trip(t, &c, a)
	if p, err := c.Finish(context.Background(), a, flow, back); err != nil || p.Name != "kim" {
		t.Errorf("without UserInfo: %+v, %v", p, err)
	}

	a.ClientSecret, fake.ClientSecret = "", "" // a public client: PKCE alone
	flow, back = trip(t, &c, a)
	if _, err := c.Finish(context.Background(), a, flow, back); err != nil {
		t.Errorf("public client: %v", err)
	}
	flow.verifier = "another"
	_, back = trip(t, &c, a)
	if _, err := c.Finish(context.Background(), a, flow, back); err == nil {
		t.Error("a wrong PKCE key was accepted")
	}
}

func TestWrongAnswers(t *testing.T) {
	set := func(k string, v any) func(*oidctest.App) {
		return func(f *oidctest.App) { f.Break = func(c map[string]any) { c[k] = v } }
	}
	for name, spoil := range map[string]func(*oidctest.App){
		"nonce":               set("nonce", "another"),
		"no nonce":            func(f *oidctest.App) { f.Break = func(c map[string]any) { delete(c, "nonce") } },
		"audience":            set("aud", "grafana"),
		"made for another":    set("azp", "grafana"),
		"issuer":              set("iss", "https://elsewhere.example"),
		"expired":             set("exp", time.Now().Add(-time.Minute).Unix()),
		"nobody":              set("sub", ""),
		"at_hash":             set("at_hash", "AAAA"),
		"alg none":            func(f *oidctest.App) { f.Sign = oidctest.SignNone },
		"client secret":       func(f *oidctest.App) { f.Sign = oidctest.SignSecret },
		"another key":         func(f *oidctest.App) { f.Sign = oidctest.SignOther },
		"somebody's userinfo": func(f *oidctest.App) { f.Info["sub"] = "u-2" },
		"wrong secret":        func(f *oidctest.App) { f.ClientSecret = "another" },
	} {
		t.Run(name, func(t *testing.T) {
			fake, a := newApp(t)
			spoil(fake)
			var c Client
			flow, back := trip(t, &c, a)
			if p, err := c.Finish(context.Background(), a, flow, back); err == nil {
				t.Errorf("let in %+v", p)
			}
		})
	}

	fake, a := newApp(t)
	fake.Refuse = "access_denied"
	var c Client
	flow, back := trip(t, &c, a)
	if _, err := c.Finish(context.Background(), a, flow, back); !errors.Is(err, ErrRefused) {
		t.Errorf("refused: %v", err)
	}
	fake.Refuse = ""
	flow, back = trip(t, &c, a)
	back.Set("iss", "https://elsewhere.example")
	if _, err := c.Finish(context.Background(), a, flow, back); err == nil {
		t.Error("an answer naming another issuer was accepted")
	}
}

func TestScopes(t *testing.T) {
	fake, a := newApp(t)
	fake.Meta = map[string]any{"scopes_supported": []string{"openid", "profile", "offline_access"}}
	var c Client
	to, _, err := c.Start(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(to)
	if got := u.Query().Get("scope"); got != "openid profile" {
		t.Errorf("scope = %q", got)
	}
}

func TestCheck(t *testing.T) {
	ctx := context.Background()
	fake, _ := newApp(t)
	base := fake.Issuer
	fake.Issuer = base + "/application/o/rackward/"
	var c Client
	// However it was typed or pasted, it's saved the way the app writes it.
	for _, typed := range []string{fake.Issuer, strings.TrimSuffix(fake.Issuer, "/"), " " + fake.Issuer + ".well-known/openid-configuration "} {
		if f, err := c.Check(ctx, typed, ""); err != nil || f.Issuer != fake.Issuer || !f.PKCE || !f.Groups {
			t.Errorf("%q: %+v, %v", typed, f, err)
		}
	}
	say := func(err error) string {
		var p *Problem
		if !errors.As(err, &p) {
			t.Fatalf("not a sentence: %v", err)
		}
		return p.Say
	}
	for typed, want := range map[string]string{"": "enter the app's address", "id.example.com": "enter the app's address",
		"https://me:secret@id.example.com": "enter the app's address", base + "/nothing": "not a sign-in app"} {
		if _, err := c.Check(ctx, typed, ""); err == nil || !strings.Contains(say(err), want) {
			t.Errorf("%q: %v", typed, err)
		}
	}
	fake.Meta = map[string]any{"issuer": "https://elsewhere.example"}
	if _, err := c.Check(ctx, fake.Issuer, ""); err == nil || !strings.Contains(say(err), "calls itself") {
		t.Errorf("another issuer: %v", err)
	}
	fake.Meta = map[string]any{"id_token_signing_alg_values_supported": []string{"HS256"}}
	if _, err := c.Check(ctx, fake.Issuer, ""); err == nil || !strings.Contains(say(err), "signing key") {
		t.Errorf("HS256 only: %v", err)
	}

	// The home's own CA: refused without its certificate, fine with it.
	tlsApp := &oidctest.App{ClientID: "rackward"}
	srv := httptest.NewTLSServer(tlsApp)
	defer srv.Close()
	tlsApp.Issuer = srv.URL
	if _, err := c.Check(ctx, srv.URL, ""); err == nil || !strings.Contains(say(err), "known authority") {
		t.Errorf("unknown CA: %v", err)
	}
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	if _, err := c.Check(ctx, srv.URL, ca); err != nil {
		t.Errorf("own CA: %v", err)
	}
	if _, err := c.Check(ctx, srv.URL, "nonsense"); err == nil || !strings.Contains(say(err), "isn't a certificate") {
		t.Errorf("a bad certificate: %v", err)
	}
	// An app with https doesn't get to send people, or the secret, over http.
	tlsApp.Meta = map[string]any{"token_endpoint": strings.Replace(srv.URL, "https", "http", 1) + "/oidc/token"}
	if _, err := c.Check(ctx, srv.URL, ca); err == nil || !strings.Contains(say(err), "token_endpoint") {
		t.Errorf("plain http inside https: %v", err)
	}
}

// What the app says about itself is kept, a failure only for a moment.
func TestKept(t *testing.T) {
	fake, a := newApp(t)
	now := time.Now()
	c := Client{Now: func() time.Time { return now }}
	issuer := fake.Issuer
	fake.Issuer = "https://elsewhere.example"
	if _, _, err := c.Start(context.Background(), a); err == nil {
		t.Fatal("another issuer was accepted")
	}
	fake.Issuer = issuer
	if _, _, err := c.Start(context.Background(), a); err == nil {
		t.Error("asked again at once")
	}
	now = now.Add(retryAt)
	if _, _, err := c.Start(context.Background(), a); err != nil {
		t.Errorf("after a moment: %v", err)
	}
	fake.Issuer = "https://elsewhere.example"
	if _, _, err := c.Start(context.Background(), a); err != nil {
		t.Errorf("not kept: %v", err)
	}
	now = now.Add(keepFor)
	if _, _, err := c.Start(context.Background(), a); err == nil {
		t.Error("kept for longer than it should be")
	}
}

// authentik lists groups as a claim only, and sends them with the profile.
func TestCheckGroupsAsAClaim(t *testing.T) {
	fake, _ := newApp(t)
	var c Client
	for claim, want := range map[string]bool{"groups": true, "email": false} {
		fake.Meta = map[string]any{"scopes_supported": []string{"openid", "profile"}, "claims_supported": []string{"sub", claim}}
		if f, err := c.Check(context.Background(), fake.Issuer, ""); err != nil || f.Groups != want {
			t.Errorf("%s: %+v, %v", claim, f, err)
		}
	}
}
