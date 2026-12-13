package home

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
)

func TestCandidates(t *testing.T) {
	for in, want := range map[string][]string{
		"10.0.0.20:8123":          {"http://10.0.0.20:8123", "https://10.0.0.20:8123"},
		" 10.0.0.20 ":             {"http://10.0.0.20", "https://10.0.0.20"},
		"10.0.0.21:8443":          {"https://10.0.0.21:8443", "http://10.0.0.21:8443"},
		"nas.lan/ui":              {"http://nas.lan/ui", "https://nas.lan/ui"},
		"https://10.0.0.5:9000/x": {"https://10.0.0.5:9000/x"},
		"http://[fd00::5]:8080":   {"http://[fd00::5]:8080"},
		"":                        nil,
		"ftp://10.0.0.5":          nil,
		"not an address":          nil,
		"user:pass@10.0.0.5":      nil,
		"javascript:alert(1)":     nil,
		"http://":                 nil,
	} {
		if got := Candidates(in); !slices.Equal(got, want) {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// pages answers the addresses it knows and refuses the rest.
type pages map[string]Page

func (p pages) Read(_ context.Context, target string, _ bool) (Page, *Icon, error) {
	if pg, ok := p[target]; ok {
		pg.Header, pg.URL = http.Header{}, target
		return pg, nil, nil
	}
	return Page{}, nil, errors.New("connection refused")
}

func TestGuessAddress(t *testing.T) {
	rd := pages{
		"http://10.0.0.20:8123":  {Status: 200, Title: "Home Assistant"},
		"https://10.0.0.21:8443": {Status: 200, Title: "Corner Shop - Login"},
		"https://10.0.0.22":      {Status: 200},
	}
	for _, c := range []struct {
		in       string
		rd       Reader
		url      string
		name     string
		app      string
		category string
		answered bool
	}{
		{"10.0.0.20:8123", rd, "http://10.0.0.20:8123", "Home Assistant", "home-assistant", CatHome, true},
		{"10.0.0.21:8443", rd, "https://10.0.0.21:8443", "Corner Shop", "", "", true},
		{"10.0.0.22", rd, "https://10.0.0.22", "", "", "", true}, // http refused, https answered
		{"10.0.0.23:81", rd, "http://10.0.0.23:81", "", "", "", false},
		{"homeassistant.lan:8123", rd, "http://homeassistant.lan:8123", "Home Assistant", "home-assistant", CatHome, false},
		{"wiki.lan", nil, "http://wiki.lan", "Wiki", "", "", false}, // pages aren't read
	} {
		g, ok := GuessAddress(context.Background(), c.rd, c.in)
		if !ok || g.URL != c.url || g.Name != c.name || g.App != c.app || g.Category != c.category || g.Answered != c.answered {
			t.Errorf("%q: %+v", c.in, g)
		}
		if !c.answered && c.rd != nil && g.Error == "" {
			t.Errorf("%q: no reason given: %+v", c.in, g)
		}
	}
	if _, ok := GuessAddress(context.Background(), rd, "ftp://10.0.0.5"); ok {
		t.Error("guessed an ftp address")
	}
}
