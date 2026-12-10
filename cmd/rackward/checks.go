package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"slices"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/scheduler"
	"github.com/Bestbow35/rackward/internal/store"
)

// newCheckLoop builds the service check loop from the config (M5, decision 0011).
func newCheckLoop(cfg *config.Config, st *store.Store, log *slog.Logger) *scheduler.CheckLoop {
	sv := cfg.Services
	l := &scheduler.CheckLoop{
		Store:       st,
		Interval:    cfg.Schedule.Checks,
		Retry:       sv.Retry,
		Timeout:     sv.Timeout,
		Rescan:      sv.Rescan,
		KeepResults: cfg.Retention.CheckResults,
		KeepRollups: cfg.Retention.CheckRollups,
		Log:         log,
	}
	if sv.DiscoverOn() {
		l.Discoverer = &checks.Discoverer{Ports: probePorts(sv)}
	}
	for _, m := range sv.Manual {
		l.Manual = append(l.Manual, scheduler.ManualService{Device: m.Device, ManualService: store.ManualService{
			Name: m.Name, Kind: m.Kind, Target: m.Target, Port: manualPort(m), Expect: m.Expect, Insecure: m.Insecure,
			IntervalS: int(m.Interval / time.Second), TimeoutS: max(int(m.Timeout/time.Second), 1),
		}})
	}
	return l
}

// probePorts is the built-in list + services.extra_ports − services.skip_ports.
func probePorts(sv config.Services) []checks.Port {
	var out []checks.Port
	for _, p := range checks.DefaultPorts {
		if !slices.Contains(sv.SkipPorts, p.Port) {
			out = append(out, p)
		}
	}
	for _, p := range sv.ExtraPorts {
		if !slices.Contains(sv.SkipPorts, p) && !slices.ContainsFunc(out, func(x checks.Port) bool { return x.Port == p }) {
			out = append(out, checks.Port{Port: p})
		}
	}
	return out
}

// manualPort is the port a manual tcp/http service names (0 for icmp or none).
func manualPort(m config.ManualService) int {
	hostPort := m.Target
	if m.Kind == "http" {
		u, err := url.Parse(m.Target)
		if err != nil {
			return 0
		}
		if p := u.Port(); p != "" {
			n, _ := strconv.Atoi(p)
			return n
		}
		return map[string]int{"http": 80, "https": 443}[u.Scheme]
	}
	if m.Kind != "tcp" {
		return 0
	}
	_, p, err := net.SplitHostPort(hostPort)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(p)
	return n
}

// checksCmd: discovery on every guest (ignoring rescan), one round of every
// check, then the table. For checking M5 by hand, like `rackward cycle`.
func checksCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("checks", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", defaultConfigPath(), "config file (env RACKWARD_CONFIG)")
	noDiscover := fs.Bool("no-discover", false, "skip discovery; only run the stored checks")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, log, ok := loadConfig(*configPath, stderr)
	if !ok {
		return 1
	}
	if !cfg.Services.ChecksOn() {
		fmt.Fprintln(stderr, "rackward checks: service checks are off in the config (services.checks: false); nothing was probed")
		return 1
	}
	st, err := store.Open(ctx, cfg.Storage.Path, log)
	if err != nil {
		fmt.Fprintf(stderr, "rackward checks: %v\n", err)
		return 1
	}
	defer func() { _ = st.Close() }()
	l := newCheckLoop(cfg, st, log)
	if *noDiscover {
		l.Discoverer = nil
	}
	added, err := l.Discover(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "rackward checks: discovery: %v\n", err)
		return 1
	}
	r, err := l.RunRound(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "rackward checks: %v\n", err)
		return 1
	}
	svcs, err := st.Services(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "rackward checks: %v\n", err)
		return 1
	}
	tw := tabwriter.NewWriter(stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "DEVICE\tSERVICE\tCHECK\tSTATUS\tFAILS\tLATENCY\tDETAIL")
	for _, v := range svcs {
		lat := "-"
		if v.Check.LastLatencyMS != nil {
			lat = fmt.Sprintf("%.1f ms", *v.Check.LastLatencyMS)
		}
		target := v.Check.Kind + " " + v.Check.Target
		if v.Check.Insecure {
			target += " (cert not verified)"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", v.DeviceName, v.Name, target, v.Check.Status, v.Check.Fails, lat, v.Check.LastDetail)
	}
	_ = tw.Flush()
	fmt.Fprintf(stdout, "%d services (%d new) · ran %d checks · %d up, %d down · %d events\n",
		len(svcs), added, r.Ran, r.Up, r.Down, len(r.Events))
	printEvents(stdout, r.Events)
	return 0
}
