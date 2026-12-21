package home

import (
	"context"
	"crypto/x509"
	"errors"
	"net/url"
	"testing"
)

func TestDefaultGateway(t *testing.T) {
	const head = "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n"
	for _, tc := range []struct {
		name, table, want string
	}{
		{"one", head + "eth0\t00000000\t01000A0A\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" +
			"eth0\t00000A0A\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n", "10.10.0.1"},
		{"lowest metric", head + "eth0\t00000000\t01000A0A\t0003\t0\t0\t600\t00000000\t0\t0\t0\n" +
			"wlan0\t00000000\t0100140A\t0003\t0\t0\t100\t00000000\t0\t0\t0\n", "10.20.0.1"},
		{"down or no gateway", head + "eth0\t00000000\t01000A0A\t0002\t0\t0\t0\t00000000\t0\t0\t0\n" +
			"eth0\t00000000\t00000000\t0001\t0\t0\t0\t00000000\t0\t0\t0\n", ""},
		{"not a default route", head + "eth0\t00000A0A\t01000A0A\t0003\t0\t0\t0\t00FFFFFF\t0\t0\t0\n", ""},
		{"empty", "", ""},
	} {
		got, ok := DefaultGateway([]byte(tc.table))
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("%s: %q %v", tc.name, got, ok)
		}
	}
}

// gwPages answers by URL; a URL in certs fails unless read without checking its certificate.
type gwPages struct {
	at    map[string]Page
	certs map[string]bool
	asked []string
}

func (p *gwPages) Read(_ context.Context, target string, insecure bool) (Page, *Icon, error) {
	p.asked = append(p.asked, target)
	if p.certs[target] && !insecure {
		return Page{}, nil, &url.Error{Op: "Get", URL: target, Err: x509.UnknownAuthorityError{}}
	}
	pg, ok := p.at[target]
	if !ok {
		return Page{}, nil, errors.New("connection refused")
	}
	return pg, nil, nil
}

func TestSeeGateway(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		addr string
		rd   *gwPages
		want GatewaySeen
	}{{
		name: "the page says which app",
		addr: "10.0.0.1",
		rd:   &gwPages{at: map[string]Page{"http://10.0.0.1/": {Title: "OpenWrt - LuCI", URL: "http://10.0.0.1/cgi-bin/luci"}}},
		want: GatewaySeen{Address: "10.0.0.1", URL: "http://10.0.0.1/", Title: "OpenWrt - LuCI", App: "openwrt", AppName: "OpenWrt",
			Kind: "openwrt", Sure: true},
	}, {
		name: "http sends it to https with a self-signed certificate",
		addr: "10.0.0.1",
		rd: &gwPages{at: map[string]Page{"http://10.0.0.1/": {Title: "UniFi OS", URL: "https://10.0.0.1/"}},
			certs: map[string]bool{"http://10.0.0.1/": true}},
		want: GatewaySeen{Address: "10.0.0.1", URL: "https://10.0.0.1/", Title: "UniFi OS", App: "unifi", AppName: "UniFi",
			Kind: "unifi", Sure: true, SelfSigned: true},
	}, {
		name: "a page no app is known by",
		addr: "10.0.0.1",
		rd:   &gwPages{at: map[string]Page{"https://10.0.0.1/": {Title: "Router login"}}},
		want: GatewaySeen{Address: "10.0.0.1", URL: "https://10.0.0.1/", Title: "Router login"},
	}, {
		name: "nothing answers",
		addr: "10.0.0.1",
		rd:   &gwPages{},
		want: GatewaySeen{Address: "10.0.0.1", Error: "connection refused"},
	}, {
		name: "not on the local network: not read",
		addr: "203.0.113.1",
		rd:   &gwPages{},
		want: GatewaySeen{Address: "203.0.113.1", Error: "the gateway isn't an address on your own network"},
	}} {
		got := SeeGateway(ctx, tc.rd, tc.addr)
		if got != tc.want {
			t.Errorf("%s:\n got %+v\nwant %+v", tc.name, got, tc.want)
		}
		for _, u := range tc.rd.asked {
			if u != "http://"+tc.addr+"/" && u != "https://"+tc.addr+"/" {
				t.Errorf("%s: read %s", tc.name, u)
			}
		}
	}
}
