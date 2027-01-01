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

	gearfiles "github.com/Bestbow35/rackward/gear"
	"github.com/Bestbow35/rackward/internal/api"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/faceplate/catalog"
	"github.com/Bestbow35/rackward/internal/gear"
	"github.com/Bestbow35/rackward/internal/store"
)

// dataDir is where Rackward keeps its files: the database's directory.
func dataDir(cfg *config.Config) string { return filepath.Dir(cfg.Storage.Path) }

// catalogDir holds the overlay written by `rackward catalog update`.
func catalogDir(cfg *config.Config) string { return filepath.Join(dataDir(cfg), "catalog") }

// hintDir is faceplates.dir, or <data>/faceplates when that exists.
func hintDir(cfg *config.Config) string {
	if cfg.Faceplates.Dir != "" {
		return cfg.Faceplates.Dir
	}
	d := filepath.Join(dataDir(cfg), "faceplates")
	if fi, err := os.Stat(d); err == nil && fi.IsDir() { //nolint:gosec // operator-configured data dir
		return d
	}
	return ""
}

func newResolver(cfg *config.Config, st *store.Store, lib *gear.Library, log *slog.Logger) (*faceplate.Resolver, error) {
	o := faceplate.Options{LocalDir: hintDir(cfg), CatalogDir: catalogDir(cfg), Overrides: st, Gear: lib, Log: log}
	if cfg.Faceplates.Online {
		log.Info("faceplates: online lookups on — unknown models are fetched from GitHub / ui.com (names only)",
			"ref", cfg.Faceplates.CatalogRef)
		o.Online = faceplate.NewFetcher(cfg.Faceplates.CatalogRef, st, log)
	}
	return faceplate.New(o)
}

// loadGear reads the gear library, with the user's own and the port catalog's types in it, and tells the store its models' ids.
func loadGear(ctx context.Context, cfg *config.Config, st *store.Store, log *slog.Logger) (*gear.Library, *faceplate.Resolver, error) {
	lib, err := gear.Load(gearfiles.FS)
	if err != nil {
		return nil, nil, fmt.Errorf("gear library: %w", err)
	}
	if err := api.LoadOwnGear(ctx, st, lib); err != nil {
		log.Warn("your own gear could not be read", "err", err)
	}
	fp, err := newResolver(cfg, st, lib, log)
	if err != nil {
		return nil, nil, fmt.Errorf("faceplates: %w", err)
	}
	lib.NetBox = func(slug string) *gear.Gear {
		g, _ := gear.FromCatalog(fp.Catalog.BySlug(slug)) // nil when there is none
		return g
	}
	st.SetGearIDs(func(model string) string {
		for _, id := range []string{model, "nb/" + model} {
			if lib.Get(id) != nil {
				return id
			}
		}
		return ""
	})
	return lib, fp, nil
}

const catalogUsage = `Usage: rackward catalog <command> [flags]

Commands:
  update   Download the latest device-type library into the data dir (needs git),
           as an overlay over the catalog built into this binary
  info     Show which catalog is in use
`

func catalogCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, catalogUsage)
		return 2
	}
	fs := flag.NewFlagSet("catalog "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", defaultConfigPath(), "path to config file (env RACKWARD_CONFIG)")
	ref := fs.String("ref", "", "devicetype-library git ref (default: faceplates.catalog_ref)")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	res, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "rackward: %s: %v\n", *configPath, err)
		return 1
	}
	cfg := res.Config
	switch args[0] {
	case "info":
		cat, err := catalog.Load(catalogDir(cfg))
		if err != nil {
			fmt.Fprintf(stderr, "rackward: catalog: %v\n", err)
			return 1
		}
		emb, _ := catalog.Embedded()
		fmt.Fprintf(stdout, "built-in: %d device types, devicetype-library %s (%s)\n", emb.Len(), emb.Source.Commit, emb.Source.CommitDate)
		if cat != emb {
			fmt.Fprintf(stdout, "overlay:  %s, devicetype-library %s (%s); %d types in use\n", catalogDir(cfg),
				cat.Source.Commit, cat.Source.CommitDate, cat.Len())
		} else {
			fmt.Fprintf(stdout, "overlay:  none (run 'rackward catalog update' to add one in %s)\n", catalogDir(cfg))
		}
		fmt.Fprintf(stdout, "UniFi model codes: %d (catalog version %s)\n", len(cat.UniFi.Models), cat.UniFi.Version)
		if d := hintDir(cfg); d != "" {
			fmt.Fprintf(stdout, "local hint files: %s\n", d)
		}
		return 0
	case "update":
		r := *ref
		if r == "" {
			r = cfg.Faceplates.CatalogRef
		}
		ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
		work, err := os.MkdirTemp("", "rackward-catalog-")
		if err != nil {
			fmt.Fprintf(stderr, "rackward: %v\n", err)
			return 1
		}
		defer func() { _ = os.RemoveAll(work) }()
		fmt.Fprintf(stdout, "Downloading device-type library %q (device-types only, names and port lists)…\n", r)
		src, err := catalog.Generate(ctx, r, catalogDir(cfg), work, "rackward catalog update")
		if err != nil {
			fmt.Fprintf(stderr, "rackward: catalog update: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Saved %d device types (commit %s, %s) to %s.\nRestart 'rackward serve' to use them.\n",
			src.Types, src.Commit, src.CommitDate, catalogDir(cfg))
		return 0
	default:
		fmt.Fprintf(stderr, "rackward: unknown catalog command %q\n\n%s", args[0], catalogUsage)
		return 2
	}
}
