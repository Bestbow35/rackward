package scheduler

import (
	"context"
	"io"
	"log/slog"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

type nameStore struct {
	guestStore
	saved *[]store.Discovered
}

func (n nameStore) SaveNames(_ context.Context, found []store.Discovered, _ time.Time, _, _ int) ([]int64, error) {
	*n.saved = append(*n.saved, found...)
	return make([]int64, len(found)), nil
}

type nameProber struct {
	countProber
	asked   chan string
	answers map[string]bool
}

func (p nameProber) ProbeName(_ context.Context, n checks.Name, _ func(netip.Addr) bool) (checks.Found, bool) {
	p.asked <- n.Host
	return checks.Found{DeviceID: n.DeviceID, Name: n.Label(), Port: 443, Protocol: "https", Kind: checks.KindHTTP, Target: n.Key()}, p.answers[n.Host]
}

// TestClusterNames: a name is asked every few minutes until it answers, then once a day; one the cluster dropped loses its
// check, one whose app was deleted keeps it with the app, and one removed by hand isn't asked (decision 0143).
func TestClusterNames(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	route := func(host, svc string) model.Route {
		return model.Route{Proxy: "kubernetes", Source: "k3s", Host: host, Backend: svc + ".apps.svc:80", TLS: true, Enabled: true}
	}
	link := func(host, app string) model.ClusterLink {
		return model.ClusterLink{Host: host, To: "apps/" + app, Service: app}
	}
	st := &diff.State{
		Devices: []diff.Device{{Device: model.Device{ID: "shop", GuestKind: model.GuestContainer, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "off", GuestKind: model.GuestContainer, Status: model.StatusDown}, Present: true}},
		Routes: []model.Route{route("known.example.com", "shop"), route("new.example.com", "shop"), route("silent.example.com", "shop"),
			route("removed.example.com", "shop"), route("off.example.com", "off"), route("orphan.example.com", "deleted")},
		Clusters: []diff.ClusterState{{Cluster: model.Cluster{Source: "k3s",
			Workloads: []model.ClusterWorkload{{ID: "apps/shop", DeviceID: "shop"}, {ID: "apps/off", DeviceID: "off"}},
			Links: []model.ClusterLink{link("known.example.com", "shop"), link("new.example.com", "shop"), link("silent.example.com", "shop"),
				link("removed.example.com", "shop"), link("off.example.com", "off")}}}},
	}
	named := func(id int64, dev, host string) store.Service {
		return store.Service{ID: id, DeviceID: dev, Name: host, Source: store.ServiceName}
	}
	drop, saved := []int64{}, []store.Discovered{}
	p := nameProber{countProber: countProber{}, asked: make(chan string, 20), answers: map[string]bool{"known.example.com": true, "new.example.com": true}}
	l := &CheckLoop{Discoverer: p, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now },
		Store: nameStore{saved: &saved, guestStore: guestStore{st: st, drop: &drop,
			gone: []store.RemovedService{{DeviceID: "shop", Port: 443, Host: "removed.example.com"}},
			svcs: []store.Service{named(1, "shop", "known.example.com"), named(2, "shop", "dropped.example.com"), named(3, "deleted", "orphan.example.com"),
				named(4, "off", "off.example.com")}}}}
	pass := func(after time.Duration, want ...string) {
		t.Helper()
		now = now.Add(after)
		if _, err := l.Discover(context.Background()); err != nil {
			t.Fatal(err)
		}
		var got []string
		for len(p.asked) > 0 {
			got = append(got, <-p.asked)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("asked %v, want %v", got, want)
		}
	}
	pass(0, "known.example.com", "new.example.com", "silent.example.com")
	if len(saved) != 2 || !slices.Equal(drop, []int64{2}) {
		t.Errorf("saved %+v, dropped %v", saved, drop)
	}
	pass(time.Minute)
	pass(youngRescan, "new.example.com", "silent.example.com") // the fake store never lists the new one
	pass(24*time.Hour, "known.example.com", "new.example.com", "silent.example.com")
}
