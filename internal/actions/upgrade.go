package actions

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Bestbow35/rackward/internal/about"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/updates"
)

// UpgradeFiles are how Rackward asks the root helper to upgrade it
// (install.sh --allow-upgrades, decision 0042).
type UpgradeFiles struct {
	Unit    string // the helper's path unit: present = installed
	Request string // the version wanted, written by Rackward
	Result  string // what came of it, written by the helper
}

// DefaultUpgradeFiles are where install.sh's helper looks.
var DefaultUpgradeFiles = UpgradeFiles{
	Unit:    "/etc/systemd/system/rackward-upgrade.path",
	Request: "/var/lib/rackward/upgrade.request",
	Result:  "/var/lib/rackward/upgrade.result",
}

// releaseTag is what may be asked for; the helper checks the same.
var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// offerUpgrade: a newer release is known, the helper is installed and no
// upgrade is waiting.
func (r *Runner) offerUpgrade(inv Inventory) []Action {
	tag := inv.Latest
	if !r.cfg.Upgrade || !releaseTag.MatchString(tag) || !about.IsRelease(r.version) || updates.Compare(r.version, tag) >= 0 {
		return nil
	}
	if _, err := os.Stat(r.upgrade.Unit); err != nil {
		return nil
	}
	if _, err := os.Lstat(r.upgrade.Request); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return []Action{{Kind: config.ActionKindUpgrade, Verb: VerbUpgrade, Arg: tag, Label: "Upgrade to " + tag, Target: "rackward",
		Via: "install.sh",
		Detail: "The release is downloaded, checked against its checksums and installed; Rackward restarts. The running version " +
			"and the database are kept, and put back if the new one doesn't start.",
		run: func(context.Context) (Result, error) { return r.requestUpgrade(tag) }}}
}

// requestUpgrade writes the request in one step, so the helper never reads
// half of it.
func (r *Runner) requestUpgrade(tag string) (Result, error) {
	f, err := os.CreateTemp(filepath.Dir(r.upgrade.Request), ".upgrade-*")
	if err != nil {
		return Result{}, fmt.Errorf("upgrade request: %w", err)
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, werr := f.WriteString(tag + "\n")
	if err := errors.Join(werr, f.Close()); err != nil {
		return Result{}, fmt.Errorf("upgrade request: %w", err)
	}
	if err := os.Rename(f.Name(), r.upgrade.Request); err != nil {
		return Result{}, fmt.Errorf("upgrade request: %w", err)
	}
	return Result{Message: "asked for " + tag + "; Rackward restarts once it's downloaded and checked", Pending: true}, nil
}

// UpgradeResult reads and removes what the helper said about the last upgrade
// asked for: "ok <tag>" or "failed <tag> <reason>". found = false when there's
// nothing to report.
func UpgradeResult(path string) (message string, ok, found bool) {
	b, err := os.ReadFile(path) // #nosec G304 -- a fixed file in the data directory
	if err != nil {
		return "", false, false
	}
	_ = os.Remove(path)
	line, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	if len(line) > 300 {
		line = line[:300]
	}
	state, rest, _ := strings.Cut(line, " ")
	tag, why, _ := strings.Cut(rest, " ")
	switch {
	case state == "ok" && releaseTag.MatchString(tag):
		return "Upgrade to " + tag + " installed", true, true
	case state == "failed":
		return strings.TrimSpace("Upgrade to " + tag + " failed: " + why), false, true
	}
	return "", false, false
}
