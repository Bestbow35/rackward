package demo_test

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/demo"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/scheduler"
	"github.com/Bestbow35/rackward/internal/store"
)

// clock is a fake time source shared by the lab and the loops.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func collect(t *testing.T, l *demo.Lab, health bool) []*collector.Snapshot {
	t.Helper()
	ctx := context.Background()
	if health {
		ctx = collector.WithHealth(ctx, nil)
	}
	var out []*collector.Snapshot
	for _, c := range l.Collectors() {
		s, err := c.Collect(ctx)
		if err != nil {
			t.Fatalf("%s: %v", c.Name(), err)
		}
		out = append(out, s)
	}
	return out
}

func linkStr(r *correlate.Result) []string {
	var out []string
	for _, l := range r.Links {
		end := func(e model.Endpoint) string {
			p := e.Interface
			if p == "" {
				p = "?"
			}
			return r.Device(e.DeviceID).Name + ":" + p
		}
		a, b := end(l.A), end(l.B)
		if b < a {
			a, b = b, a
		}
		out = append(out, fmt.Sprintf("%s %s %s %d", a, b, l.Source, l.Confidence))
	}
	sort.Strings(out)
	return out
}

// The lab correlates into one device per thing and every cable it was drawn with.
func TestTopology(t *testing.T) {
	c := &clock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	l := demo.New(c.Now)
	r := correlate.Correlate(collect(t, l, true))
	if d := correlate.Duplicates(r); len(d) > 0 {
		t.Errorf("duplicates: %v", d)
	}
	want := []string{
		"Office printer:? sw-core-01:Port 12 fdb 50", // named by the demo Pi-hole's reservation (M15)
		"ap-hall-01:Port 1 sw-core-01:Port 18 lldp 100",
		"ap-lounge-01:Port 1 sw-access-01:Port 2 lldp 100",
		"ap-office-01:Port 1 sw-core-01:Port 20 lldp 100",
		"cam-back-01:? sw-core-01:Port 5 fdb 50",
		"cam-door-01:? sw-core-01:Port 1 fdb 50",
		"cam-drive-01:? sw-core-01:Port 2 fdb 50",
		"cam-garden-01:? sw-core-01:Port 3 fdb 50",
		"desktop-01:? sw-desk-01:Port 3 fdb 50",
		"door-hub-01:? sw-core-01:Port 4 fdb 50",
		"gw-01:Port 11 sw-core-01:Port 26 lldp 100",
		"htpc-01:? sw-access-01:Port 5 fdb 50",
		"nas-01:bond0 sw-agg-01:sfp-sfpplus11 lacp 60",
		"nas-01:bond0 sw-agg-01:sfp-sfpplus12 lacp 60",
		"pve-01:eno5 sw-agg-01:sfp-sfpplus14 lldp 100",
		"pve-01:eno6 sw-agg-01:sfp-sfpplus13 lldp 100",
		"speaker-living:? sw-access-01:Port 6 fdb 50",
		"sw-access-01:Port 16 sw-core-01:Port 17 lldp 100",
		"sw-agg-01:sfp-sfpplus15 ws-01:? fdb 50", // the 10G workstation: only sw-agg-01's MAC table knows it
		"sw-agg-01:sfp-sfpplus16 sw-core-01:Port 25 lldp 100",
		"sw-core-01:Port 13 sw-desk-01:Port 1 lldp 100",
	}
	if got := linkStr(r); !slices.Equal(got, want) {
		t.Errorf("links:\n got %q\nwant %q\nnotes %v", got, want, r.Notes)
	}
	if len(r.Unresolved) > 0 {
		t.Errorf("unresolved evidence: %v", r.Unresolved)
	}
	guests := 0
	for _, d := range r.Devices {
		if d.IsGuest() {
			guests++
			if d.ParentID == "" {
				t.Errorf("guest %s has no host", d.Name)
			}
		}
	}
	// 23 Proxmox guests + 6 containers on monitor-01's Docker (M14), which merges into that LXC, + 3 apps on the NAS.
	if guests != 32 {
		t.Errorf("guests: %d, want 32", guests)
	}
	byID := map[string]string{}
	for _, d := range r.Devices {
		byID[d.ID] = d.Name
	}
	for _, d := range r.Devices {
		if d.GuestKind == model.GuestContainer && byID[d.ParentID] != "monitor-01" {
			t.Errorf("container %s runs on %q, want monitor-01", d.Name, byID[d.ParentID])
		}
		if d.Name == "monitor-01" && (d.Observed || d.GuestKind != model.GuestLXC) {
			t.Errorf("the Docker host's record took over the LXC: %+v", d)
		}
	}
	if len(r.Suggestions) != 1 {
		t.Errorf("want one unmanaged-switch suggestion (sw-core-01 Port 7), got %+v", r.Suggestions)
	}
}

// The label printer on pve-01's USB port (demo-cups) hangs off pve-01, not off the network.
func TestUSBPrinter(t *testing.T) {
	r := correlate.Correlate(collect(t, demo.New(nil), true))
	var host, printer model.Device
	for _, d := range r.Devices {
		switch d.Name {
		case "pve-01":
			host = d
		case "Label printer":
			printer = d
		}
	}
	if host.MgmtIP != "10.10.0.10" || printer.AttachedID != host.ID {
		t.Errorf("printer attached to %q, want pve-01 %q at %q", printer.AttachedID, host.ID, host.MgmtIP)
	}
	if printer.MgmtIP != "" || printer.Status != model.StatusUnknown {
		t.Errorf("printer: address %q status %q, want none and unknown", printer.MgmtIP, printer.Status)
	}
}

// Every switch and router whose model ships a hint file gets its exact faceplate.
func TestFaceplates(t *testing.T) {
	res, err := faceplate.New(faceplate.Options{})
	if err != nil {
		t.Fatal(err)
	}
	r := correlate.Correlate(collect(t, demo.New(nil), false))
	hinted := map[string]bool{"gw-01": true, "sw-core-01": true, "sw-access-01": true, "sw-agg-01": true, "sw-desk-01": true}
	for _, d := range r.Devices {
		if !hinted[d.Name] {
			continue
		}
		var live []model.Interface
		for _, i := range r.Interfaces {
			if i.DeviceID == d.ID {
				live = append(live, i)
			}
		}
		fp := res.Resolve(context.Background(), faceplate.Device{ID: d.ID, Vendor: d.Vendor, Model: d.Model, OS: d.OS}, live, false)
		if fp.Source != faceplate.SourceHint || fp.Approximate || len(fp.Extra) > 0 {
			t.Errorf("%s (%s): faceplate source %s approximate %v extra %d", d.Name, d.Model, fp.Source, fp.Approximate, len(fp.Extra))
		}
	}
}

// One full period through the real scheduler, check loop and store: every
// scripted problem produces its events, and the lab is calm again at the end.
func TestScriptThroughPipeline(t *testing.T) {
	if testing.Short() {
		t.Skip("runs a 15-minute script")
	}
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

	var kinds []string
	seen := map[string]bool{}
	note := func(evs []model.Event) {
		for _, e := range evs {
			k := string(e.Kind) + " " + e.Summary
			kinds = append(kinds, k)
			seen[string(e.Kind)] = true
		}
	}
	step := 10 * time.Second
	for i := 0; c.Now().Before(time.Date(2026, 1, 1, 12, 15, 0, 0, time.UTC)); i++ {
		if i%3 == 0 {
			cy, err := sched.RunCycle(ctx)
			if err != nil {
				t.Fatal(err)
			}
			note(cy.Events)
			if _, err := loop.Discover(ctx); err != nil {
				t.Fatal(err)
			}
		}
		r, err := loop.RunRound(ctx)
		if err != nil {
			t.Fatal(err)
		}
		note(r.Events)
		c.Add(step)
	}
	all := strings.Join(kinds, "\n")
	for _, want := range []string{
		"inventory_baseline", "service_down", "service_up", "guest_started", "guest_stopped",
		"health_degraded", "health_ok", "device_down", "device_up", "link_down", "ip_conflict", "ip_conflict_cleared", "own_blocked", "own_unblocked",
		"exposure_new", "exposure_gone", "backup_failed", "version_changed", "config_changed",
		"ups_on_battery", "ups_on_mains", "ups_low_battery", "ups_battery_ok", "wifi_roamed",
	} {
		if !seen[want] {
			t.Errorf("no %s event in one period:\n%s", want, all)
		}
	}
	for _, want := range []string{"wiki-01 · HTTP :8000 down", "build-01", "pool tank degraded", "disk sdc degraded",
		"sw-desk-01 is down", "10.10.20.31 is used by Office printer and tv-lounge",
		"Reachable from the internet: TCP 2222 → 10.10.1.22:22 (build-01 ssh)",
		"Backup failed: backup job backup-nightly on pve-01 · media-01 (ct/103) · 1 of 22 guests failed",
		"ap-hall-01: UniFi 8.0.21 → 8.0.24",
		"sw-agg-01: RouterOS configuration changed (+1 −1 lines): /interface ethernet",
		"CrowdSec blocks phone-01 (10.10.20.71)", "phone-01 moved from ap-hall-01 to ap-office-01", "phone-01 moved from ap-office-01 to ap-hall-01"} {
		if !strings.Contains(all, want) {
			t.Errorf("no event mentions %q:\n%s", want, all)
		}
	}

	if strings.Contains(all, "Label printer") {
		t.Errorf("the USB printer made an event:\n%s", all)
	}
	state, err := st.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	printers := 0
	for _, d := range state.Devices {
		if d.Name == "Label printer" && d.Present && d.AttachedID != "" {
			printers++
		}
	}
	if printers != 1 {
		t.Errorf("USB printers still attached after a period of scans: %d, want 1", printers)
	}

	svcs, err := st.Services(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(svcs) < 12 {
		t.Errorf("services discovered: %d, want ≥ 12", len(svcs))
	}
	// A quiet stretch at the start of the next period: no new events.
	note = func(evs []model.Event) {
		for _, e := range evs {
			if e.Kind != model.EventServiceUp && e.Kind != model.EventLinkUp && e.Kind != model.EventDeviceUp &&
				e.Kind != model.EventHealthOK {
				t.Errorf("unexpected event in the calm stretch: %s %s", e.Kind, e.Summary)
			}
		}
	}
	for i := 0; i < 12; i++ {
		if i%3 == 0 {
			cy, err := sched.RunCycle(ctx)
			if err != nil {
				t.Fatal(err)
			}
			note(cy.Events)
		}
		r, err := loop.RunRound(ctx)
		if err != nil {
			t.Fatal(err)
		}
		note(r.Events)
		c.Add(step)
	}
}
