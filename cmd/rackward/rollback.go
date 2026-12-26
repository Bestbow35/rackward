package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/store"
)

// defaultBinary is where install.sh puts Rackward (and keeps the previous
// one as .prev).
const defaultBinary = "/usr/local/bin/rackward"

// rollback puts the previous binary back (install.sh keeps it as
// <binary>.prev on every upgrade) and, when the upgrade migrated the
// database, the copy made before (M19, decisions 0034 and 0131). Changes
// recorded since that upgrade are lost; it says so and asks first.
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
	info, err := onDatabase(ctx, db, false)
	if err != nil {
		fmt.Fprintf(stderr, "rackward rollback: %v\n", err)
		return 1
	}
	knows, known := schemaKnownBy(ctx, prev)
	restoreDB := needsCopy(info, knows, known)
	fmt.Fprintf(stdout, "Binary: %s → the previous one (%s)\n", bin, prev)
	switch {
	case restoreDB:
		fmt.Fprintf(stdout, "Database: back to its copy from %s (schema %d → %d).\n", info.At.Local().Format(time.DateTime), info.Schema, info.From)
		fmt.Fprintf(stdout, "  Everything recorded since then (events, checks, changes made in the app) is lost there;\n  the database as it is now is kept as %s.\n", store.AsideFile(db))
	case known && knows < info.Schema:
		fmt.Fprintf(stdout, "Database: kept as it is, but the previous version doesn't know its schema (%d) and there is no copy from before that upgrade: it may not start.\n", info.Schema)
	default:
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
		if _, err := onDatabase(ctx, db, true); err != nil {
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

// thisProgram is this binary; the test as root names the one it built.
var thisProgram = os.Executable

// dbInfo is what rolling back needs to know about the database: its schema,
// and the copy made before the last upgrade that changed it, if there is one.
type dbInfo struct {
	Schema int64     `json:"schema"`
	Copy   bool      `json:"copy"`
	From   int64     `json:"from"`
	By     string    `json:"by"`
	At     time.Time `json:"at"`
}

// needsCopy decides whether the database goes back to its copy: only when the
// previous version can't use it as it is now (decision 0131). The copy stays
// after an upgrade, so it is often from an earlier one, and putting that back
// would lose everything recorded since. When the previous binary doesn't say
// what it knows, the copy must have been made by the version rolled back.
func needsCopy(in dbInfo, knows int64, known bool) bool {
	if !in.Copy || in.Schema <= in.From {
		return false
	}
	if known {
		return knows < in.Schema
	}
	return in.By == version
}

var reSchema = regexp.MustCompile(`database schema (\d+)`)

// schemaKnownBy asks a Rackward binary for the newest schema it knows.
func schemaKnownBy(ctx context.Context, bin string) (int64, bool) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "version").Output() //nolint:gosec // G204: the binary install.sh kept
	if err != nil {
		return 0, false
	}
	m := reSchema.FindSubmatch(out)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseInt(string(m[1]), 10, 64)
	return n, err == nil
}

// onDatabase reads the database's state, and with restore puts its copy back.
// The data folder belongs to the service's user, so run as root it doesn't
// touch a file there itself: a file could be a link to somewhere else. It
// starts this program again as the folder's owner (decision 0131).
func onDatabase(ctx context.Context, db string, restore bool) (dbInfo, error) {
	fi, err := os.Stat(filepath.Dir(db))
	if err != nil {
		return dbInfo{}, err
	}
	cred := ownerOf(fi, os.Geteuid())
	if cred == nil {
		return databaseStep(ctx, db, restore)
	}
	exe, err := thisProgram()
	if err != nil {
		return dbInfo{}, err
	}
	args := []string{rollbackDBCommand, db}
	if restore {
		args = append(args, "restore")
	}
	cmd := exec.CommandContext(ctx, exe, args...) //nolint:gosec // G204: this program
	cmd.Dir, cmd.Env = "/", []string{}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: cred}
	var errs strings.Builder
	cmd.Stderr = &errs
	out, err := cmd.Output()
	if err != nil {
		return dbInfo{}, fmt.Errorf("the database (as its owner, uid %d): %w: %s", cred.Uid, err, strings.TrimSpace(errs.String()))
	}
	var in dbInfo
	if err := json.Unmarshal(out, &in); err != nil {
		return dbInfo{}, fmt.Errorf("the database: %w", err)
	}
	return in, nil
}

// ownerOf is who to become for a folder: its owner when root runs this and
// somebody else owns it, else nil.
func ownerOf(fi os.FileInfo, euid int) *syscall.Credential {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || euid != 0 || st.Uid == 0 {
		return nil
	}
	return &syscall.Credential{Uid: st.Uid, Gid: st.Gid}
}

// rollbackDBCommand is the internal command onDatabase starts.
const rollbackDBCommand = "rollback-database"

func rollbackDatabase(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	restore := len(args) > 0 && slices.Equal(args[1:], []string{"restore"})
	if len(args) != 1 && !restore {
		fmt.Fprintln(stderr, "rackward "+rollbackDBCommand+" is a part of rackward rollback")
		return 2
	}
	in, err := databaseStep(ctx, args[0], restore)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	_ = json.NewEncoder(stdout).Encode(in)
	return 0
}

func databaseStep(ctx context.Context, db string, restore bool) (dbInfo, error) {
	if restore {
		if _, err := store.Restore(db); err != nil {
			return dbInfo{}, err
		}
	}
	in := dbInfo{}
	schema, err := store.SchemaOf(ctx, db)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return in, err
	}
	in.Schema = schema
	if b, err := store.ReadBackup(db); err == nil {
		in.Copy, in.From, in.By, in.At = true, b.From, b.By, b.At
	}
	return in, nil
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
