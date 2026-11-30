package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/store"
)

// defaultBinary is where install.sh puts Rackward (and keeps the previous
// one as .prev).
const defaultBinary = "/usr/local/bin/rackward"

// rollback puts the previous binary back (install.sh keeps it as
// <binary>.prev on every upgrade) and, when the upgrade migrated the
// database, the copy made before (M19, decision 0034). Changes recorded
// since that upgrade are lost; it says so and asks first.
func rollback(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rollback", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", defaultConfigPath(), "config file (env RACKWARD_CONFIG)")
	binary := fs.String("binary", "", "the installed binary (default "+defaultBinary+", else this one)")
	yes := fs.Bool("yes", false, "don't ask")
	noService := fs.Bool("no-service", false, "don't stop and start the rackward service (install.sh does it)")
	fs.Usage = func() {
		fmt.Fprint(stderr, `Usage: rackward rollback [flags]

Puts back the Rackward version that ran before the last upgrade, and the database
as it was before that upgrade migrated it. Run it as root on the Rackward host.

Flags:
`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	db, err := rollbackDB(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "rackward rollback: %v\n", err)
		return 1
	}
	bin := *binary
	if bin == "" {
		bin = defaultBinary
		if _, err := os.Stat(bin); err != nil {
			if exe, err := os.Executable(); err == nil {
				bin = strings.TrimSuffix(exe, ".prev")
			}
		}
	}
	prev := bin + ".prev"
	if _, err := os.Stat(prev); err != nil {
		fmt.Fprintf(stderr, "rackward rollback: no previous version kept at %s (install.sh keeps one on every upgrade)\n", prev)
		return 1
	}
	schema, _ := store.SchemaOf(ctx, db)
	backup, berr := store.ReadBackup(db)
	restoreDB := berr == nil && schema > backup.From
	fmt.Fprintf(stdout, "Binary: %s → the previous one (%s)\n", bin, prev)
	if restoreDB {
		fmt.Fprintf(stdout, "Database: back to its copy from %s (schema %d → %d).\n", backup.At.Local().Format(time.DateTime), schema, backup.From)
		fmt.Fprintln(stdout, "  Everything recorded since then (events, checks, changes made in the app) is lost.")
	} else {
		fmt.Fprintln(stdout, "Database: kept as it is (the last upgrade didn't change its schema).")
	}
	if !*yes && !confirm(stdin, stdout, "Roll back?") {
		fmt.Fprintln(stdout, "Nothing changed.")
		return 1
	}
	service := !*noService && haveUnit()
	if service {
		if err := systemctl(ctx, "stop"); err != nil {
			fmt.Fprintf(stderr, "rackward rollback: %v\n", err)
			return 1
		}
	}
	if restoreDB {
		if _, err := store.Restore(db); err != nil {
			fmt.Fprintf(stderr, "rackward rollback: %v\n", err)
			return 1
		}
	}
	if err := swap(bin, prev); err != nil {
		fmt.Fprintf(stderr, "rackward rollback: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Rolled back. The version that didn't work is kept as %s.\n", bin+".failed")
	if service {
		if err := systemctl(ctx, "start"); err != nil {
			fmt.Fprintf(stderr, "rackward rollback: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, "Started rackward.")
	}
	return 0
}

// Where install.sh puts the config, and the folder the service runs in.
var (
	installedConfig = "/etc/rackward/config.yaml"
	installedData   = "/var/lib/rackward"
)

// rollbackDB reads where the database is from the config, and nothing else:
// rolling back has to work when the rest of it doesn't (secrets that only the
// service has in its environment, a setting the other version doesn't know).
// With no config named and none here, it is the installed service's.
func rollbackDB(path string) (string, error) {
	installed := false
	if path == "config.yaml" {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			if _, err := os.Stat(installedConfig); err == nil {
				path, installed = installedConfig, true
			}
		}
	}
	installed = installed || path == installedConfig
	b, err := os.ReadFile(path) // #nosec G304 -- the operator's config
	if err != nil {
		return "", fmt.Errorf("read the config (name it with -config): %w", err)
	}
	var c struct {
		Storage struct {
			Path string `yaml:"path"`
		} `yaml:"storage"`
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	db := os.ExpandEnv(c.Storage.Path)
	if db == "" {
		db = "./data/rackward.db"
	}
	if installed && !filepath.IsAbs(db) {
		db = filepath.Join(installedData, db)
	}
	return db, nil
}

// swap moves bin aside as .failed and prev into its place.
func swap(bin, prev string) error {
	failed := bin + ".failed"
	if err := os.Remove(failed); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(bin, failed); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("moving %s aside: %w (run as root)", bin, err)
	}
	if err := os.Rename(prev, bin); err != nil {
		_ = os.Rename(failed, bin)
		return fmt.Errorf("putting %s back: %w (run as root)", filepath.Base(prev), err)
	}
	return nil
}

func confirm(in io.Reader, out io.Writer, q string) bool {
	fmt.Fprintf(out, "%s [y/N] ", q)
	line, _ := bufio.NewReader(in).ReadString('\n')
	return strings.EqualFold(strings.TrimSpace(line), "y") || strings.EqualFold(strings.TrimSpace(line), "yes")
}

// haveUnit reports whether the rackward systemd unit is installed.
func haveUnit() bool {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return false
	}
	_, err := os.Stat("/etc/systemd/system/rackward.service")
	return err == nil
}

func systemctl(ctx context.Context, verb string) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "systemctl", verb, "rackward.service").CombinedOutput(); err != nil { //nolint:gosec // fixed arguments
		return fmt.Errorf("systemctl %s rackward: %w: %s", verb, err, strings.TrimSpace(string(out)))
	}
	return nil
}
