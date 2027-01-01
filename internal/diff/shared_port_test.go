package diff

import (
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/model"
)

// After its restart a UniFi gateway had a door reader on the switch port of the hub it is
// behind, for an hour. The hub was there all along: no "link down" for its cable.
func TestCableOnSharedPortStays(t *testing.T) {
	const hub, reader = "02:00:00:00:00:02", "02:00:00:00:00:03"
	for _, tc := range []struct {
		name   string
		cabled bool // reader and hub, by hand
	}{{"cabled by hand", true}, {"not cabled", false}} {
		t.Run(tc.name, func(t *testing.T) {
			st, now := &State{}, time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
			cycle := func(onPort ...string) []model.Event {
				t.Helper()
				s := collector.NewSnapshot("u", "unifi")
				s.Devices = []model.Device{
					{Key: "sw", Kind: model.KindSwitch, Name: "sw-01", MACs: []string{"02:00:00:00:00:01"}, Source: "unifi"},
					{Key: "hub", Kind: model.KindOther, Name: "hub-01", MACs: []string{hub}, Source: "unifi"},
					{Key: "reader", Kind: model.KindOther, Name: "reader-01", MACs: []string{reader}, Source: "unifi"},
				}
				s.Interfaces = []model.Interface{{DeviceKey: "sw", Name: "Port 1", Kind: model.IfRJ45, OperUp: true, Source: "unifi"}}
				for _, m := range onPort {
					s.FDB = append(s.FDB, model.FDBEntry{DeviceKey: "sw", Port: "Port 1", MAC: m, Source: "unifi"})
				}
				now = now.Add(5 * time.Minute)
				next, evs := Diff(st, correlate.CorrelateWith([]*collector.Snapshot{s}, ManualInput(st)), Options{Now: now, GoneAfter: 2})
				st = next
				return evs
			}
			port := func() *Link {
				for i := range st.Links {
					if st.Links[i].Source == model.LinkFDB {
						return &st.Links[i]
					}
				}
				return nil
			}
			id := func(name string) string {
				for _, d := range st.Devices {
					if d.Name == name {
						return d.ID
					}
				}
				t.Fatalf("no %s", name)
				return ""
			}

			cycle(hub)
			if l := port(); l == nil || l.Status != LinkUp {
				t.Fatalf("links = %+v", st.Links)
			}
			if tc.cabled {
				a, b := model.Endpoint{DeviceID: id("reader-01")}, model.Endpoint{DeviceID: id("hub-01")}
				st.Links = append(st.Links, Link{ID: LinkID(a, b), Status: LinkUp, Link: model.Link{A: a, B: b, Source: model.LinkManual, Confidence: model.ConfManual}})
			}
			want(t, cycle(hub, reader))
			if !tc.cabled {
				want(t, cycle(hub, reader), model.EventLinkDown)
				return
			}
			for range 3 {
				want(t, cycle(hub, reader))
			}
			if l := port(); l == nil || l.Status != LinkUp || l.Missing != 0 || !l.LastSeen.Equal(now) || !strings.Contains(l.Evidence[0], "reader-01, cabled to it by hand") {
				t.Errorf("cable = %+v", l)
			}
			want(t, cycle(hub)) // alone again: the same cable
			want(t, cycle())
			want(t, cycle(), model.EventLinkDown) // unplugged
			want(t, cycle(hub, reader), model.EventLinkUp)
			if l := port(); l == nil || l.Status != LinkUp || len(st.Links) != 2 {
				t.Errorf("links = %+v", st.Links)
			}
			want(t, cycle(reader), model.EventLinkMoved) // only the reader: it took the port
		})
	}
}
