package demo_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/api"
	"github.com/Bestbow35/rackward/internal/assets"
	"github.com/Bestbow35/rackward/internal/demo"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/qr"
	"github.com/Bestbow35/rackward/internal/scheduler"
	"github.com/Bestbow35/rackward/internal/store"
)

// M24's Done-when on the demo: a device label's QR code opens that device's
// page; the lab's total cost and warranties are listed; a warranty ending soon
// is announced once.
func TestAssetsAndLabels(t *testing.T) {
	ctx := context.Background()
	log := slog.New(slog.DiscardHandler)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "demo.db"), log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg, err := demo.Config(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	l := demo.New(c.Now)
	sched := &scheduler.Scheduler{Collectors: l.Collectors(), Store: st, Interval: cfg.Schedule.Collectors,
		Timeout: cfg.Schedule.CollectorTimeout, GoneAfter: cfg.Schedule.GoneAfterCycles, HealthEvery: cfg.Schedule.Health,
		HealthRules: cfg.Health, Log: log, Now: c.Now}
	if _, err := sched.RunCycle(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := demo.SeedAssets(ctx, st, now); err != nil {
		t.Fatal(err)
	}
	if err := demo.SeedAssets(ctx, st, now); err != nil { // once only
		t.Fatal(err)
	}
	list, err := st.Assets(ctx)
	if err != nil || len(list) != len(demo.Assets) {
		t.Fatalf("seeded %d of %d: %v", len(list), len(demo.Assets), err)
	}

	// Warranties ending within 30 days: gw-01 (30) and sw-core-01 (17), once.
	var told []model.Event
	w := &assets.Watch{Store: st, Publish: func(e []model.Event) { told = append(told, e...) }}
	for range 2 {
		if _, err := w.Check(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var summaries []string
	for _, e := range told {
		summaries = append(summaries, e.Summary)
	}
	slices.Sort(summaries)
	if len(told) != 2 || !strings.HasPrefix(summaries[0], "gw-01: warranty ends in 30 days") ||
		!strings.HasPrefix(summaries[1], "sw-core-01: warranty ends in 17 days") {
		t.Errorf("warranty_ending: %q", summaries)
	}

	srv := httptest.NewServer(api.New(api.Deps{Log: log, Store: st, Data: st, Auth: api.AuthConfig{Mode: api.AuthNone},
		Power: api.PowerSetup{Currency: "EUR"}}))
	t.Cleanup(srv.Close)
	get := func(method, path, body string) (*http.Response, []byte) {
		req, _ := http.NewRequestWithContext(ctx, method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		cl := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}

	// The lab's total cost and its warranties.
	_, b := get(http.MethodGet, "/api/assets", "")
	var rep api.AssetsReport
	if err := json.Unmarshal(b, &rep); err != nil {
		t.Fatal(err)
	}
	var want int64
	for _, a := range demo.Assets {
		if a.Status != store.AssetRetired {
			want += a.Cents * int64(max(a.Quantity, 1))
		}
	}
	if rep.Totals.Owned.Cents != want || rep.Totals.Owned.Unpriced != 0 || rep.Totals.Retired.Count != 1 || rep.Currency != "EUR" {
		t.Errorf("totals %+v (want %d owned)", rep.Totals, want)
	}
	byID := map[int64]string{}
	for _, it := range rep.Items {
		byID[it.ID] = it.Name
	}
	if len(rep.Warranties) < 10 || byID[rep.Warranties[0]] != "sw-desk-01" || byID[rep.Warranties[1]] != "sw-core-01" {
		t.Errorf("warranties, soonest first: %v", rep.Warranties)
	}
	if rep.Counts.WarrantyEnding != 2 || rep.Counts.WarrantyEnded != 1 || len(rep.Bins) != 3 {
		t.Errorf("counts %+v bins %d", rep.Counts, len(rep.Bins))
	}

	// sw-core-01's label: its QR code holds the short link, which opens its page.
	var core string
	for _, it := range rep.Items {
		if it.Name == "sw-core-01" {
			core = it.DeviceID
		}
	}
	_, b = get(http.MethodPost, "/api/labels", `{"size":"dk-11201","base":"`+srv.URL+`","devices":["`+core+`"]}`)
	var out struct {
		Labels []struct {
			QR struct {
				Link string
				Rows []string
			}
			Lines []struct{ Text string }
		}
	}
	if err := json.Unmarshal(b, &out); err != nil || len(out.Labels) != 1 {
		t.Fatalf("labels %s %v", b, err)
	}
	lb := out.Labels[0]
	if lb.QR.Link != srv.URL+"/d/"+core || lb.Lines[0].Text != "sw-core-01" {
		t.Fatalf("label %+v", lb)
	}
	sym, err := qr.Encode(lb.QR.Link)
	if err != nil || !slices.Equal(sym.Rows(), lb.QR.Rows) {
		t.Errorf("the QR code doesn't hold its link")
	}
	resp, _ := get(http.MethodGet, strings.TrimPrefix(lb.QR.Link, srv.URL), "")
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/#/device/"+core {
		t.Errorf("scan → %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, b = get(http.MethodPost, "/api/labels.pdf", `{"size":"dk-11201","base":"`+srv.URL+`","devices":["`+core+`"]}`)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(string(b), "%PDF") {
		t.Errorf("pdf %d", resp.StatusCode)
	}
}
