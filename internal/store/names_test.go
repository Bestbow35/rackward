package store

import (
	"context"
	"testing"
	"time"
)

// TestNames: a cluster app's names are services of their own, several on one port, and one removed by hand stays removed
// (decision 0143).
func TestNames(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	t0 := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	st := cycleOnce(t, s, t0)
	g := guestID(t, st, "100")
	name := func(host, target string) Discovered {
		return Discovered{DeviceID: g, Name: host, Port: 443, Protocol: "https", Kind: "http", Target: target}
	}
	both := []Discovered{name("a.example.com", "https://a.example.com/"), name("b.example.com", "https://b.example.com/"),
		{DeviceID: "dev_gone", Name: "c.example.com", Port: 443, Protocol: "https", Kind: "http", Target: "https://c.example.com/"}}
	ids, err := s.SaveNames(ctx, both, t0, 60, 5)
	if err != nil || len(ids) != 2 {
		t.Fatalf("new names %v, %v", ids, err)
	}
	// Its own port 443 is another service, before and after.
	port := []Discovered{{DeviceID: g, Name: "own port", Port: 443, Protocol: "https", Kind: "http", Target: "https://10.0.2.18/"}}
	if got, err := s.SaveDiscovered(ctx, port, t0, 60, 5); err != nil || len(got) != 1 {
		t.Fatalf("the port beside the names: %v, %v", got, err)
	}
	both[0].Target = "https://a.example.com/app"
	if again, err := s.SaveNames(ctx, both, t0.Add(time.Hour), 60, 5); err != nil || len(again) != 0 {
		t.Fatalf("again: %v, %v", again, err)
	}
	list := func() map[string]Service {
		svcs, err := s.Services(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]Service{}
		for _, v := range svcs {
			out[v.Name] = v
		}
		return out
	}
	if l := list(); len(l) != 3 || l["a.example.com"].Check.Target != "https://a.example.com/app" || l["a.example.com"].Source != ServiceName {
		t.Fatalf("services %+v", l)
	}
	if err := s.RemoveService(ctx, ids[0], t0); err != nil {
		t.Fatal(err)
	}
	if again, err := s.SaveNames(ctx, both, t0, 60, 5); err != nil || len(again) != 0 || len(list()) != 2 {
		t.Errorf("a removed name came back: %v, %v", again, err)
	}
	if _, err := s.SaveDiscovered(ctx, port, t0, 60, 5); err != nil || list()["own port"].ID == 0 {
		t.Errorf("removing a name took the port: %v", err)
	}
	if r, err := s.RemovedServices(ctx); err != nil || len(r) != 1 || r[0].Host != "a.example.com" || r[0].Port != 443 {
		t.Errorf("removed %+v, %v", r, err)
	}
	if err := s.RestoreService(ctx, g, 443, "a.example.com"); err != nil {
		t.Error(err)
	}
	if again, err := s.SaveNames(ctx, both, t0, 60, 5); err != nil || len(again) != 1 {
		t.Errorf("brought back: %v, %v", again, err)
	}
	if err := s.DropServices(ctx, []int64{ids[1]}); err != nil || list()["b.example.com"].ID != 0 {
		t.Errorf("dropped: %v", err)
	}
}
