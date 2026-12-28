package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/container"
	"github.com/Bestbow35/rackward/internal/store"
)

// updatesEnv lets the app ask for updates in a container (decision 0168): only its owner can set it. releasesEnv is another
// place to download releases from.
const (
	updatesEnv  = "RACKWARD_CONTAINER_UPDATES"
	releasesEnv = "RACKWARD_CONTAINER_RELEASES"
)

// containerCmd is what the container image starts (decision 0150): `serve`, watched, with the version before it put
// back when an update doesn't start.
func containerCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	verb, args := splitTarget(args)
	fs := flag.NewFlagSet("container", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", defaultConfigPath(), "config file (env RACKWARD_CONFIG)")
	yes := fs.Bool("yes", false, "restore: do it")
	fs.Usage = func() {
		fmt.Fprint(stderr, `Usage: rackward container [retry | image | restore -yes] [flags]

Runs the server in a container. When a new version doesn't start, the version before it
is put back, with the database as it was before the update. With RACKWARD_CONTAINER_UPDATES=true
admins can update Rackward from the app; the release is kept in the data folder.

  retry     Try the version that failed again at the next start of the container
  image     Run the image's own version again at the next start of the container, not the
            release installed from the app
  restore   Put the database back as it was before the last update that changed it, to
            start an older version. Rackward has to be stopped

Flags:
`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	db, listen := containerConfig(*configPath)
	if db == "" {
		fmt.Fprintf(stderr, "rackward container: can't tell where the database is: set %sSTORAGE_PATH\n", config.EnvPrefix)
		return 1
	}
	switch verb {
	case "":
	case "retry":
		v, err := container.Retry(db)
		switch {
		case err != nil:
			fmt.Fprintf(stderr, "rackward container retry: %v\n", err)
			return 1
		case v == "":
			fmt.Fprintln(stdout, "No version has failed.")
		default:
			fmt.Fprintf(stdout, "%s is tried again when the container restarts.\n", v)
		}
		return 0
	case "image":
		v, err := container.UseImage(db)
		switch {
		case err != nil:
			fmt.Fprintf(stderr, "rackward container image: %v\n", err)
			return 1
		case v == "":
			fmt.Fprintln(stdout, "The image's own version runs already.")
		default:
			fmt.Fprintf(stdout, "The image's own version runs in place of %s when the container restarts.\n", v)
		}
		return 0
	case "restore":
		return containerRestore(db, *yes, stdout, stderr)
	default:
		fs.Usage()
		return 2
	}

	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "rackward container: %v\n", err)
		return 1
	}
	allowed, err := strconv.ParseBool(cmp.Or(os.Getenv(updatesEnv), "false"))
	if err != nil {
		fmt.Fprintf(stderr, "rackward container: %s has to be true or false: updating from the app stays off\n", updatesEnv)
	}
	s := container.Supervisor{Updates: allowed, Releases: strings.TrimSuffix(os.Getenv(releasesEnv), "/"),
		Image: exe, Version: version, Knows: store.LatestSchema(), DB: db, Listen: listen, KnownBy: schemaKnownBy,
		Args: []string{"serve", "-config", *configPath}, Check: []string{"check-config", "-config", *configPath},
		Log: slog.New(slog.NewTextHandler(stderr, nil)), Stdout: stdout, Stderr: stderr,
		Ready: envDuration("RACKWARD_CONTAINER_READY"), Settle: envDuration("RACKWARD_CONTAINER_SETTLE")}
	return s.Run(ctx)
}

// containerConfig is where the database is and what the server listens on. A config that can't be read is the server's
// to complain about; the database's place is then the environment's, which the image sets.
func containerConfig(path string) (db, listen string) {
	if res, err := config.Load(path); err == nil {
		return res.Config.Storage.Path, res.Config.Server.Listen
	}
	return os.Getenv(config.EnvPrefix + "STORAGE_PATH"), ""
}

func containerRestore(db string, yes bool, stdout, stderr io.Writer) int {
	b, err := store.ReadBackup(db)
	if err != nil {
		fmt.Fprintf(stderr, "rackward container restore: no copy of the database from before an update: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "The database goes back to its copy from %s (schema %d).\nEverything recorded since then is lost there; the database as it is now is kept as %s.\n",
		b.At.Local().Format(time.DateTime), b.From, store.AsideFile(db))
	if !yes {
		fmt.Fprintln(stdout, "Nothing changed: add -yes to do it.")
		return 1
	}
	if _, err := container.Restore(db); err != nil {
		fmt.Fprintf(stderr, "rackward container restore: %v\n", err)
		return 1
	}
	by := "the version from before that update"
	if b.By != "" {
		by = "the version you had before " + b.By
	}
	fmt.Fprintf(stdout, "Done. Now start %s.\n", by)
	return 0
}

// envDuration is a duration from the environment, 0 (the default) when it isn't one.
func envDuration(name string) time.Duration {
	d, err := time.ParseDuration(os.Getenv(name))
	if err != nil {
		return 0
	}
	return d
}
