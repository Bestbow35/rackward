package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// checkConfig validates a config file the way serve reads it and prints what
// install.sh needs to know, one "key value" line each (M9).
func checkConfig(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check-config", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", defaultConfigPath(), "path to config file (env RACKWARD_CONFIG)")
	ready := fs.Bool("ready", false, "also fail when serve would refuse to start")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	res, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(stderr, "rackward: %s: %v\n", *configPath, err)
		return 1
	}
	c := res.Config
	if *ready {
		if err := c.RequireAuthReady(); err != nil {
			fmt.Fprintf(stderr, "rackward: %s: %v\n", *configPath, err)
			return 1
		}
	}
	fmt.Fprintf(stdout, "ok %s\n", *configPath)
	fmt.Fprintf(stdout, "auth %s\n", c.Server.Auth)
	if c.Server.Auth == config.AuthPassword {
		state := "set"
		if c.Server.AdminPasswordHash == "" {
			state = "missing" // the first visit to the UI creates the account (0027)
		}
		fmt.Fprintf(stdout, "password %s\n", state)
	}
	fmt.Fprintf(stdout, "listen %s\n", c.Server.Listen)
	fmt.Fprintf(stdout, "storage %s\n", c.Storage.Path)
	cs, err := collector.Build(c, slog.New(slog.DiscardHandler))
	if err != nil {
		fmt.Fprintf(stderr, "rackward: %s: collectors: %v\n", *configPath, err)
		return 1
	}
	fmt.Fprintf(stdout, "sources %d\n", len(cs))
	checksState := "on"
	if !c.Services.ChecksOn() {
		checksState = "off" // services.checks: false (M30); a warning below says what that means
	}
	fmt.Fprintf(stdout, "checks %s\n", checksState)
	for _, w := range res.Warnings {
		fmt.Fprintf(stdout, "warning %s\n", w)
	}
	reportInternetWidgets(c.Storage.Path, stdout)
	return 0
}

// reportInternetWidgets prints M34's switch (a UI setting, so it's read from
// the database without changing it) and what it would let Home call.
func reportInternetWidgets(db string, stdout io.Writer) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	state := "off"
	v, err := store.UISettingOf(ctx, db, widgets.SettingInternet)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		state = "off (no database yet)"
	case err != nil:
		state = "unknown (" + err.Error() + ")"
	case v == "1":
		state = "on"
	}
	fmt.Fprintf(stdout, "internet_widgets %s\n", state)
	var calls []string
	for _, s := range widgets.InternetServices() {
		calls = append(calls, s.Slug+"="+strings.Join(s.Calls, "+"))
	}
	fmt.Fprintf(stdout, "internet_widget_calls %s\n", strings.Join(calls, ","))
}
