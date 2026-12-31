package main

import (
	"context"
	"errors"
	"log/slog"
	"os"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/sources"
	"github.com/Bestbow35/rackward/internal/store"
)

// newHomeLoop reads web services' pages for the start page (M10, decision 0024).
func newHomeLoop(st *store.Store, log *slog.Logger) *home.Loop {
	return &home.Loop{Store: st, Reader: home.NewHTTPReader(0), Links: homeLinks(st), LinkReader: home.NewLocalReader(0), Log: log}
}

// homeLinks lists the links added by hand on Home, whose pages are read too.
func homeLinks(st *store.Store) func(ctx context.Context) ([]home.LinkRef, error) {
	return func(ctx context.Context) ([]home.LinkRef, error) {
		tiles, err := st.HomeTiles(ctx)
		var out []home.LinkRef
		for _, t := range tiles {
			if t.Manual && t.URL != "" {
				out = append(out, home.LinkRef{Key: t.Key, URL: t.URL})
			}
		}
		return out, err
	}
}

// homeSources lists the enabled sources whose web UI is a start page tile.
func homeSources(srcs *sources.Catalog) func(ctx context.Context) ([]home.SourceRef, error) {
	return func(ctx context.Context) ([]home.SourceRef, error) {
		list, err := srcs.List(ctx)
		var out []home.SourceRef
		for _, s := range list {
			if !s.Enabled {
				continue
			}
			u, _ := s.Fields["url"].(string)
			if u == "" {
				continue
			}
			insecure, _ := s.Fields["insecure"].(bool)
			// Its public page is read without a login, so a remembered certificate only
			// says that it wouldn't verify.
			if pin, _ := s.Fields["cert_sha256"].(string); pin != "" {
				insecure = true
			}
			out = append(out, home.SourceRef{Name: s.Name, Kind: s.Kind, URL: u, Insecure: insecure})
		}
		return out, err
	}
}

// hostGateway is this host's default IPv4 gateway (decision 0107): Linux only,
// which is what releases are built for.
func hostGateway() (string, error) {
	b, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return "", errors.New("this system doesn't say which gateway it uses")
	}
	gw, ok := home.DefaultGateway(b)
	if !ok {
		return "", errors.New("this host has no default gateway")
	}
	return gw, nil
}
