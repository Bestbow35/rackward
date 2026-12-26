package media

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// botLab is a host with a VM on it, where a bot runs.
func botLab(host, vm model.Status) Inventory {
	return Inventory{State: &diff.State{Devices: []diff.Device{
		{Device: model.Device{ID: "dev_host", Name: "pve-01", Kind: model.KindServer, Status: host}, Present: true},
		{Device: model.Device{ID: "dev_vm", Name: "bot-01", Kind: model.KindServer, GuestKind: model.GuestVM, ParentID: "dev_host", Status: vm}, Present: true},
	}}}
}

// bots reads custom apps beside a Seerr that isn't asked anything, and builds on what was there before.
func bots(t *testing.T, prev *store.MediaState, inv Inventory, apps ...*AppState) (*store.MediaState, []model.Event) {
	t.Helper()
	s := &Snapshot{At: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC), p: &parsed{}}
	s.Apps = append(apps, &AppState{Name: "seerr", Kind: "seerr", Up: true, TakesRequests: true})
	return Build(s, prev, inv, Options{})
}

func bot(runsOn, sendsTo string) *AppState {
	return &AppState{Name: "Discord bot", Kind: config.MediaCustom, Up: true, RunsOn: runsOn, SendsTo: sendsTo}
}

// TestCustomAppState: a custom app without an address is up or down with what it runs on (decision 0134).
func TestCustomAppState(t *testing.T) {
	const up, down = model.StatusUp, model.StatusDown
	for name, c := range map[string]struct {
		inv               Inventory
		on                string
		status, says      string
		unchecked, warned bool
		device            string
	}{
		"its VM runs":           {botLab(up, up), "dev_vm", "up", "", false, false, "dev_vm"},
		"by name, as in config": {botLab(up, up), "BOT-01", "up", "", false, false, "dev_vm"},
		"its VM is stopped":     {botLab(up, down), "dev_vm", "down", "its VM, bot-01, is stopped", false, false, "dev_vm"},
		"the host is down":      {botLab(down, up), "dev_vm", "down", "pve-01, which bot-01 is on, is down", false, false, "dev_vm"},
		"nobody knows":          {botLab(up, model.StatusUnknown), "dev_vm", "up", "", true, false, "dev_vm"},
		"nothing chosen":        {botLab(up, up), "", "up", "", true, false, ""},
		"it is gone":            {botLab(up, up), "dev_old", "up", "", true, true, ""},
		"before the first scan": {Inventory{}, "dev_vm", "up", "", true, false, ""},
	} {
		st, _ := bots(t, nil, c.inv, bot(c.on, "seerr"))
		a := st.Apps[0]
		warned := false
		for _, i := range a.Issues {
			warned = warned || i.Level == "warning"
		}
		if a.Status != c.status || a.Error != c.says || a.Unchecked != c.unchecked || a.DeviceID != c.device || warned != c.warned {
			t.Errorf("%s: %+v", name, a)
		}
	}
}

// TestCustomAppEvents: one event when its VM stops, at once, and one when it is back; none when it can't be told any more.
func TestCustomAppEvents(t *testing.T) {
	on, _ := bots(t, nil, botLab(model.StatusUp, model.StatusUp), bot("dev_vm", ""))
	off, evs := bots(t, on, botLab(model.StatusUp, model.StatusDown), bot("dev_vm", ""))
	if len(evs) != 1 || evs[0].Kind != model.EventMediaStageDown || evs[0].Summary != "Discord bot is down: its VM, bot-01, is stopped" || evs[0].DeviceID != "dev_vm" {
		t.Fatalf("stopped: %+v", evs)
	}
	if _, evs = bots(t, off, botLab(model.StatusUp, model.StatusUp), bot("dev_vm", "")); len(evs) != 1 || evs[0].Kind != model.EventMediaStageUp {
		t.Fatalf("back: %+v", evs)
	}
	lost, evs := bots(t, off, botLab(model.StatusUp, model.StatusUp), bot("dev_old", ""))
	if len(evs) != 0 || !lost.Apps[0].Unchecked {
		t.Fatalf("not known any more is not news: %+v", evs)
	}
	if _, evs = bots(t, lost, botLab(model.StatusUp, model.StatusUp), bot("dev_vm", "")); len(evs) != 0 {
		t.Fatalf("known again: %+v", evs)
	}
}

func TestCustomAppEdges(t *testing.T) {
	inv := botLab(model.StatusUp, model.StatusUp)
	edge := func(apps ...*AppState) string {
		st, _ := bots(t, nil, inv, apps...)
		var out []string
		for _, e := range st.Edges {
			out = append(out, e.From+">"+e.To+":"+e.Role)
		}
		return strings.Join(out, " ")
	}
	tofa := &AppState{Name: "tofa", Kind: "tofa", Up: true, TakesRequests: true}
	for want, got := range map[string]string{
		"Discord bot>seerr:requests": edge(bot("", "")), // the only one there is
		"Discord bot>tofa:requests":  edge(bot("", "tofa"), tofa),
		"":                           edge(bot("", ""), tofa), // two, and none chosen
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	st, _ := bots(t, nil, inv, bot("dev_vm", "gone"))
	if len(st.Edges) != 0 || !strings.Contains(st.Apps[0].Issues[0].Message, "gone") {
		t.Fatalf("sends to an app that was removed: %+v", st.Apps[0])
	}
}

// TestCustomAppAddress: with an address, any answer below 500 will do, and no key or login is sent.
func TestCustomAppAddress(t *testing.T) {
	code := http.StatusUnauthorized
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("X-Api-Key") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("%s with %v", r.Method, r.Header)
		}
		w.WriteHeader(code)
	}))
	defer srv.Close()
	c, _, _ := newCatalog(t)
	ctx := context.Background()
	in := AppInput{Kind: config.MediaCustom, URL: srv.URL}
	if r := c.Test(ctx, in); !r.OK {
		t.Fatalf("a login page is an answer: %+v", r)
	}
	code = http.StatusBadGateway
	if r := c.Test(ctx, in); r.OK {
		t.Fatalf("a proxy without its app is none: %+v", r)
	}
	if r := c.Test(ctx, AppInput{Kind: config.MediaCustom}); r.OK || !strings.Contains(r.Error, "no address") {
		t.Fatalf("nothing to test: %+v", r)
	}
}

func TestCustomAppCatalog(t *testing.T) {
	ctx := context.Background()
	c, _, _ := newCatalog(t)
	if err := c.Add(ctx, AppInput{Name: "Discord bot", Kind: config.MediaCustom, RunsOn: ptr("dev_vm"), SendsTo: ptr("seerr")}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []AppInput{
		{Name: "a", Kind: config.MediaCustom, APIKey: ptr("k")},
		{Name: "b", Kind: config.MediaCustom, SendsTo: ptr("B")},
		{Name: "c", Kind: "flaresolverr", URL: "http://10.0.0.5:8191", RunsOn: ptr("dev_vm")},
		{Name: "d", Kind: "flaresolverr"},
	} {
		var inv *ErrInvalid
		if err := c.Add(ctx, bad); !errors.As(err, &inv) {
			t.Errorf("%s was taken: %v", bad.Name, err)
		}
	}
	get := func() AppInfo {
		t.Helper()
		l, err := c.List(ctx)
		if err != nil || len(l) != 1 {
			t.Fatalf("%v %v", l, err)
		}
		return l[0]
	}
	// Turned off: what isn't given stays.
	if err := c.Update(ctx, "Discord bot", AppInput{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if a := get(); a.Enabled || a.RunsOn != "dev_vm" || a.SendsTo != "seerr" || a.NeedsKey {
		t.Fatalf("%+v", a)
	}
	// An address given and taken away again.
	for _, u := range []string{"http://10.0.0.9:3000", ""} {
		if err := c.Update(ctx, "Discord bot", AppInput{URL: u, RunsOn: ptr(""), Enabled: ptr(true)}); err != nil {
			t.Fatal(err)
		}
		if a := get(); a.URL != u || a.RunsOn != "" || a.SendsTo != "seerr" {
			t.Fatalf("%+v", a)
		}
	}
	srcs, err := c.Sources(ctx)
	if err != nil || len(srcs) != 1 || srcs[0].SendsTo != "seerr" {
		t.Fatalf("%v %v", srcs, err)
	}
	f, err := NewFetcher(srcs, time.Second, 1, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := f.Fetch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Parse(raw)
	if err != nil || !s.Apps[0].Up || s.Apps[0].SendsTo != "seerr" {
		t.Fatalf("%+v %v", s.Apps[0], err)
	}
}
