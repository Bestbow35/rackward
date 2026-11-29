package demo_test

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/alert"
	"github.com/Bestbow35/rackward/internal/demo"
	"github.com/Bestbow35/rackward/internal/drdoc"
	"github.com/Bestbow35/rackward/internal/scheduler"
	"github.com/Bestbow35/rackward/internal/store"
)

// M22's Done-when on the demo: the core switch's blast radius lists every
// service behind it, and the DR document exports as Markdown and PDF.
func TestBlastRadiusAndDRDoc(t *testing.T) {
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
	loop := &scheduler.CheckLoop{Store: st, Interval: cfg.Schedule.Checks, Retry: cfg.Services.Retry,
		Timeout: cfg.Services.Timeout, Discoverer: l, RunCheck: l.RunCheck, Rescan: time.Hour, Log: log, Now: c.Now}
	for range 2 {
		if _, err := sched.RunCycle(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := loop.Discover(ctx); err != nil {
			t.Fatal(err)
		}
		c.Add(30 * time.Second)
	}
	if err := demo.SeedPower(ctx, st); err != nil {
		t.Fatal(err)
	}
	if err := demo.SeedNotes(ctx, st, c.Now()); err != nil {
		t.Fatal(err)
	}
	if err := demo.SeedNotes(ctx, st, c.Now()); err != nil { // once only
		t.Fatal(err)
	}

	state, err := st.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	svcs, err := st.Services(ctx)
	if err != nil {
		t.Fatal(err)
	}
	med, err := st.LoadMedia(ctx)
	if err != nil {
		t.Fatal(err)
	}
	g := alert.NewGraph(state, svcs, med, c.Now())
	byName := map[string]string{}
	for _, d := range state.Devices {
		byName[d.Name] = d.ID
	}
	core := byName["sw-core-01"]
	if core == "" {
		t.Fatal("no sw-core-01 in the demo")
	}
	im := g.Impact(alert.DeviceKey(core))
	listed := map[int64]bool{}
	for _, v := range im.Services {
		listed[v.ID] = true
	}
	// Every service not on the gateway (the core switch's only way out) is
	// behind the core switch in the demo.
	gw := byName["gw-01"]
	behind := 0
	for _, v := range svcs {
		if v.DeviceID == gw || v.DeviceID == "" {
			continue
		}
		behind++
		if !listed[v.ID] {
			t.Errorf("service %s on %s not in the core switch's blast radius", v.Name, v.DeviceName)
		}
	}
	if behind < 12 || len(im.Services) != behind {
		t.Errorf("blast radius lists %d services, %d are behind the core switch", len(im.Services), behind)
	}
	names := map[string]bool{}
	for _, d := range im.Devices {
		names[d.Name] = true
	}
	for _, want := range []string{"sw-agg-01", "pve-01", "nas-01", "wiki-01"} {
		if !names[want] {
			t.Errorf("%s not in the core switch's blast radius %v", want, names)
		}
	}

	in, err := drdoc.Load(ctx, st, drdoc.Options{Now: c.Now(), Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	doc := drdoc.Build(in)
	for _, want := range []string{"### gw-01", "### sw-core-01", "### pve-01", "### nas-01", "Runbook: Power cut: bringing the lab back",
		"Password manager › Lab › switches", "**Guests on pve-01**", "## Services to check", "**Power**: ups-01, plug-desk, pdu-01."} {
		if !strings.Contains(doc.Markdown, want) {
			t.Errorf("DR doc has no %q", want)
		}
	}
	pdf, err := drdoc.PDF(doc.Markdown, doc.Title, doc.GeneratedAt)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Errorf("PDF: %v", err)
	}
}
