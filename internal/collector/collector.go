// Package collector defines the Collector interface, the Snapshot it returns
// (plan §5) and a registry of collector kinds.
//
// Contract for every subpackage:
//   - Collect returns what the source sees. No store writes, no merging, no guessing.
//   - Every request honours ctx and uses the shared HTTP client (httpx).
//   - Fetching and parsing are separate: Fetch returns raw response bodies,
//     Parse is a pure function from those bytes to a Snapshot, so parsers are
//     tested against testdata/<kind>/ without a network.
package collector

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Collector reads one source.
type Collector interface {
	// Name is the configured instance name (unique across the config).
	Name() string
	// Kind is the collector type, e.g. "unifi".
	Kind() string
	// Collect returns everything this source currently sees.
	// It must not write to the store.
	Collect(ctx context.Context) (*Snapshot, error)
}

// Fetcher is implemented by collectors whose raw responses can be recorded
// (rackward probe -record) and replayed (parser tests, probe -replay).
type Fetcher interface {
	Collector
	// Fetch performs every request and returns the raw bodies.
	Fetch(ctx context.Context) (Raw, error)
	// Parse turns raw bodies into a Snapshot. Pure: no I/O.
	Parse(raw Raw) (*Snapshot, error)
}

// LogReader is implemented by collectors that can also read what their
// source logs about itself: sign-ins, admin activity, tasks, audit trails
// (decision 0021). It is optional, read-only like everything else, and runs
// on its own loop (internal/logs), never in a discovery cycle.
type LogReader interface {
	Collector
	// FetchLogs reads entries from since on (zero = the source's recent
	// history) and returns the raw bodies. A part the credentials can't read
	// is left out with a note in the raw "_missing.txt", not an error.
	FetchLogs(ctx context.Context, since time.Time) (Raw, error)
	// ParseLogs turns raw bodies into entries. Pure: no I/O. Entries carry a
	// Key (stable per source) so a re-read doesn't store them twice.
	ParseLogs(raw Raw) ([]model.LogEntry, error)
}

// PowerWatcher is implemented by collectors that read UPSes (M21, decision
// 0036). WatchPower is one cheap read of what can't wait for the next cycle
// (on battery? battery low?), as an opaque fingerprint; internal/power asks
// every power.watch and starts a cycle when it changes. "" = nothing to watch.
type PowerWatcher interface {
	Collector
	WatchPower(ctx context.Context) (string, error)
}

type healthKey struct{}

// WithHealth marks ctx so that collectors also read health (disks, SMART,
// pools, storage, backups: M7) in this run, for the collectors due says yes
// to (by name). A nil due means every collector.
func WithHealth(ctx context.Context, due func(name string) bool) context.Context {
	if due == nil {
		due = func(string) bool { return true }
	}
	return context.WithValue(ctx, healthKey{}, due)
}

// HealthDue reports whether the collector called name should read health in
// this run. Health endpoints are slower (one SMART read per disk) and change
// slowly, so they're read every schedule.health, not every cycle.
func HealthDue(ctx context.Context, name string) bool {
	due, _ := ctx.Value(healthKey{}).(func(string) bool)
	return due != nil && due(name)
}

// HealthSkipped reports whether this is a scan between two health reads, for
// a source that has nothing else to read. A test or a probe without health
// still reads it, unlike with HealthDue.
func HealthSkipped(ctx context.Context, name string) bool {
	due, _ := ctx.Value(healthKey{}).(func(string) bool)
	return due != nil && !due(name)
}

// Raw maps a relative file path (e.g. "stat/device.json",
// "nodes/pve-01/network.json", "sys.b") to a response body.
type Raw map[string][]byte

// Files returns the keys in sorted order.
func (r Raw) Files() []string { return slices.Sorted(maps.Keys(r)) }

// Snapshot is everything one collector saw in one run.
type Snapshot struct {
	Collector   string    `json:"collector"` // config instance name
	Kind        string    `json:"kind"`      // collector kind
	CollectedAt time.Time `json:"collected_at"`

	// NoMACTable: this kind of switch never shows its MAC table, so other
	// switches' tables have to say where it is (decision 0188). Not for a
	// table that couldn't be read this time.
	NoMACTable bool `json:"no_mac_table,omitempty"`
	// Gateway is the gateway such a switch uses: whatever has this address is
	// a router, also when its source doesn't know that.
	Gateway string `json:"gateway,omitempty"`

	Devices    []model.Device    `json:"devices"`
	Interfaces []model.Interface `json:"interfaces"`
	Neighbors  []model.Neighbor  `json:"neighbors"`
	FDB        []model.FDBEntry  `json:"fdb"`
	Addresses  []model.Address   `json:"addresses"`
	// Traffic is only for ports in a bond whose LLDP neighbours are reported on
	// the bond (decision 0185).
	Traffic  []model.Traffic `json:"traffic,omitempty"`
	Guests   []model.Device  `json:"guests"`
	Services []model.Service `json:"services"`
	Health   []model.Health  `json:"health"`
	// Routes are a reverse proxy's or tunnel's names and backends (M11). A
	// successful run replaces every route this collector reported before.
	Routes []model.Route `json:"routes,omitempty"`
	// Routers are what a router reports about its networks, leases, port
	// forwards and VPN peers (M13). A successful run replaces this
	// collector's; a failed one keeps the last.
	Routers []model.RouterInfo `json:"routers,omitempty"`
	// DNS are what DNS / DHCP servers report (M15): records, upstreams,
	// blocking, pools, leases. Carried like Routers.
	DNS []model.DNSServer `json:"dns,omitempty"`
	// Backups are what backup systems report (M18): jobs, copies, what should
	// be protected. A run that read them replaces this collector's; one that
	// didn't (not due, or failed) keeps the last.
	Backups []model.BackupInfo `json:"backups,omitempty"`
	// Updates are what systems say about their own updates (M19): the newer
	// version they offer. Carried like Backups.
	Updates []model.UpdateInfo `json:"updates,omitempty"`
	// Configs are devices' configurations (M20), masked and rendered as text.
	// A config read replaces the last one of the same key; one not read this
	// time keeps it while its device is known.
	Configs []model.ConfigFile `json:"configs,omitempty"`
	// Power is what UPSes, PDUs, smart plugs and servers report about power
	// (M21). Read every cycle; a source that read them replaces its own, one
	// that failed keeps the last.
	Power []model.PowerInfo `json:"power,omitempty"`
	// WiFi is what controllers report about their access points' radios and
	// the clients on them (M23). A source that read them replaces its own;
	// one that failed keeps the last.
	WiFi []model.WiFiAP `json:"wifi,omitempty"`
	// Usage is what machines use now: processor, memory, since when they run
	// (decision 0156). Read every cycle, carried like Power.
	Usage []model.Usage `json:"usage,omitempty"`
	// Clusters is what a Kubernetes cluster runs and what in it uses what (decision 0139). Never used for correlation.
	Clusters []model.Cluster `json:"clusters,omitempty"`
	// PrivateNets are private networks over the internet with their machines
	// (Headscale, decision 0178). Carried like Routers; never used for
	// correlation.
	PrivateNets []model.PrivateNet `json:"private_nets,omitempty"`
	// Blockers is what CrowdSec blocks (decision 0211). Carried like Routers.
	Blockers []model.Blocker `json:"blockers,omitempty"`
	// Storage are a NAS's datasets, shares or volumes with their sizes
	// (decision 0046). Read with health.
	Storage []model.StorageArea `json:"storage,omitempty"`
	// StorageDays are how full pools and storages were on earlier days, from a
	// source that remembers it (decision 0133): a forecast then doesn't have to
	// wait for a week of our own readings, which win over these.
	StorageDays []model.StorageDay `json:"storage_days,omitempty"`
	// Names are name hints for devices other sources find (M15): never a
	// device of their own. Applied by correlate after merging.
	Names []model.NameHint `json:"names,omitempty"`
	// SerialHints maps device keys to possible system serials. A match can
	// identify a server, but a different value needn't mean a different host.
	SerialHints map[string]string `json:"serial_hints,omitempty" scrub:"serial"`
	// HealthRead lists the device keys whose health was read in this run
	// (M7). Health is read only when due (schedule.health, HealthDue); a
	// device not listed keeps the health stored from its last read.
	HealthRead []string `json:"health_read,omitempty"`
	// HealthPartly are those of HealthRead where some of it couldn't be read:
	// an item that is missing isn't gone.
	HealthPartly []string `json:"health_partly,omitempty"`
	// GuestsComplete: the source made sure that its guest list is whole even
	// though it is empty. Without it an empty list never removes a guest
	// (decision 0124).
	GuestsComplete bool `json:"guests_complete,omitempty"`
	// GuestLists: for a source that lists several hosts, any of which may not
	// have answered (Portainer), the key prefixes of the guests on those whose
	// list is whole. A guest under one of them that isn't listed was deleted
	// (decision 0162).
	GuestLists []string `json:"guest_lists,omitempty"`
	// Unread are the key prefixes of the hosts that didn't answer: they and
	// their guests keep their last state, as when a whole source fails.
	Unread []string `json:"unread,omitempty"`

	// Warnings are non-fatal problems (an endpoint missing, a value not understood).
	Warnings []string `json:"warnings,omitempty"`
}

// NewSnapshot returns an empty snapshot with non-nil slices (stable JSON).
func NewSnapshot(name, kind string) *Snapshot {
	return &Snapshot{
		Collector:  name,
		Kind:       kind,
		Devices:    []model.Device{},
		Interfaces: []model.Interface{},
		Neighbors:  []model.Neighbor{},
		FDB:        []model.FDBEntry{},
		Addresses:  []model.Address{},
		Guests:     []model.Device{},
		Services:   []model.Service{},
		Health:     []model.Health{},
	}
}

// Warnf records a non-fatal problem.
func (s *Snapshot) Warnf(format string, args ...any) {
	s.Warnings = append(s.Warnings, fmt.Sprintf(format, args...))
}

// Sort orders every slice deterministically so snapshots diff cleanly.
func (s *Snapshot) Sort() {
	sort.SliceStable(s.Storage, func(i, j int) bool { return s.Storage[i].Name < s.Storage[j].Name })
	sort.SliceStable(s.Devices, func(i, j int) bool { return s.Devices[i].Key < s.Devices[j].Key })
	sort.SliceStable(s.Guests, func(i, j int) bool { return s.Guests[i].Key < s.Guests[j].Key })
	sort.SliceStable(s.Interfaces, func(i, j int) bool {
		a, b := s.Interfaces[i], s.Interfaces[j]
		if a.DeviceKey != b.DeviceKey {
			return a.DeviceKey < b.DeviceKey
		}
		if a.PortIndex != b.PortIndex {
			return a.PortIndex < b.PortIndex
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.MAC < b.MAC
	})
	sort.SliceStable(s.Neighbors, func(i, j int) bool {
		a, b := s.Neighbors[i], s.Neighbors[j]
		if a.DeviceKey != b.DeviceKey {
			return a.DeviceKey < b.DeviceKey
		}
		if a.LocalPort != b.LocalPort {
			return a.LocalPort < b.LocalPort
		}
		return a.ChassisID < b.ChassisID
	})
	sort.SliceStable(s.FDB, func(i, j int) bool {
		a, b := s.FDB[i], s.FDB[j]
		if a.DeviceKey != b.DeviceKey {
			return a.DeviceKey < b.DeviceKey
		}
		if a.Port != b.Port {
			return a.Port < b.Port
		}
		if a.MAC != b.MAC {
			return a.MAC < b.MAC
		}
		return a.VLAN < b.VLAN
	})
	sort.SliceStable(s.Addresses, func(i, j int) bool {
		a, b := s.Addresses[i], s.Addresses[j]
		if a.DeviceKey != b.DeviceKey {
			return a.DeviceKey < b.DeviceKey
		}
		if a.Interface != b.Interface {
			return a.Interface < b.Interface
		}
		return a.IP < b.IP
	})
	sort.SliceStable(s.Services, func(i, j int) bool {
		a, b := s.Services[i], s.Services[j]
		if a.DeviceKey != b.DeviceKey {
			return a.DeviceKey < b.DeviceKey
		}
		if a.Port != b.Port {
			return a.Port < b.Port
		}
		return a.Protocol < b.Protocol
	})
	sort.SliceStable(s.Routes, func(i, j int) bool { return s.Routes[i].Key() < s.Routes[j].Key() })
	sort.SliceStable(s.Health, func(i, j int) bool {
		a, b := s.Health[i], s.Health[j]
		if a.DeviceKey != b.DeviceKey {
			return a.DeviceKey < b.DeviceKey
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Name < b.Name
	})
	sort.Strings(s.HealthRead)
}

// Factory builds every enabled collector of one kind from the config.
type Factory func(cfg *config.Config, log *slog.Logger) ([]Collector, error)

var (
	regMu    sync.Mutex
	registry = map[string]Factory{}
)

// Register adds a collector kind. Subpackages call it from init().
func Register(kind string, f Factory) {
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := registry[kind]; dup {
		panic("collector: duplicate kind " + kind)
	}
	registry[kind] = f
}

// Kinds lists registered kinds, sorted.
func Kinds() []string {
	regMu.Lock()
	defer regMu.Unlock()
	return slices.Sorted(maps.Keys(registry))
}

// Build returns every enabled collector in cfg, ordered by kind then name.
func Build(cfg *config.Config, log *slog.Logger) ([]Collector, error) {
	var out []Collector
	for _, k := range Kinds() {
		regMu.Lock()
		f := registry[k]
		regMu.Unlock()
		cs, err := f(cfg, log)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", k, err)
		}
		out = append(out, cs...)
	}
	return out, nil
}

// Result is one collector's outcome from RunAll.
type Result struct {
	Collector Collector
	Snapshot  *Snapshot
	Err       error
	Took      time.Duration
}

// RunAll runs collectors in parallel, each under its own timeout, so one slow
// source cannot stall the others. Results keep the input order.
func RunAll(ctx context.Context, cs []Collector, timeout time.Duration) []Result {
	out := make([]Result, len(cs))
	var wg sync.WaitGroup
	for i, c := range cs {
		wg.Go(func() {
			cctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			start := time.Now()
			var snap *Snapshot
			var err error
			func() {
				// A bug in one collector must not take the whole cycle down.
				defer func() {
					if p := recover(); p != nil {
						snap, err = nil, fmt.Errorf("collector %s panicked: %v", c.Name(), p)
					}
				}()
				snap, err = c.Collect(cctx)
			}()
			if snap != nil {
				snap.Sort()
			}
			out[i] = Result{Collector: c, Snapshot: snap, Err: err, Took: time.Since(start)}
		})
	}
	wg.Wait()
	return out
}

// BuildOne builds the collectors of one kind from cfg (a config holding a
// single entry, from the UI: decision 0015).
func BuildOne(kind string, cfg *config.Config, log *slog.Logger) ([]Collector, error) {
	regMu.Lock()
	f, ok := registry[kind]
	regMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("collector: unknown kind %q", kind)
	}
	return f(cfg, log)
}
