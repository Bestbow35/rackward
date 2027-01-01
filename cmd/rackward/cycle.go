package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"text/tabwriter"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/scheduler"
	"github.com/Bestbow35/rackward/internal/store"
)

func newScheduler(cfg *config.Config, st *store.Store, cs []collector.Collector, log *slog.Logger) *scheduler.Scheduler {
	return &scheduler.Scheduler{
		Collectors: cs,
		Store:      st,
		Interval:   cfg.Schedule.Collectors,
		Timeout:    cfg.Schedule.CollectorTimeout,
		GoneAfter:  cfg.Schedule.GoneAfterCycles,
		Log:        log,
		// Health is read every cycle unless the caller sets HealthEvery (serve).
		HealthRules: cfg.Health,
	}
}

func cycle(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cycle", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", defaultConfigPath(), "config file (env RACKWARD_CONFIG)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, log, ok := loadConfig(*configPath, stderr)
	if !ok {
		return 1
	}
	st, err := store.Open(ctx, cfg.Storage.Path, log)
	if err != nil {
		fmt.Fprintf(stderr, "rackward cycle: %v\n", err)
		return 1
	}
	defer func() { _ = st.Close() }()
	srcs, err := newSources(cfg, st, log)
	if err != nil {
		fmt.Fprintf(stderr, "rackward cycle: %v\n", err)
		return 1
	}
	if err := useMaskKey(cfg); err != nil {
		fmt.Fprintf(stderr, "rackward cycle: %v\n", err)
		return 1
	}
	if _, _, err := loadGear(ctx, cfg, st, log); err != nil {
		fmt.Fprintf(stderr, "rackward cycle: %v\n", err)
		return 1
	}
	sched := newScheduler(cfg, st, nil, log)
	sched.Sources = srcs.Collectors // config.yaml + sources added in the app
	c, err := sched.RunCycle(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "rackward cycle: %v\n", err)
		return 1
	}
	failed := 0
	for _, r := range c.Runs {
		state := "ok"
		if !r.OK {
			state, failed = "FAILED: "+r.Error, failed+1
		}
		fmt.Fprintf(stdout, "collector %-24s %6s  %s\n", r.Collector, r.Finished.Sub(r.Started).Round(time.Millisecond), state)
	}
	fmt.Fprintf(stdout, "%d devices present, %d links up · %d events\n", c.Devices, c.Links, len(c.Events))
	printEvents(stdout, c.Events)
	if failed > 0 {
		return 1
	}
	return 0
}

func events(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("events", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", defaultConfigPath(), "config file (env RACKWARD_CONFIG)")
	n := fs.Int("n", 50, "how many (newest first)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg, log, ok := loadConfig(*configPath, stderr)
	if !ok {
		return 1
	}
	st, err := store.Open(ctx, cfg.Storage.Path, log)
	if err != nil {
		fmt.Fprintf(stderr, "rackward events: %v\n", err)
		return 1
	}
	defer func() { _ = st.Close() }()
	evs, err := st.Events(ctx, store.EventQuery{Limit: *n})
	if err != nil {
		fmt.Fprintf(stderr, "rackward events: %v\n", err)
		return 1
	}
	printEvents(stdout, evs)
	return 0
}

func printEvents(w io.Writer, evs []model.Event) {
	if len(evs) == 0 {
		return
	}
	tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
	for _, e := range evs {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", e.TS.Local().Format("2006-01-02 15:04:05"), e.Kind, e.Summary)
	}
	_ = tw.Flush()
}
