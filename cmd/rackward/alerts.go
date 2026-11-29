package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Bestbow35/rackward/internal/alert"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/store"
)

// newAlertLoop builds the alert engine from alerts.* (M6, decision 0013).
// Every target's service must be one shoutrrr knows; errors never show URLs.
func newAlertLoop(cfg *config.Config, st *store.Store, log *slog.Logger) (*alert.Loop, error) {
	targets := map[string]string{}
	for name, u := range cfg.Alerts.Targets {
		if strings.TrimSpace(u) == "" {
			log.Warn("alerts: target has no URL (its env var is empty?); it is skipped", "target", name)
			continue
		}
		if err := alert.ValidateURL(u); err != nil {
			return nil, fmt.Errorf("alerts.targets.%s: %w", name, err)
		}
		targets[name] = u
	}
	return &alert.Loop{
		Store:        st,
		Rules:        alert.RulesFromConfig(cfg.Alerts),
		Targets:      targets,
		GroupWait:    cfg.Alerts.GroupWait,
		RecoveryWait: cfg.Alerts.RecoveryWait,
		// A fresh cycle can take the slowest collector's timeout.
		CycleWait: cfg.Schedule.CollectorTimeout + 45*time.Second,
		BaseURL:   cfg.Server.BaseURL,
		Log:       log,
	}, nil
}

const alertsUsage = `Usage: rackward alerts [list] [flags]
       rackward alerts test <target> [flags]

list   recent incidents (one per root cause) and what was sent for them
test   send a test message to a target from alerts.targets

Flags:
`

func alertsCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	sub := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("alerts", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, alertsUsage); fs.PrintDefaults() }
	configPath := fs.String("config", defaultConfigPath(), "config file (env RACKWARD_CONFIG)")
	n := fs.Int("n", 20, "list: how many incidents (newest first)")
	var target string
	if sub == "test" && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		target, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if sub == "test" && target == "" && fs.NArg() > 0 {
		target = fs.Arg(0)
	}
	if sub != "list" && sub != "test" {
		fs.Usage()
		return 2
	}
	cfg, log, ok := loadConfig(*configPath, stderr)
	if !ok {
		return 1
	}
	st, err := store.Open(ctx, cfg.Storage.Path, log)
	if err != nil {
		fmt.Fprintf(stderr, "rackward alerts: %v\n", err)
		return 1
	}
	defer func() { _ = st.Close() }()

	if sub == "test" {
		if target == "" {
			fmt.Fprintln(stderr, "rackward alerts test: name a target from alerts.targets")
			return 2
		}
		l, err := newAlertLoop(cfg, st, log)
		if err != nil {
			fmt.Fprintf(stderr, "rackward alerts: %v\n", err)
			return 1
		}
		if err := l.Test(ctx, target); err != nil {
			fmt.Fprintf(stderr, "rackward alerts test: %s: %v\n", target, err)
			return 1
		}
		fmt.Fprintf(stdout, "sent a test message to %s\n", target)
		return 0
	}

	list, err := st.Incidents(ctx, store.IncidentQuery{Limit: *n})
	if err != nil {
		fmt.Fprintf(stderr, "rackward alerts: %v\n", err)
		return 1
	}
	tw := tabwriter.NewWriter(stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tOPENED\tSTATE\tTITLE\tALERTS\tSENT")
	for _, in := range list {
		sent := []string{}
		for _, x := range in.Notifications {
			if x.State == store.NotifySent {
				sent = append(sent, x.Kind+"→"+x.Target)
			}
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%d\t%s\n", in.ID, in.OpenedAt.Local().Format("2006-01-02 15:04:05"), in.State,
			in.Title, len(in.Alerts), strings.Join(sent, " "))
	}
	_ = tw.Flush()
	return 0
}
