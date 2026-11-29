package gate_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/api"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/gate"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// M3 Done-when "the map matches the real lab": what the API serves for the
// map (/api/topology links, /api/devices) is rebuilt into a correlate.Result
// and graded with the same answer key as the M1 gate.

type mapClient struct {
	t    *testing.T
	base string
	c    *http.Client
}

func (m *mapClient) get(path string, v any) {
	m.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.base+path, nil)
	if err != nil {
		m.t.Fatal(err)
	}
	resp, err := m.c.Do(req)
	if err != nil {
		m.t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		m.t.Fatalf("GET %s: %d %s", path, resp.StatusCode, b)
	}
	if err := json.Unmarshal(b, v); err != nil {
		m.t.Fatalf("GET %s: %v", path, err)
	}
}

// mapResult rebuilds the graded view from the API: every present device
// (guests included, for the guest check), its interfaces and addresses, and
// only the links the map draws.
func mapResult(t *testing.T, m *mapClient) (*correlate.Result, *api.Topology) {
	t.Helper()
	res := &correlate.Result{Collectors: map[string]string{}}
	var cs struct{ Collectors []api.CollectorStatus }
	m.get("/api/collectors", &cs)
	for _, c := range cs.Collectors {
		if c.LastRun != nil && c.LastRun.OK {
			res.Collectors[c.Name] = c.Kind
		}
	}
	var top api.Topology
	m.get("/api/topology", &top)
	var list struct{ Devices []api.DeviceDTO }
	m.get("/api/devices?present=true", &list)
	for _, d := range list.Devices {
		var det api.DeviceDetail
		m.get("/api/devices/"+url.PathEscape(d.ID), &det)
		res.Devices = append(res.Devices, model.Device{ID: d.ID, Kind: d.Kind, Name: d.Name, Hostname: d.Hostname,
			Vendor: d.Vendor, Model: d.Model, Serial: d.Serial, MgmtIP: d.MgmtIP, MACs: d.MACs, ParentID: d.ParentID,
			GuestKind: d.GuestKind, GuestID: d.GuestID, Status: d.Status, Observed: d.Observed, Source: d.Source,
			Sources: d.Sources})
		for _, x := range det.Interfaces {
			res.Interfaces = append(res.Interfaces, model.Interface{DeviceID: d.ID, Name: x.Name, Label: x.Label,
				Aliases: x.Aliases, MAC: x.MAC, Kind: x.Kind, PortIndex: x.PortIndex, BondParent: x.BondParent})
		}
		for _, a := range det.Addresses {
			res.Addresses = append(res.Addresses, model.Address{DeviceID: d.ID, IP: a.IP, Interface: a.Interface})
		}
	}
	for _, l := range top.Links {
		if l.Status != diff.LinkUp {
			continue
		}
		res.Links = append(res.Links, model.Link{
			A:      model.Endpoint{DeviceID: l.A.DeviceID, Interface: l.A.Interface, Bond: l.A.Bond},
			B:      model.Endpoint{DeviceID: l.B.DeviceID, Interface: l.B.Interface, Bond: l.B.Bond},
			Source: l.Source, Confidence: l.Confidence, Evidence: l.Evidence})
	}
	return res, &top
}

// mapChecks are map-only rules on top of the gate: one node per device, no
// guest nodes, every key device on the map.
func mapChecks(t *testing.T, key *gate.Key, res *correlate.Result, top *api.Topology) {
	t.Helper()
	nodes := map[string]bool{}
	for _, n := range top.Nodes {
		if nodes[n.ID] {
			t.Errorf("map: node %s twice", n.Name)
		}
		nodes[n.ID] = true
	}
	for i := range res.Devices {
		d := &res.Devices[i]
		if d.IsGuest() && nodes[d.ID] {
			t.Errorf("map: guest %s drawn as a node", d.Name)
		}
	}
	for _, kd := range key.Devices {
		found := false
		for _, n := range top.Nodes {
			for _, name := range append([]string{kd.Name, kd.Hostname, kd.MgmtIP}, kd.Aliases...) {
				found = found || (name != "" && (strings.EqualFold(n.Name, name) || n.MgmtIP == name))
			}
		}
		if !found {
			t.Errorf("map: key device %q has no node", kd.Name)
		}
	}
	t.Logf("map: %d nodes, %d links", len(top.Nodes), len(top.Links))
}

// fixtureServer serves one stored cycle of the recorded lab (CI).
func fixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "p.db"), log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	snaps := replay(t)
	var runs []store.Run
	var infos []api.CollectorInfo
	for i, s := range snaps {
		runs = append(runs, store.Run{Collector: s.Collector, Started: now, Finished: now, OK: true})
		infos = append(infos, api.CollectorInfo{Name: s.Collector, Kind: labFixtures[i].kind})
	}
	next, evs := diff.Diff(nil, correlate.Correlate(snaps), diff.Options{Now: now, GoneAfter: 2})
	if _, err := st.SaveCycle(context.Background(), next, evs, runs); err != nil {
		t.Fatal(err)
	}
	fp, err := faceplate.New(faceplate.Options{Overrides: st, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.New(api.Deps{Log: log, Store: st, Data: st, Auth: api.AuthConfig{Mode: api.AuthNone},
		Collectors: infos, Faceplates: fp}))
	t.Cleanup(srv.Close)
	return srv
}

// TestFixtureMap: the map served from one stored cycle of the recorded lab
// passes the gate (CI).
func TestFixtureMap(t *testing.T) {
	key, err := gate.Load("../../testdata/gate/expected-topology.yaml")
	if err != nil {
		t.Fatal(err)
	}
	srv := fixtureServer(t)
	res, top := mapResult(t, &mapClient{t: t, base: srv.URL, c: srv.Client()})
	mapChecks(t, key, res, top)
	report(t, key, gate.Compare(key, res))
}

// labClient logs in to the running server named by RACKWARD_MAP_URL (skips
// when unset) and loads the answer key.
func labClient(t *testing.T) (*mapClient, *gate.Key) {
	t.Helper()
	base := strings.TrimRight(os.Getenv("RACKWARD_MAP_URL"), "/")
	if base == "" {
		t.Skip("RACKWARD_MAP_URL not set")
	}
	key, err := gate.Load(envOr("RACKWARD_GATE_KEY", "../../lab/expected-topology.yaml"))
	if err != nil {
		t.Skipf("no answer key: %v", err)
	}
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	if pw := os.Getenv("RACKWARD_MAP_PASSWORD"); pw != "" {
		body, _ := json.Marshal(map[string]string{"password": pw})
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/login", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("login: %d", resp.StatusCode)
		}
	}
	return &mapClient{t: t, base: base, c: c}, key
}

// TestLabMap is the live M3 check: it grades the map a running server shows.
// It skips unless RACKWARD_MAP_URL is set.
//
//	RACKWARD_MAP_URL       e.g. http://127.0.0.1:8080
//	RACKWARD_MAP_PASSWORD  admin password (auth: password); empty for auth: none
//	RACKWARD_GATE_KEY      answer key (default ../../lab/expected-topology.yaml)
func TestLabMap(t *testing.T) {
	m, key := labClient(t)
	res, top := mapResult(t, m)
	if top.LastCycle == nil {
		t.Fatal("the server hasn't finished a cycle yet")
	}
	t.Logf("grading the map from %s (last cycle %s)", m.base, top.LastCycle.Local().Format(time.DateTime))
	mapChecks(t, key, res, top)
	report(t, key, gate.Compare(key, res))
}
