package diff

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/model"
)

// A VM and a container as their host reports them, and each once more from
// inside (node_exporter): one device each.
func hostSnap(kind model.GuestKind, disk model.Health) *collector.Snapshot {
	s := collector.NewSnapshot("pve", "proxmox")
	s.Devices = []model.Device{{Key: "node", Kind: model.KindServer, Name: "pve-01", OS: "Proxmox VE", OSVersion: "9.1", Status: model.StatusUp}}
	s.Guests = []model.Device{{Key: "g", Kind: model.KindServer, Name: "web", OS: "Linux", GuestKind: kind, GuestID: "104", ParentKey: "node", Status: model.StatusUp}}
	s.Interfaces = []model.Interface{{DeviceKey: "g", Name: "net0", MAC: "02:00:00:00:30:01", Kind: model.IfVirtual, OperUp: true}}
	used := int64(6 << 30)
	s.Usage = []model.Usage{{DeviceKey: "g", CPUPct: model.F(3), CPUs: 4, MemUsed: &used, MemTotal: 8 << 30, UptimeS: 5000, Outside: true}}
	disk.DeviceKey, disk.Kind, disk.Source = "g", model.HealthFilesystem, "proxmox"
	s.HealthRead, s.Health = []string{"g"}, []model.Health{disk}
	return s
}

func insideSnap() *collector.Snapshot {
	s := collector.NewSnapshot("web-host", "node_exporter")
	s.Devices = []model.Device{{Key: "host", Kind: model.KindServer, Name: "web-inside", OS: "Debian GNU/Linux", OSVersion: "13", Vendor: "LENOVO",
		Status: model.StatusUp, MayBeGuest: true, Yields: true}}
	s.Interfaces = []model.Interface{{DeviceKey: "host", Name: "ens18", MAC: "02:00:00:00:30:01", Kind: model.IfEthernet, OperUp: true}}
	s.Addresses = []model.Address{{DeviceKey: "host", Interface: "ens18", IP: "10.0.0.30", PrefixLen: 24}}
	used := int64(2 << 30)
	s.Usage = []model.Usage{{DeviceKey: "host", CPUPct: model.F(16), CPUs: 4, Load1: model.F(0.4), MemUsed: &used, MemTotal: 8 << 30, UptimeS: 864000}}
	item := func(k model.HealthKind, name string, used float64) model.Health {
		return model.Health{DeviceKey: "host", Kind: k, Name: name, Status: model.HealthOK, UsedPct: model.F(used), Source: "node_exporter", Yields: true}
	}
	s.HealthRead = []string{"host"}
	s.Health = []model.Health{item(model.HealthFilesystem, "/", 41), item(model.HealthFilesystem, "/data", 12), item(model.HealthSensor, "Processor", 0)}
	return s
}

func usageCycle(prev *State, at time.Time, failed map[string]bool, snaps ...*collector.Snapshot) *State {
	next, _ := Diff(prev, correlate.CorrelateWith(snaps, ManualInput(prev)), Options{Now: at, GoneAfter: 3, Failed: failed})
	return next
}

func guestOf(t *testing.T, st *State) *Device {
	t.Helper()
	for i := range st.Devices {
		if st.Devices[i].IsGuest() {
			return &st.Devices[i]
		}
	}
	t.Fatal("no guest")
	return nil
}

func TestAMachineSeenFromInsideAndOutside(t *testing.T) {
	at := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	cant := model.Health{Name: "disks", Status: model.HealthUnknown}
	st := usageCycle(&State{}, at, nil, insideSnap(), hostSnap(model.GuestVM, cant))
	if len(st.Devices) != 2 {
		t.Fatalf("devices: %d", len(st.Devices))
	}
	g := guestOf(t, st)
	if g.Name != "web" || g.OS != "Debian GNU/Linux" || g.OSVersion != "13" || g.Vendor != "LENOVO" {
		t.Errorf("the VM = %+v", g.Device)
	}
	if len(st.Interfaces) != 1 || st.Interfaces[0].Name != "net0" || len(st.Interfaces[0].Aliases) != 1 || st.Interfaces[0].Aliases[0] != "ens18" {
		t.Errorf("its card = %+v", st.Interfaces)
	}
	if len(st.Addresses) != 1 || st.Addresses[0].Interface != "net0" {
		t.Errorf("its address = %+v", st.Addresses)
	}
	if healthItem(t, st, "filesystem/disks") != nil || healthItem(t, st, "filesystem//") == nil {
		t.Error("\"can't tell how full\" stays although it is told")
	}
	u := st.UsageByDevice()[g.ID]
	if *u.CPUPct != 16 || *u.MemUsed != 2<<30 || u.Outside || u.Started == nil || !u.Started.Equal(at.Add(-10*24*time.Hour)) {
		t.Errorf("a VM knows its own memory best: %+v", u)
	}

	// A container is told its host's figures and hardware.
	st = usageCycle(&State{}, at, nil, insideSnap(), hostSnap(model.GuestLXC, model.Health{Name: "/", Status: model.HealthOK, UsedPct: model.F(80)}))
	g = guestOf(t, st)
	u = st.UsageByDevice()[g.ID]
	if *u.CPUPct != 3 || *u.MemUsed != 6<<30 || u.Load1 != nil || !u.Outside || g.Vendor != "" {
		t.Errorf("a container: %+v, made by %q", u, g.Vendor)
	}
	if healthItem(t, st, "sensor/Processor") != nil {
		t.Error("its host's temperature is not the container's")
	}
	if h := healthItem(t, st, "filesystem//"); h == nil || *h.UsedPct != 80 || healthItem(t, st, "filesystem//data") == nil {
		t.Errorf("/ = %+v: its host's word counts, and the rest is added", h)
	}
	// The host's health isn't due this time: its item stays its own.
	quiet := hostSnap(model.GuestLXC, model.Health{})
	quiet.Health, quiet.HealthRead = nil, nil
	st = usageCycle(st, at.Add(time.Minute), nil, insideSnap(), quiet)
	if h := healthItem(t, st, "filesystem//"); h == nil || h.Source != "proxmox" {
		t.Errorf("/ went to another source: %+v", h)
	}
}

func TestUsageIsCarried(t *testing.T) {
	at := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	st := usageCycle(&State{}, at, nil, insideSnap())
	started := *st.Usage[0].Started
	later := insideSnap()
	later.Usage[0].UptimeS = 864000 + 61 // a second off: the same start
	st = usageCycle(st, at.Add(time.Minute), nil, later)
	if !st.Usage[0].Started.Equal(started) {
		t.Errorf("start moved from %s to %s", started, st.Usage[0].Started)
	}
	st = usageCycle(st, at.Add(2*time.Minute), map[string]bool{"web-host": true})
	if len(st.Usage) != 1 || !st.Usage[0].ReadAt.Equal(at.Add(time.Minute)) {
		t.Errorf("a source that failed keeps its last: %+v", st.Usage)
	}
	again := insideSnap()
	again.Usage[0].UptimeS = 30
	if st = usageCycle(st, at.Add(3*time.Minute), nil, again); st.Usage[0].Started.Before(at) {
		t.Errorf("it restarted: %+v", st.Usage[0])
	}
	if st = usageCycle(st, at.Add(4*time.Minute), nil); len(st.Usage) != 0 {
		t.Errorf("no longer set up: %+v", st.Usage)
	}
}
