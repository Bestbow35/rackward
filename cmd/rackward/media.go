package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/configs"
	"github.com/Bestbow35/rackward/internal/media"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/sources"
	"github.com/Bestbow35/rackward/internal/store"
)

// newCatalog builds the media app catalog: config.yaml apps + apps added in
// the UI, whose keys are encrypted with the secret key (decision 0014).
func newCatalog(cfg *config.Config, st *store.Store, log *slog.Logger) (*media.Catalog, error) {
	box, err := loadBox(cfg)
	if err != nil {
		return nil, err
	}
	return &media.Catalog{Config: cfg.Media.Apps, Store: st, Box: box, Timeout: cfg.Media.Timeout, Log: log}, nil
}

// loadBox loads the secret key for credentials saved in the app (0014, 0015):
// RACKWARD_SECRET_KEY, or secret.key next to the database (made on first use).
func loadBox(cfg *config.Config) (*secret.Box, error) {
	return secret.Load(filepath.Join(filepath.Dir(cfg.Storage.Path), "secret.key"), os.Getenv(secret.EnvKey))
}

// newSources builds the collector catalog: config.yaml sources + sources
// added in the UI (decision 0015).
func newSources(cfg *config.Config, st *store.Store, log *slog.Logger) (*sources.Catalog, error) {
	box, err := loadBox(cfg)
	if err != nil {
		return nil, err
	}
	return &sources.Catalog{Config: cfg, Store: st, Box: box, Timeout: cfg.Schedule.CollectorTimeout, Log: log}, nil
}

// mediaCmd reads every media app once (or replays a recording) and prints
// what was read, as JSON. -record saves the (already pruned, unscrubbed)
// responses; keep them under testdata/media/raw/ (gitignored).
func mediaCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("media", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", defaultConfigPath(), "config file (env RACKWARD_CONFIG)")
	record := fs.String("record", "", "also save the responses under this directory (unscrubbed: keep it out of git)")
	replay := fs.String("replay", "", "parse a recording instead of contacting the apps")
	pipeline := fs.Bool("pipeline", false, "print the pipeline (stages, edges, requests) instead of what was read")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var raw collector.Raw
	var err error
	if *replay != "" {
		if raw, err = collector.ReadRaw(*replay); err != nil {
			fmt.Fprintf(stderr, "rackward media: %v\n", err)
			return 1
		}
	} else {
		cfg, log, ok := loadConfig(*configPath, stderr)
		if !ok {
			return 1
		}
		st, err := store.Open(ctx, cfg.Storage.Path, log)
		if err != nil {
			fmt.Fprintf(stderr, "rackward media: %v\n", err)
			return 1
		}
		defer func() { _ = st.Close() }()
		cat, err := newCatalog(cfg, st, log)
		if err != nil {
			fmt.Fprintf(stderr, "rackward media: %v\n", err)
			return 1
		}
		srcs, err := cat.Sources(ctx)
		if err != nil || len(srcs) == 0 {
			fmt.Fprintf(stderr, "rackward media: no media apps (config media.apps or the Media page) %v\n", errOrEmpty(err))
			return 1
		}
		f, err := media.NewFetcher(srcs, cfg.Media.Timeout, cfg.Media.Requests, log)
		if err != nil {
			fmt.Fprintf(stderr, "rackward media: %v\n", err)
			return 1
		}
		start := time.Now()
		if raw, err = f.Fetch(ctx); err != nil {
			fmt.Fprintf(stderr, "rackward media: %v\n", err)
			return 1
		}
		log.Info("read media apps", "files", len(raw), "took", time.Since(start).Round(time.Millisecond))
		if *record != "" {
			if err := collector.WriteRaw(*record, raw); err != nil {
				fmt.Fprintf(stderr, "rackward media: record: %v\n", err)
				return 1
			}
		}
	}
	snap, err := media.Parse(raw)
	if err != nil {
		fmt.Fprintf(stderr, "rackward media: %v\n", err)
		return 1
	}
	if *pipeline {
		next, _ := media.Build(snap, nil, media.Inventory{}, media.Options{Stuck: stuckFrom(config.MediaDefaults())})
		return printJSON(stdout, stderr, next)
	}
	return printJSON(stdout, stderr, snap)
}

func thresholds(cfg *config.Config) media.Thresholds { return stuckFrom(cfg.Media) }

func stuckFrom(m config.Media) media.Thresholds {
	s := m.StuckAfter
	t := media.ThresholdsFrom(s.Sending, s.Searching, s.Downloading, s.Importing, s.Processing, s.Adding)
	t[media.Blocked] = s.Blocked
	return t
}

// newMediaLoop builds the media loop. It always runs: apps added in the UI
// are read from the next round on.
func newMediaLoop(cfg *config.Config, cat *media.Catalog, st media.Store, log *slog.Logger) *media.Loop {
	return &media.Loop{Sources: cat.Sources, Timeout: cfg.Media.Timeout, Requests: cfg.Media.Requests, Store: st,
		Interval: cfg.Media.Interval, Log: log, Options: media.Options{Stuck: thresholds(cfg)}}
}

func errOrEmpty(err error) string {
	if err == nil {
		return ""
	}
	return "(" + err.Error() + ")"
}

// useMaskKey fingerprints masked config secrets with a key derived from the
// secret key (M20, decision 0035), so a changed secret shows as a changed
// line in a config's history without being readable. serve and cycle both
// set it: a cycle without it would mask differently and show every secret
// as changed.
func useMaskKey(cfg *config.Config) error {
	box, err := loadBox(cfg)
	if err != nil {
		return err
	}
	configs.SetMaskKey(box.Derive("rackward config mask v1"))
	return nil
}
