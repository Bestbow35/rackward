package alert

import (
	"slices"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// TestClusterNamesShareTheirCause: every name of a cluster goes through one app. With that down it is the cause, not one
// problem per name; with an app down, that app is (decision 0143).
func TestClusterNamesShareTheirCause(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	app := func(id string) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Name: "apps/" + id, ParentID: "k3s", GuestKind: model.GuestContainer, Status: model.StatusUp,
			PortNote: model.PortNoteCluster}, Present: true}
	}
	st := &diff.State{
		Devices: []diff.Device{{Device: model.Device{ID: "k3s", Status: model.StatusUp}, Present: true}, {Device: model.Device{ID: "n1", Status: model.StatusUp}, Present: true},
			app("shop"), app("blog"), app("traefik")},
		Addresses: []model.Address{{DeviceID: "n1", IP: "10.0.0.11"}},
		Services:  []model.Service{{DeviceID: "traefik", Port: 443, Addr: "10.0.0.11"}},
		Clusters:  []diff.ClusterState{{Cluster: model.Cluster{Source: "k3s", DeviceID: "k3s", Entrances: []string{"10.0.0.11"}, Nodes: []string{"10.0.0.11"}}}},
	}
	svc := func(id int64, dev, source, target string, ok bool) store.Service {
		status := checks.StatusUp
		if !ok {
			status = checks.StatusDown
		}
		return store.Service{ID: id, DeviceID: dev, Name: dev, Port: 443, Source: source, Check: store.Check{Target: target, Enabled: true, Status: status, LastOK: ok, LastTS: now}}
	}
	graph := func(shop, blog, door bool) *Graph {
		return NewGraph(st, []store.Service{svc(1, "shop", store.ServiceName, "https://shop.example.com/", shop), svc(2, "blog", store.ServiceName, "https://blog.example.com/", blog),
			svc(5, "shop", store.ServiceName, "https://store.example.com/", shop),
			svc(3, "traefik", store.ServiceScan, "https://10.0.0.11:443/", door), svc(4, "n1", store.ServiceScan, "10.0.0.11:22", true)}, nil, now)
	}
	g := graph(false, true, false)
	if r := g.Root(ServiceKey(1)); r.Key != ServiceKey(3) {
		t.Errorf("the way in is down, the cause is %q", r.Key)
	}
	if c := g.chain(ServiceKey(1)); !slices.Contains(c, DeviceKey("n1")) || c[len(c)-1] != DeviceKey("shop") {
		t.Errorf("depends on %v", c)
	}
	// Both names of the shop fail and nothing else: that is the shop.
	if r := graph(false, true, true).Root(ServiceKey(1)); r.Key != DeviceKey("shop") {
		t.Errorf("only the shop is down, the cause is %q", r.Key)
	}
	if a, b := g.GroupOf(ServiceKey(1)), g.GroupOf(ServiceKey(2)); a != DeviceKey("k3s") || a != b {
		t.Errorf("groups %q and %q", a, b)
	}
}

// TestProxiedNamesShareTheirCause: the same for a reverse proxy, a container on another host than the apps (decision 0169).
func TestProxiedNamesShareTheirCause(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	dev := func(id, parent, ip string) diff.Device {
		d := diff.Device{Device: model.Device{ID: id, Name: id, ParentID: parent, MgmtIP: ip, Status: model.StatusUp}, Present: true}
		if parent != "" {
			d.GuestKind = model.GuestContainer
		}
		return d
	}
	route := func(host string) model.Route {
		return model.Route{Proxy: "caddy", Source: "caddy", DeviceID: "h1", Host: host, Enabled: true, TLS: true}
	}
	st := &diff.State{Devices: []diff.Device{dev("h1", "", "10.0.0.5"), dev("caddy", "h1", ""), dev("h2", "", "10.0.0.6"), dev("wiki", "h2", ""), dev("shop", "h2", "")},
		Routes: []model.Route{route("wiki.example.com"), route("docs.example.com"), route("shop.example.com")}}
	svc := func(id int64, dev, name, source, target string, ok bool) store.Service {
		status := map[bool]string{true: checks.StatusUp, false: checks.StatusDown}[ok]
		return store.Service{ID: id, DeviceID: dev, Name: name, Port: 443, Source: source, Check: store.Check{ID: id * 10, Target: target, Enabled: true, Status: status, LastOK: ok, LastTS: now}}
	}
	graph := func(wiki, shop, door bool) *Graph {
		return NewGraph(st, []store.Service{svc(1, "wiki", "wiki.example.com", store.ServiceName, "https://wiki.example.com/", wiki),
			svc(2, "wiki", "docs.example.com", store.ServiceName, "https://docs.example.com/", wiki), svc(3, "shop", "shop.example.com", store.ServiceName, "https://shop.example.com/", shop),
			svc(4, "caddy", "HTTP :443", store.ServiceScan, "https://10.0.0.5:443/", door), svc(5, "h1", "SSH", store.ServiceScan, "10.0.0.5:22", true)}, nil, now)
	}
	g := graph(false, false, false)
	for _, id := range []int64{1, 2, 3} {
		if r := g.Root(ServiceKey(id)); r.Key != ServiceKey(4) {
			t.Errorf("the proxy is down, the cause of %d is %q", id, r.Key)
		}
		if got := g.GroupOf(ServiceKey(id)); got != DeviceKey("h1") {
			t.Errorf("%d is grouped under %q", id, got)
		}
	}
	if _, ids := g.related(ServiceKey(1)); !slices.Contains(ids, 40) {
		t.Errorf("the proxy's own check isn't looked at again: %v", ids)
	}
	if r := graph(false, true, true).Root(ServiceKey(1)); r.Key != DeviceKey("wiki") {
		t.Errorf("only the wiki is down, the cause is %q", r.Key)
	}
}
