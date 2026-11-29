package main

import (
	"context"
	"log/slog"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/sources"
	"github.com/Bestbow35/rackward/internal/store"
)

// newHomeLoop reads web services' pages for the start page (M10, decision 0024).
func newHomeLoop(cfg *config.Config, st *store.Store, log *slog.Logger) *home.Loop {
	return &home.Loop{Store: st, Reader: home.NewHTTPReader(0), Log: log}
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
			out = append(out, home.SourceRef{Name: s.Name, Kind: s.Kind, URL: u, Insecure: insecure})
		}
		return out, err
	}
}
