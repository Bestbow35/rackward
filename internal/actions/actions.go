// Package actions is everything Rackward can change somewhere else (M26,
// decisions 0023 and 0042): wake a machine, start or stop a guest, restart a
// container or a systemd unit, reboot an access point, power-cycle a PoE
// port, pause downloads, upgrade Rackward. All of it is off unless
// config.yaml's actions section turns it on, with an address and credential
// of its own; upgrading Rackward itself is on once root installs its helper
// (decision 0164). Collectors stay read-only and never import this package.
package actions

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// Verbs.
const (
	VerbWake     = "wake"
	VerbStart    = "start"
	VerbShutdown = "shutdown"
	VerbReboot   = "reboot"
	VerbStop     = "stop"
	VerbRestart  = "restart"
	VerbCycle    = "cycle"
	VerbPause    = "pause"
	VerbResume   = "resume"
	VerbUpgrade  = "upgrade"
)

// Subjects: what actions are asked for.
const (
	SubjectDevice   = "device:" // + device ID
	SubjectApp      = "app:"    // + media app name
	SubjectRackward = "rackward"
)

// Inventory is what offers are made from: the stored state, read by the caller.
type Inventory struct {
	Devices    []diff.Device
	Interfaces []model.Interface
	Addresses  []model.Address
	Links      []diff.Link
	// Downloaders are the media apps of kind qBittorrent, by name.
	Downloaders []string
	// Latest is the newest released Rackward the release check knows ("" = none).
	Latest string
}

// Action is one thing that can be done to one target now.
type Action struct {
	Kind string `json:"kind"`
	Verb string `json:"verb"`
	Arg  string `json:"arg,omitempty"` // which port or unit
	// Label is the button ("Shut down"); Target the name it acts on, typed to
	// confirm a dangerous one.
	Label  string `json:"label"`
	Target string `json:"target"`
	// Via says how: "proxmox pve", "magic packet", "ssh web".
	Via string `json:"via"`
	// Detail says what will happen.
	Detail    string `json:"detail"`
	Dangerous bool   `json:"dangerous"`
	// Affects are the devices whose blast radius the confirm dialog shows.
	Affects []string `json:"affects,omitempty"`
	// DeviceID puts the log entry on a device.
	DeviceID string `json:"-"`

	run func(ctx context.Context) (Result, error)
}

// Is reports whether the action is the one asked for.
func (a Action) Is(kind, verb, arg string) bool {
	return a.Kind == kind && a.Verb == verb && a.Arg == arg
}

// Result is what came of an action that didn't fail.
type Result struct {
	Message string `json:"message"`
	// Pending: accepted, but not seen to finish.
	Pending bool `json:"pending,omitempty"`
}

// Options are the runner's surroundings.
type Options struct {
	Version string // the running Rackward
	Log     *slog.Logger
	Upgrade UpgradeFiles // zero = DefaultUpgradeFiles
	// Send and Networks are how Wake-on-LAN reaches the network (nil = UDP
	// sockets and this host's interfaces). Tests replace them.
	Send     func(ctx context.Context, to netip.AddrPort, payload []byte) error
	Networks func() []netip.Prefix
}

// Runner offers and runs actions. The zero value and nil offer nothing.
type Runner struct {
	cfg     config.Actions
	version string
	log     *slog.Logger
	upgrade UpgradeFiles

	upMu     sync.Mutex
	upStatus UpgradeStatus // "running" or "failed"; else empty
	upAsked  time.Time

	proxmox   map[string]*pveHost
	docker    map[string]*dockerHost
	portainer map[string]*portainerHost
	unifi     map[string]*unifiSite
	qbit      map[string]*qbitApp
	ssh       map[string]*sshHost

	poll     time.Duration // between two looks at a task
	wolSend  sendFunc
	wolLocal localNetsFunc
}

// New builds the runner for an actions section. With actions off it builds
// nothing at all (no key file is read, no client made). An entry that can't be
// used (an unreadable key or CA file) is logged and left out: its buttons
// don't exist.
func New(cfg config.Actions, o Options) *Runner {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Upgrade == (UpgradeFiles{}) {
		o.Upgrade = DefaultUpgradeFiles
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = time.Minute
	}
	if o.Send == nil {
		o.Send = sendUDP
	}
	if o.Networks == nil {
		o.Networks = localNets
	}
	r := &Runner{cfg: cfg, version: o.Version, log: o.Log, upgrade: o.Upgrade, poll: time.Second,
		wolSend: o.Send, wolLocal: o.Networks,
		proxmox: map[string]*pveHost{}, docker: map[string]*dockerHost{}, portainer: map[string]*portainerHost{},
		unifi: map[string]*unifiSite{}, qbit: map[string]*qbitApp{}, ssh: map[string]*sshHost{}}
	r.resumeUpgrade(time.Now())
	if !cfg.Enabled {
		return r
	}
	for n, e := range cfg.Proxmox {
		add(r, r.proxmox, "proxmox", n, e.Allow, config.ActionKindGuestPower)(newPVE(e, o.Log))
	}
	for n, e := range cfg.Docker {
		add(r, r.docker, "docker", n, e.Allow, config.ActionKindContainerRestart)(newDocker(e, o.Log))
	}
	for n, e := range cfg.Portainer {
		add(r, r.portainer, "portainer", n, e.Allow, config.ActionKindContainerRestart)(newPortainer(e, o.Log))
	}
	for n, e := range cfg.UniFi {
		add(r, r.unifi, "unifi", n, e.Allow, config.ActionKindAPReboot, config.ActionKindPortCycle)(newUniFi(e, o.Log))
	}
	for n, e := range cfg.QBittorrent {
		add(r, r.qbit, "qbittorrent", n, e.Allow, config.ActionKindDownloadPause)(newQbit(e, o.Log))
	}
	for n, e := range cfg.SSH {
		add(r, r.ssh, "ssh", n, e.Allow, config.ActionKindServiceRestart)(newSSH(e))
	}
	return r
}

// add stores a built entry when it allows one of kinds.
func add[T any](r *Runner, into map[string]T, typ, name string, allow []string, kinds ...string) func(T, error) {
	return func(v T, err error) {
		if !slices.ContainsFunc(kinds, func(k string) bool { return slices.Contains(allow, k) }) {
			return
		}
		if err != nil {
			r.log.Warn("actions: entry not usable, its actions are off", "entry", "actions."+typ+"."+name, "err", err)
			return
		}
		into[name] = v
	}
}

// Enabled reports whether the config's actions are on at all.
func (r *Runner) Enabled() bool { return r != nil && r.cfg.Enabled }

// Offer lists what can be done to subject now: nothing unless actions are
// enabled, the kind is allowed and there's a credential for it. Upgrading
// Rackward needs its helper instead.
func (r *Runner) Offer(subject string, inv Inventory) []Action {
	if r != nil && subject == SubjectRackward {
		return r.offerUpgrade(inv)
	}
	if !r.Enabled() {
		return nil
	}
	if name, ok := strings.CutPrefix(subject, SubjectApp); ok {
		return r.offerDownloads(name, inv)
	}
	id, ok := strings.CutPrefix(subject, SubjectDevice)
	if !ok {
		return nil
	}
	i := slices.IndexFunc(inv.Devices, func(d diff.Device) bool { return d.ID == id })
	if i < 0 {
		return nil
	}
	d := &inv.Devices[i]
	var out []Action
	out = append(out, r.offerWoL(d, inv)...)
	out = append(out, r.offerGuest(d)...)
	out = append(out, r.offerContainer(d, inv)...)
	out = append(out, r.offerUniFi(d, inv)...)
	out = append(out, r.offerSSH(d, inv)...)
	for i := range out {
		out[i].DeviceID = d.ID
	}
	return out
}

// Run performs an offered action, within actions.timeout.
func (r *Runner) Run(ctx context.Context, a Action) (Result, error) {
	if r == nil || a.run == nil || (!r.cfg.Enabled && a.Kind != config.ActionKindUpgrade) {
		return Result{}, errors.New("actions are off")
	}
	ctx, cancel := context.WithTimeout(ctx, r.cfg.Timeout)
	defer cancel()
	return a.run(ctx)
}

// nameOf is what a device is called (and what's typed to confirm).
func nameOf(d *diff.Device) string {
	for _, s := range []string{d.Name, d.Hostname} {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return d.ID
}

// sameHost compares two host names, allowing one to be fully qualified.
func sameHost(a, b string) bool {
	a, b = strings.TrimSuffix(strings.TrimSpace(a), "."), strings.TrimSuffix(strings.TrimSpace(b), ".")
	if a == "" || b == "" {
		return false
	}
	if strings.EqualFold(a, b) {
		return true
	}
	sa, _, fa := strings.Cut(a, ".")
	sb, _, fb := strings.Cut(b, ".")
	return fa != fb && strings.EqualFold(sa, sb)
}
