package feeds

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/updates"
)

type newsStore struct {
	*memStore
	state *diff.State
}

func (n *newsStore) LoadState(context.Context) (*diff.State, error) { return n.state, nil }
func (n *newsStore) SaveEventsOnce(_ context.Context, evs []model.Event, _ time.Duration) ([]model.Event, error) {
	return evs, nil
}

func TestNews(t *testing.T) {
	ctx := context.Background()
	os := func(dev, version string) diff.VersionState {
		return diff.VersionState{Key: "os:" + dev, DeviceID: dev, Kind: "os", Name: "TrueNAS", Version: version}
	}
	mem := &memStore{settings: map[string]string{}, versions: []diff.VersionState{os("d1", "25.10.0"), os("d2", "25.10.0")}}
	st := &newsStore{memStore: mem, state: &diff.State{Devices: []diff.Device{
		{Device: model.Device{ID: "d1", Name: "nas-01"}}, {Device: model.Device{ID: "d2", Name: "nas-02"}}}}}
	reports := func(latest string) {
		st.state.Updates = nil
		for _, d := range []string{"d1", "d2"} {
			st.state.Updates = append(st.state.Updates, model.UpdateInfo{DeviceID: d, Source: "truenas", Product: "TrueNAS", Current: "25.10.0", Latest: latest})
		}
	}
	var got []string
	n := &News{Store: st, Settings: &Settings{Store: mem}, Publish: func(evs []model.Event) {
		for _, e := range evs {
			got = append(got, string(e.Kind)+": "+e.Summary)
		}
	}}
	look := func(when string, want ...string) {
		t.Helper()
		got = nil
		n.Look(ctx)
		n.Look(ctx)
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	reports("25.10.1")
	look("first sight")
	reports("25.10.2")
	look("a newer one, for both", "update_available: TrueNAS 25.10.2 is available (nas-01, nas-02)")
	reports("")
	look("up to date")
	st.state.Updates = nil
	look("the source fails")
	reports("25.10.2")
	look("offered again", "update_available: TrueNAS 25.10.2 is available (nas-01, nas-02)")

	// Online checks switched on: what they bring first isn't news, what comes later is.
	mem.settings[SettingOnline] = "on"
	mem.cache = map[string]store.Cached{}
	ros := diff.VersionState{Key: "os:d1", DeviceID: "d1", Kind: "os", Name: "RouterOS", Version: "7.19.4"}
	mem.versions, st.state.Updates = []diff.VersionState{ros}, nil
	p := updates.ProductFor("os", "RouterOS")
	cves := func(ids ...string) {
		var cs []updates.CVE
		for _, id := range ids {
			sev := "HIGH"
			if id == "CVE-2026-9" {
				sev = "MEDIUM"
			}
			cs = append(cs, updates.CVE{ID: id, Severity: sev, Ranges: []updates.Range{{EndExcluding: "7.20"}}})
		}
		b, _ := json.Marshal(cs)
		_ = mem.PutReleaseCache(ctx, []store.Cached{{Key: updates.CVEKey(p.CPE), Data: string(b), FetchedAt: time.Now()}}, time.Time{})
	}
	cves("CVE-2026-1")
	look("holes known from the start")
	cves("CVE-2026-1", "CVE-2026-2", "CVE-2026-9")
	look("a new serious one and a medium one", "security_issue: Security hole in RouterOS 7.19.4: CVE-2026-2 (high), fixed in 7.20 (nas-01)")
	cves("CVE-2026-1", "CVE-2026-2", "CVE-2026-3", "CVE-2026-4", "CVE-2026-5", "CVE-2026-6")
	look("many at once", "security_issue: 4 serious security holes became known: RouterOS")
}

func TestNewsLeavesOutTheIgnored(t *testing.T) {
	mem := &memStore{settings: map[string]string{}, versions: []diff.VersionState{{Key: "os:d1", DeviceID: "d1", Kind: "os", Name: "TrueNAS", Version: "25.10.0"}}}
	st := &newsStore{memStore: mem, state: &diff.State{Devices: []diff.Device{{Device: model.Device{ID: "d1", Name: "nas-01"}}}}}
	n := 0
	news := &News{Store: st, Settings: &Settings{Store: mem}, Publish: func(evs []model.Event) { n += len(evs) }}
	look := func(latest string, want int) {
		t.Helper()
		st.state.Updates = []model.UpdateInfo{{DeviceID: "d1", Source: "truenas", Product: "TrueNAS", Current: "25.10.0", Latest: latest}}
		news.Look(context.Background())
		if n != want {
			t.Errorf("%s: %d events, want %d", latest, n, want)
		}
	}
	look("25.10.1", 0)
	mem.ignored = map[string]updates.Ignore{"os:d1": {Always: true}}
	look("25.10.2", 0)
	mem.ignored = nil // wanted again: what is known already isn't news
	look("25.10.2", 0)
	look("25.10.3", 1)
}
