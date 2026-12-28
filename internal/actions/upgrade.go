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
	"time"

	"github.com/Bestbow35/rackward/internal/about"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/updates"
)

// UpgradeFiles are how Rackward asks the root helper to upgrade it
// (install.sh --allow-upgrades, decisions 0042 and 0164).
type UpgradeFiles struct {
	Service string // Rackward's own unit: present = installed by install.sh
	Unit    string // the helper's path unit: present = root allows upgrades
	Request string // the version wanted, written by Rackward
	Result  string // what came of it, written by the helper
	// Container: Rackward runs in its container image, where the helper is what started it (decision 0168). Helper is
	// what that says of itself: "on", "off" (not allowed by the container's owner) or "" (not now). No units there.
	Container bool
	Helper    string
}

// DefaultUpgradeFiles are where install.sh's helper looks.
var DefaultUpgradeFiles = UpgradeFiles{
	Service: "/etc/systemd/system/rackward.service",
	Unit:    "/etc/systemd/system/rackward-upgrade.path",
	Request: "/var/lib/rackward/upgrade.request",
	Result:  "/var/lib/rackward/upgrade.result",
}

// releaseTag is what may be asked for; the helper checks the same.
var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// What UpgradeStatus.State can be; "" is a Rackward that can't update itself
// (a container, a build from source, a development build).
const (
	UpgradeOff     = "off"     // possible, but root hasn't installed the helper
	UpgradeReady   = "ready"   // the helper is there
	UpgradeRunning = "running" // asked for; no answer yet
	UpgradeFailed  = "failed"  // the last one didn't work, and this version runs on
)

// UpgradeStatus is whether Rackward can be updated from the app, and how the
// update asked for is doing (decision 0164).
type UpgradeStatus struct {
	State  string `json:"state"`
	To     string `json:"to,omitempty"`     // running, failed: the release asked for
	Reason string `json:"reason,omitempty"` // failed
}

// upgradeWait is how long the helper gets to answer: its service is stopped
// after 15 minutes.
const upgradeWait = 17 * time.Minute

// resumeUpgrade picks up a request the helper hadn't taken when Rackward
// stopped: it is running, and given up on like any other, or it would be in the
// way of every later one. One for a version that already runs is done with.
func (r *Runner) resumeUpgrade(now time.Time) {
	if !about.IsRelease(r.version) {
		return
	}
	b, err := os.ReadFile(r.upgrade.Request)
	if err != nil {
		return
	}
	tag := strings.TrimSpace(string(b))
	if !releaseTag.MatchString(tag) || updates.Compare(r.version, tag) >= 0 {
		_ = os.Remove(r.upgrade.Request)
		return
	}
	r.upStatus, r.upAsked = UpgradeStatus{State: UpgradeRunning, To: tag}, now
}

// Upgrades reports whether and how Rackward can be updated from the app. Once
// the helper has taken the request, it is only remembered until a restart: that
// is how one that works ends, and one that doesn't is answered after it.
func (r *Runner) Upgrades() UpgradeStatus {
	if r == nil || !about.IsRelease(r.version) {
		return UpgradeStatus{}
	}
	if r.upgrade.Container {
		switch r.upgrade.Helper {
		case "on":
		case "off":
			return UpgradeStatus{State: UpgradeOff}
		default:
			return UpgradeStatus{}
		}
	} else if _, err := os.Stat(r.upgrade.Unit); err != nil {
		if _, err := os.Stat(r.upgrade.Service); err != nil {
			return UpgradeStatus{}
		}
		return UpgradeStatus{State: UpgradeOff}
	}
	r.upMu.Lock()
	defer r.upMu.Unlock()
	if r.upStatus.State == "" {
		return UpgradeStatus{State: UpgradeReady}
	}
	return r.upStatus
}

// CheckUpgrade reads what the helper said about the update asked for, once,
// or gives up on a helper that never answers. found = false when there's
// nothing to report.
func (r *Runner) CheckUpgrade(now time.Time) (message string, ok, found bool) {
	tag, reason, ok, found := readUpgradeResult(r.upgrade.Result)
	r.upMu.Lock()
	defer r.upMu.Unlock()
	if !found {
		if r.upStatus.State != UpgradeRunning || now.Sub(r.upAsked) < upgradeWait {
			return "", false, false
		}
		_ = os.Remove(r.upgrade.Request) // or it could never be asked for again
		tag, reason = r.upStatus.To, "the update helper didn't answer (journalctl -u rackward-upgrade says why)"
		if r.upgrade.Container {
			reason = "it was asked for, but nothing came of it (the container's log says more)"
		}
	}
	if ok {
		r.upStatus = UpgradeStatus{}
		return "Upgrade to " + tag + " installed", true, true
	}
	r.upStatus = UpgradeStatus{State: UpgradeFailed, To: tag, Reason: reason}
	return strings.TrimSpace("Upgrade to " + tag + " failed: " + reason), false, true
}

// offerUpgrade: a newer release is known, the helper is installed and no
// upgrade is waiting. The helper is the switch: only root can put it there.
func (r *Runner) offerUpgrade(inv Inventory) []Action {
	tag := inv.Latest
	if tag != "" && tag[0] != 'v' {
		tag = "v" + tag // as the release check keeps it
	}
	if !releaseTag.MatchString(tag) || updates.Compare(r.version, tag) >= 0 {
		return nil
	}
	if st := r.Upgrades().State; st != UpgradeReady && st != UpgradeFailed {
		return nil
	}
	if _, err := os.Lstat(r.upgrade.Request); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	via := "install.sh"
	if r.upgrade.Container {
		via = "the container's own update helper"
	}
	return []Action{{Kind: config.ActionKindUpgrade, Verb: VerbUpgrade, Arg: tag, Label: "Update to " + tag, Target: "rackward",
		Via: via,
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
	r.upMu.Lock()
	r.upStatus, r.upAsked = UpgradeStatus{State: UpgradeRunning, To: tag}, time.Now()
	r.upMu.Unlock()
	return Result{Message: "asked for " + tag + "; Rackward restarts once it's downloaded and checked", Pending: true}, nil
}

// readUpgradeResult reads and removes what the helper said about the last
// upgrade asked for: "ok <tag>" or "failed <tag> <reason>".
func readUpgradeResult(path string) (tag, reason string, ok, found bool) {
	b, err := os.ReadFile(path) // #nosec G304 -- a fixed file in the data directory
	if err != nil {
		return "", "", false, false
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
		return tag, "", true, true
	case state == "failed":
		return tag, why, false, true
	}
	return "", "", false, false
}
