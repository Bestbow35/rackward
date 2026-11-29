package main

import (
	"flag"
	"fmt"
	"io"
	"log/slog"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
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
	for _, w := range res.Warnings {
		fmt.Fprintf(stdout, "warning %s\n", w)
	}
	return 0
}
