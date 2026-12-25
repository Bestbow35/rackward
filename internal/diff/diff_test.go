package diff

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	_ "github.com/Bestbow35/rackward/internal/collector/all"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/model"
)

// lab returns fresh snapshots of the scrubbed lab recordings (SwOS 2.18 day).
func lab(t *testing.T) map[string]*collector.Snapshot {
	t.Helper()
	out := map[string]*collector.Snapshot{}
	for kind, dir := range map[string]string{
		"unifi":   "../../testdata/unifi/unifi-os",
		"swos":    "../../testdata/swos/2.18",
		"proxmox": "../../testdata/proxmox/9.2",
	} {
		raw, err := collector.ReadRaw(dir)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := collector.ParserFor(kind)
		s, err := p(kind, raw)
		if err != nil {
			t.Fatal(err)
		}
		out[kind] = s
	}
	return out
}

type world struct {
	t     *testing.T
	state *State
	now   time.Time
}

func newWorld(t *testing.T) *world {
	return &world{t: t, state: &State{}, now: time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)}
}

// cycle runs one diff over the given snapshots; failed collectors are named.
func (w *world) cycle(snaps map[string]*collector.Snapshot, failed ...string) []model.Event {
	w.t.Helper()
	var list []*collector.Snapshot
	f := map[string]bool{}
	for _, n := range failed {
		f[n] = true
	}
	for name, s := range snaps {
		if !f[name] {
			list = append(list, s)
		}
	}
	w.now = w.now.Add(5 * time.Minute)
	next, evs := Diff(w.state, correlate.Correlate(list), Options{Now: w.now, GoneAfter: 2, Failed: f})
	w.state = next
	return evs
}

func kinds(evs []model.Event) string {
	var s []string
	for _, e := range evs {
		s = append(s, string(e.Kind)+": "+e.Summary)
	}
	return strings.Join(s, "\n")
}

// want checks the event kinds, in any order.
func want(t *testing.T, evs []model.Event, ks ...model.EventKind) {
	t.Helper()
	var got, exp []string
	for _, e := range evs {
		got = append(got, string(e.Kind))
	}
	for _, k := range ks {
		exp = append(exp, string(k))
	}
	sort.Strings(got)
	sort.Strings(exp)
	if strings.Join(got, ",") != strings.Join(exp, ",") {
		t.Fatalf("want events %v, got:\n%s", exp, kinds(evs))
	}
}

func (w *world) device(name string) *Device {
	for i := range w.state.Devices {
		if w.state.Devices[i].Name == name {
			return &w.state.Devices[i]
		}
	}
	w.t.Fatalf("no device %q", name)
	return nil
}

func TestBaselineThenQuiet(t *testing.T) {
	w := newWorld(t)
	evs := w.cycle(lab(t))
	want(t, evs, model.EventBaseline)
	if !strings.Contains(evs[0].Summary, "24 guests") {
		t.Errorf("baseline = %s", evs[0].Summary)
	}
	nDev, nLink := len(w.state.Devices), len(w.state.Links)
	ids := map[string]string{}
	for _, d := range w.state.Devices {
		ids[d.ID] = d.Name
	}
	for i := range 3 {
		if evs := w.cycle(lab(t)); len(evs) != 0 {
			t.Fatalf("unchanged cycle %d produced events:\n%s", i+2, kinds(evs))
		}
	}
	if len(w.state.Devices) != nDev || len(w.state.Links) != nLink {
		t.Errorf("state changed: devices %d→%d links %d→%d", nDev, len(w.state.Devices), nLink, len(w.state.Links))
	}
	for _, d := range w.state.Devices {
		if ids[d.ID] != d.Name {
			t.Errorf("device ID not stable: %s %q", d.ID, d.Name)
		}
	}
}

func TestGuestStoppedWithinOneCycle(t *testing.T) {
	w := newWorld(t)
	w.cycle(lab(t))
	snaps := lab(t)
	g := &snaps["proxmox"].Guests[0]
	g.Status = model.StatusDown
	evs := w.cycle(snaps)
	want(t, evs, model.EventGuestStopped)
	if !strings.Contains(evs[0].Summary, g.Name) || !strings.Contains(evs[0].Summary, "stopped") {
		t.Errorf("summary = %s", evs[0].Summary)
	}
	want(t, w.cycle(snaps)) // still stopped: nothing new
	want(t, w.cycle(lab(t)), model.EventGuestStarted)
}

// Pull a cable: the UniFi switch↔switch LLDP link disappears from both ends.
func TestLinkDownAfterTwoCycles(t *testing.T) {
	w := newWorld(t)
	w.cycle(lab(t))
	cut := func() map[string]*collector.Snapshot {
		s := lab(t)
		u := s["unifi"]
		var keep []model.Neighbor
		for _, n := range u.Neighbors {
			if n.LocalPort != "Port 17" && n.PortID != "Port 17" { // Pro Max port 17 ↔ Lite port 16
				keep = append(keep, n)
			}
		}
		u.Neighbors = keep
		return s
	}
	want(t, w.cycle(cut())) // cycle 1: missing once — no event yet
	evs := w.cycle(cut())   // cycle 2: link_down
	want(t, evs, model.EventLinkDown)
	if !strings.Contains(evs[0].Summary, "Port 17") {
		t.Errorf("summary = %s", evs[0].Summary)
	}
	want(t, w.cycle(cut()))                     // stays down quietly
	want(t, w.cycle(lab(t)), model.EventLinkUp) // replugged
}

func TestFlapIsDebounced(t *testing.T) {
	w := newWorld(t)
	w.cycle(lab(t))
	s := lab(t)
	s["unifi"].Neighbors = nil // one bad poll: every LLDP link missing once
	want(t, w.cycle(s))
	want(t, w.cycle(lab(t)))
	want(t, w.cycle(lab(t)))
}

func TestFailedCollectorDoesNotCount(t *testing.T) {
	w := newWorld(t)
	w.cycle(lab(t))
	for range 4 {
		if evs := w.cycle(lab(t), "proxmox"); len(evs) != 0 {
			t.Fatalf("proxmox failing must not age out its guests/links:\n%s", kinds(evs))
		}
	}
	// The host is still known as a UniFi client meanwhile; its own fields survive.
	if d := w.device("dev-02"); d.Kind != model.KindServer || d.Observed || !d.Present {
		t.Errorf("host overwritten by its client view: %+v", d)
	}
	want(t, w.cycle(lab(t)))
}

func TestDeviceGoneAndBack(t *testing.T) {
	const ap = "mac:02:00:00:00:00:04" // single port, LLDP to the 26-port switch
	lab := func(t *testing.T) map[string]*collector.Snapshot {
		s := lab(t)
		for i := range s["unifi"].Devices {
			if d := &s["unifi"].Devices[i]; d.Key == ap {
				d.Kind = model.KindOther // UniFi's own access points leave the inventory (decision 0128)
			}
		}
		return s
	}
	w := newWorld(t)
	w.cycle(lab(t))
	drop := func() map[string]*collector.Snapshot {
		s := lab(t)
		u := s["unifi"]
		var ds []model.Device
		for _, d := range u.Devices {
			if d.Key != ap {
				ds = append(ds, d)
			}
		}
		u.Devices = ds
		var ns []model.Neighbor
		for _, n := range u.Neighbors {
			if n.DeviceKey != ap && n.ChassisID != "02:00:00:00:00:04" {
				ns = append(ns, n)
			}
		}
		u.Neighbors = ns
		return s
	}
	want(t, w.cycle(drop()))
	want(t, w.cycle(drop()), model.EventDeviceGone, model.EventLinkDown)
	want(t, w.cycle(lab(t)), model.EventDeviceBack, model.EventLinkUp)
}

func TestDeviceDownIPChanged(t *testing.T) {
	w := newWorld(t)
	w.cycle(lab(t))
	s := lab(t)
	for i := range s["unifi"].Devices {
		d := &s["unifi"].Devices[i]
		if d.Key == "mac:02:00:00:00:00:04" {
			d.Status = model.StatusDown
		}
		if d.Key == "mac:02:00:00:00:00:1a" {
			d.MgmtIP = "10.0.1.250"
		}
	}
	want(t, w.cycle(s), model.EventIPChanged, model.EventDeviceDown)
}

func TestManualFieldsAndDevicesSurvive(t *testing.T) {
	w := newWorld(t)
	w.cycle(lab(t))
	d := w.device("dev-02")
	d.Name, d.ManualFields = "rack-server", []string{"name"}
	w.state.Devices = append(w.state.Devices, Device{
		Device:  model.Device{ID: "dev_manual01", Kind: model.KindUnmanaged, Name: "dumb-switch", Source: "manual"},
		Present: true, FirstSeen: w.now, LastSeen: w.now,
	})
	for range 3 {
		want(t, w.cycle(lab(t)))
	}
	if w.device("rack-server").Kind != model.KindServer {
		t.Error("locked name lost")
	}
	if m := w.device("dumb-switch"); !m.Present || m.Missing != 0 {
		t.Errorf("manual device aged out: %+v", m)
	}
}

func TestClientChurnIsQuiet(t *testing.T) {
	w := newWorld(t)
	w.cycle(lab(t))
	// Every pure client vanishes from the controller's list (phones leave, MACs
	// age out) — but not client entries of infrastructure (a switch's own DHCP
	// lease), which don't churn.
	infra := map[string]bool{}
	for _, d := range w.state.Devices {
		if d.Kind != model.KindClient {
			for _, m := range d.MACs {
				infra[m] = true
			}
		}
	}
	s := lab(t)
	u := s["unifi"]
	gone := map[string]bool{}
	var ds []model.Device
	for _, d := range u.Devices {
		mac := strings.TrimPrefix(d.Key, "client:")
		if d.Observed && !infra[mac] {
			gone[mac] = true
			continue
		}
		ds = append(ds, d)
	}
	u.Devices = ds
	var fdb []model.FDBEntry
	for _, e := range u.FDB {
		if !gone[e.MAC] {
			fdb = append(fdb, e)
		}
	}
	u.FDB = fdb
	evs := w.cycle(s)
	evs = append(evs, w.cycle(s)...)
	evs = append(evs, w.cycle(s)...)
	for _, e := range evs {
		if !strings.Contains(e.Summary, "dev-38") {
			t.Errorf("client churn produced: %s: %s", e.Kind, e.Summary)
		}
	}
	// A client with an LACP link (the NAS, known only as a UniFi client) is infrastructure.
	if !strings.Contains(kinds(evs), "device_gone: dev-38") {
		t.Errorf("NAS-as-client should still report gone:\n%s", kinds(evs))
	}
	// A brand-new client is still announced once.
	s = lab(t)
	s["unifi"].Devices = append(s["unifi"].Devices, model.Device{Key: "client:02:00:00:99:99:99",
		Kind: model.KindClient, Name: "new-phone", Observed: true, Source: "unifi"})
	s["unifi"].Interfaces = append(s["unifi"].Interfaces, model.Interface{DeviceKey: "client:02:00:00:99:99:99", MAC: "02:00:00:99:99:99", Kind: model.IfWireless})
	if evs := w.cycle(s); !strings.Contains(kinds(evs), "device_new: new client new-phone") {
		t.Errorf("new client not announced:\n%s", kinds(evs))
	}
}

// Small hand-built cases: link moves and identity changes.
func res(devs []model.Device, links ...model.Link) *correlate.Result {
	return &correlate.Result{Devices: devs, Links: links, Collectors: map[string]string{}}
}

func TestLinkMovedAndStableIdentity(t *testing.T) {
	sw := model.Device{ID: "c/sw", Kind: model.KindSwitch, Name: "sw", MACs: []string{"02:00:00:00:00:01"}, Status: model.StatusUp, Sources: []string{"c"}}
	srv := model.Device{ID: "c/srv", Kind: model.KindServer, Name: "srv", MACs: []string{"02:00:00:00:00:02"}, Status: model.StatusUp, Sources: []string{"c"}}
	l := func(port string) model.Link {
		return model.Link{A: model.Endpoint{DeviceID: "c/sw", Interface: port}, B: model.Endpoint{DeviceID: "c/srv", Interface: "eno1"},
			Source: model.LinkLLDP, Confidence: 100, Sources: []string{"c"}}
	}
	now := time.Now()
	o := func() Options { now = now.Add(time.Minute); return Options{Now: now, GoneAfter: 2} }
	st, _ := Diff(nil, res([]model.Device{sw, srv}, l("p5")), o())
	st, evs := Diff(st, res([]model.Device{sw, srv}, l("p7")), o())
	want(t, evs, model.EventLinkMoved)
	if len(st.Links) != 1 || st.Links[0].A.Interface != "p7" {
		t.Errorf("links after move: %+v", st.Links)
	}
	// The same server now reported under another correlate ID (a different
	// collector won the merge): matched by MAC, keeps its stable ID.
	id := st.Devices[1].ID
	srv2 := srv
	srv2.ID = "other/node:srv"
	st, evs = Diff(st, res([]model.Device{sw, srv2}, model.Link{A: model.Endpoint{DeviceID: "c/sw", Interface: "p7"},
		B: model.Endpoint{DeviceID: "other/node:srv", Interface: "eno1"}, Source: model.LinkLLDP, Confidence: 100}), o())
	want(t, evs)
	found := false
	for _, d := range st.Devices {
		found = found || (d.ID == id && d.CorrelateID == "other/node:srv")
	}
	if !found {
		t.Errorf("stable ID lost: %+v", st.Devices)
	}
}

func TestIDsAreDeterministic(t *testing.T) {
	a, _ := Diff(nil, correlate.Correlate(snapList(lab(t))), Options{Now: time.Now(), GoneAfter: 2})
	b, _ := Diff(nil, correlate.Correlate(snapList(lab(t))), Options{Now: time.Now(), GoneAfter: 2})
	if fmt.Sprint(ids(a)) != fmt.Sprint(ids(b)) {
		t.Error("IDs differ between identical runs")
	}
}

func snapList(m map[string]*collector.Snapshot) []*collector.Snapshot {
	var out []*collector.Snapshot
	for _, s := range m {
		out = append(out, s)
	}
	return out
}

func ids(s *State) []string {
	var out []string
	for _, d := range s.Devices {
		out = append(out, d.ID)
	}
	for _, l := range s.Links {
		out = append(out, l.ID)
	}
	return out
}

// A switch port going down, coming back slower, and a guest NIC changing
// (decision 0021): port events for infrastructure ports only.
func TestPortEvents(t *testing.T) {
	w := newWorld(t)
	w.cycle(lab(t))
	pick := func(snaps map[string]*collector.Snapshot) *model.Interface {
		s := snaps["unifi"]
		kinds := map[string]model.DeviceKind{}
		for _, d := range s.Devices {
			kinds[d.Key] = d.Kind
		}
		for i := range s.Interfaces {
			x := &s.Interfaces[i]
			if kinds[x.DeviceKey] == model.KindSwitch && x.Kind.IsPhysical() && x.OperUp && x.SpeedMbps >= 1000 && x.Name != "" {
				return x
			}
		}
		t.Fatal("no up switch port in the recording")
		return nil
	}
	snaps := lab(t)
	p := pick(snaps)
	p.OperUp = false
	evs := w.cycle(snaps)
	want(t, evs, model.EventPortDown)
	if !strings.HasPrefix(evs[0].Summary, "port down: ") || !strings.HasPrefix(evs[0].Subject, "port:") || evs[0].DeviceID == "" {
		t.Errorf("port down: %+v", evs[0])
	}
	want(t, w.cycle(snaps)) // still down: nothing new

	snaps = lab(t)
	p = pick(snaps)
	speed := p.SpeedMbps
	p.SpeedMbps = 100
	evs = w.cycle(snaps)
	want(t, evs, model.EventPortUp)
	if !strings.HasSuffix(evs[0].Summary, " at 100 Mbps") {
		t.Errorf("port up: %s", evs[0].Summary)
	}
	evs = w.cycle(lab(t))
	want(t, evs, model.EventPortSpeed)
	if evs[0].After["speed_mbps"] != speed || evs[0].Before["speed_mbps"] != 100 {
		t.Errorf("port speed: %+v", evs[0])
	}

	// A guest's NIC is not a port anyone patches: no event.
	snaps = lab(t)
	for i := range snaps["proxmox"].Interfaces {
		snaps["proxmox"].Interfaces[i].OperUp = !snaps["proxmox"].Interfaces[i].OperUp
	}
	for _, e := range w.cycle(snaps) {
		if e.Kind == model.EventPortUp || e.Kind == model.EventPortDown {
			if d := w.stateDevice(e.DeviceID); d != nil && d.IsGuest() {
				t.Errorf("guest port event: %s", e.Summary)
			}
		}
	}
}

func (w *world) stateDevice(id string) *Device {
	for i := range w.state.Devices {
		if w.state.Devices[i].ID == id {
			return &w.state.Devices[i]
		}
	}
	return nil
}

// Two switches wrongly merged into one (a MAC they share, before it was known
// to be shared) split in place: the first keeps the stored device and its
// ID, the second is new, and nothing is matched twice.
func TestMergedSwitchesSplit(t *testing.T) {
	m := func(n int) string { return fmt.Sprintf("02:00:00:00:01:%02x", n) }
	merged := model.Device{ID: "sw1/self", Kind: model.KindSwitch, Name: "sw-1", MACs: []string{m(1), m(2)},
		Serial: "SN-1", Status: model.StatusUp, Sources: []string{"sw1", "sw2"}}
	sw1 := merged
	sw1.MACs, sw1.Sources = []string{m(1)}, []string{"sw1"}
	sw2 := model.Device{ID: "sw2/self", Kind: model.KindSwitch, Name: "sw-2", MACs: []string{m(2)},
		Serial: "SN-2", Status: model.StatusUp, Sources: []string{"sw2"}}
	now := time.Now()
	o := func() Options { now = now.Add(time.Minute); return Options{Now: now, GoneAfter: 2} }
	st, _ := Diff(nil, res([]model.Device{merged}), o())
	old := st.Devices[0].ID
	st, evs := Diff(st, res([]model.Device{sw1, sw2}), o())
	if len(st.Devices) != 2 {
		t.Fatalf("devices after the split: %d, want 2", len(st.Devices))
	}
	byName := map[string]string{}
	for _, d := range st.Devices {
		byName[d.Name] = d.ID
	}
	if byName["sw-1"] != old || byName["sw-2"] == old || byName["sw-2"] == "" {
		t.Errorf("IDs after the split: %v, sw-1 should keep %s", byName, old)
	}
	if !strings.Contains(kinds(evs), "device_new") {
		t.Errorf("the second switch isn't announced:\n%s", kinds(evs))
	}
}

// Issue 7: a cable an earlier version drew to a port the switch doesn't have
// goes without a word, also when it already counts as down.
func TestLinkToMissingPortGoesQuietly(t *testing.T) {
	snaps := func(flagged, seen bool) map[string]*collector.Snapshot {
		s := collector.NewSnapshot("u", "unifi")
		s.Devices = []model.Device{
			{Key: "sw", Kind: model.KindSwitch, Name: "sw-desk-01", MACs: []string{"02:00:00:00:00:01"}, Source: "unifi"},
			{Key: "pve", Kind: model.KindServer, Name: "pve-01", MACs: []string{"02:00:00:00:00:02"}, Source: "unifi"},
		}
		for i := 1; i <= 5; i++ {
			s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: "sw", Name: fmt.Sprintf("Port %d", i), Kind: model.IfRJ45, OperUp: true, Source: "unifi"})
		}
		s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: "pve", Name: "eno1", MAC: "02:00:00:00:00:02", Kind: model.IfRJ45, OperUp: true, Source: "unifi"})
		if seen {
			s.FDB = []model.FDBEntry{{DeviceKey: "sw", Port: "Port 8", MAC: "02:00:00:00:00:02", Source: "unifi", NoSuchPort: flagged}}
		}
		return map[string]*collector.Snapshot{"u": s}
	}
	for _, down := range []bool{false, true} {
		w := newWorld(t)
		w.cycle(snaps(false, true)) // as before the fix
		if len(w.state.Links) != 1 {
			t.Fatalf("links = %+v", w.state.Links)
		}
		if down {
			w.cycle(snaps(false, false))
			want(t, w.cycle(snaps(false, false)), model.EventLinkDown)
		}
		for range 3 {
			want(t, w.cycle(snaps(true, true)))
			if len(w.state.Links) != 0 {
				t.Errorf("down %v: links = %+v", down, w.state.Links)
			}
		}
	}
}
