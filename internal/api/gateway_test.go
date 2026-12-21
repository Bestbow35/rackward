package api

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/Bestbow35/rackward/internal/home"
)

type gatewayPage struct{ read []string }

func (g *gatewayPage) Read(_ context.Context, target string, _ bool) (home.Page, *home.Icon, error) {
	g.read = append(g.read, target)
	return home.Page{Title: "OPNsense", URL: target}, nil, nil
}

// Decision 0107: a click reads the gateway's page only, and names the source that reads it.
func TestSeeGatewayAPI(t *testing.T) {
	st, _ := labStore(t)
	rd := &gatewayPage{}
	for _, tc := range []struct {
		name string
		set  HomeSetup
		want home.GatewaySeen
	}{
		{"found", HomeSetup{Identify: true, LinkReader: rd, Gateway: func() (string, error) { return "10.0.0.1", nil }},
			home.GatewaySeen{Address: "10.0.0.1", URL: "http://10.0.0.1/", Title: "OPNsense", App: "opnsense", AppName: "OPNsense",
				Kind: "opnsense", Sure: true}},
		{"pages aren't read", HomeSetup{Identify: false, LinkReader: rd, Gateway: func() (string, error) { return "10.0.0.1", nil }},
			home.GatewaySeen{Address: "10.0.0.1", Error: "reading web pages is turned off (services.identify in the config)"}},
		{"no gateway", HomeSetup{Identify: true, LinkReader: rd, Gateway: func() (string, error) { return "", errors.New("this host has no default gateway") }},
			home.GatewaySeen{Error: "this host has no default gateway"}},
	} {
		rd.read = nil
		srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Home: tc.set})
		resp, body := do(t, nil, "POST", srv.URL+"/api/setup/gateway", "")
		if got := decode[home.GatewaySeen](t, body); resp.StatusCode != http.StatusOK || got != tc.want {
			t.Errorf("%s: %d %+v", tc.name, resp.StatusCode, got)
		}
		for _, u := range rd.read {
			if u != "http://10.0.0.1/" && u != "https://10.0.0.1/" {
				t.Errorf("%s: read %s", tc.name, u)
			}
		}
	}
}
