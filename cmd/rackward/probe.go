package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	_ "github.com/Bestbow35/rackward/internal/collector/all" // register collector kinds
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/health"
)

// splitTarget lets the positional argument come before or after the flags.
func splitTarget(args []string) (target string, rest []string) {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		return args[0], args[1:]
	}
	return "", args
}

func defaultConfigPath() string {
	if v := os.Getenv("RACKWARD_CONFIG"); v != "" {
		return v
	}
	return "config.yaml"
}

func loadConfig(path string, stderr io.Writer) (*config.Config, *slog.Logger, bool) {
	res, err := config.Load(path)
	if err != nil {
		fmt.Fprintf(stderr, "rackward: %s: %v\n", path, err)
		return nil, nil, false
	}
	log := newLogger(res.Config.Log, stderr)
	for _, w := range res.Warnings {
		log.Warn("config: " + w)
	}
	return res.Config, log, true
}

const probeUsage = `Usage: rackward probe <collector> [flags]

<collector> is a configured instance name or a kind (` + "unifi, mikrotik, swos, proxmox" + `).
Prints the normalized snapshot as JSON.

Flags:
`

func probe(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	target, rest := splitTarget(args)
	fs := flag.NewFlagSet("probe", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, probeUsage); fs.PrintDefaults() }
	configPath := fs.String("config", defaultConfigPath(), "config file (env RACKWARD_CONFIG)")
	record := fs.String("record", "", "also save the raw responses under this directory (unscrubbed: keep it out of git)")
	replay := fs.String("replay", "", "parse raw responses from this directory instead of contacting the source; <collector> must be a kind")
	timeout := fs.Duration("timeout", 0, "overall timeout (default: schedule.collector_timeout)")
	withHealth := fs.Bool("health", true, "also read health (disks, SMART, pools, storage, backups: M7)")
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	if target == "" && fs.NArg() > 0 {
		target = fs.Arg(0)
	}
	if target == "" {
		fs.Usage()
		return 2
	}

	if *replay != "" {
		parse, ok := collector.ParserFor(target)
		if !ok {
			fmt.Fprintf(stderr, "rackward probe: -replay needs a collector kind (%s), got %q\n", strings.Join(collector.Kinds(), ", "), target)
			return 2
		}
		raw, err := collector.ReadRaw(*replay)
		if err != nil {
			fmt.Fprintf(stderr, "rackward probe: %v\n", err)
			return 1
		}
		snap, err := parse(target, raw)
		if err != nil {
			fmt.Fprintf(stderr, "rackward probe: %v\n", err)
			return 1
		}
		return printJSON(stdout, stderr, snap)
	}

	cfg, log, ok := loadConfig(*configPath, stderr)
	if !ok {
		return 1
	}
	all, err := collector.Build(only(cfg, target), log)
	if err != nil {
		fmt.Fprintf(stderr, "rackward probe: %v\n", err)
		return 1
	}
	var picked []collector.Collector
	for _, c := range all {
		if c.Name() == target || c.Kind() == target {
			picked = append(picked, c)
		}
	}
	switch {
	case len(picked) == 0:
		var names []string
		for _, c := range all {
			names = append(names, c.Name()+" ("+c.Kind()+")")
		}
		fmt.Fprintf(stderr, "rackward probe: no enabled collector named or of kind %q; enabled: %s\n", target, strings.Join(names, ", "))
		return 2
	case len(picked) > 1:
		fmt.Fprintf(stderr, "rackward probe: %d enabled %s collectors; name one\n", len(picked), target)
		return 2
	}
	c := picked[0]
	d := *timeout
	if d == 0 {
		d = cfg.Schedule.CollectorTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	if *withHealth {
		cctx = collector.WithHealth(cctx, nil)
	}

	start := time.Now()
	var snap *collector.Snapshot
	if f, ok := c.(collector.Fetcher); ok && *record != "" {
		raw, err := f.Fetch(cctx)
		if err != nil {
			fmt.Fprintf(stderr, "rackward probe %s: %v\n", c.Name(), err)
			return 1
		}
		if err := collector.WriteRaw(*record, raw); err != nil {
			fmt.Fprintf(stderr, "rackward probe: record: %v\n", err)
			return 1
		}
		log.Info("recorded raw responses", "dir", *record, "files", len(raw))
		snap, err = f.Parse(raw)
		if err != nil {
			fmt.Fprintf(stderr, "rackward probe %s: %v\n", c.Name(), err)
			return 1
		}
	} else {
		snap, err = c.Collect(cctx)
		if err != nil {
			fmt.Fprintf(stderr, "rackward probe %s: %v\n", c.Name(), err)
			return 1
		}
	}
	snap.CollectedAt = start.UTC()
	snap.Sort()
	health.Grade(snap.Health, cfg.Health, start)
	log.Info("probe done", "collector", c.Name(), "took", time.Since(start).Round(time.Millisecond),
		"devices", len(snap.Devices), "interfaces", len(snap.Interfaces), "neighbors", len(snap.Neighbors),
		"fdb", len(snap.FDB), "guests", len(snap.Guests), "health", len(snap.Health), "warnings", len(snap.Warnings))
	return printJSON(stdout, stderr, snap)
}

// only keeps the collector entries named target, or all entries of kind
// target, so probe doesn't build (and log about) unrelated collectors.
func only(cfg *config.Config, target string) *config.Config {
	c := *cfg
	cs := &c.Collectors
	keep := func(kind, name string) bool { return kind == target || name == target }
	cs.UniFi = filter(cs.UniFi, func(x config.UniFi) bool { return keep("unifi", x.Name) })
	cs.Omada = filter(cs.Omada, func(x config.Omada) bool { return keep("omada", x.Name) })
	cs.MikroTik = filter(cs.MikroTik, func(x config.MikroTik) bool { return keep("mikrotik", x.Name) })
	cs.SwOS = filter(cs.SwOS, func(x config.SwOS) bool { return keep("swos", x.Name) })
	cs.EasySmart = filter(cs.EasySmart, func(x config.EasySmart) bool { return keep("tplink_easysmart", x.Name) })
	cs.CUPS = filter(cs.CUPS, func(x config.CUPS) bool { return keep("cups", x.Name) })
	cs.Proxmox = filter(cs.Proxmox, func(x config.Proxmox) bool { return keep("proxmox", x.Name) })
	cs.TrueNAS = filter(cs.TrueNAS, func(x config.TrueNAS) bool { return keep("truenas", x.Name) })
	cs.Unraid = filter(cs.Unraid, func(x config.Unraid) bool { return keep("unraid", x.Name) })
	cs.Synology = filter(cs.Synology, func(x config.Synology) bool { return keep("synology", x.Name) })
	cs.QNAP = filter(cs.QNAP, func(x config.QNAP) bool { return keep("qnap", x.Name) })
	cs.UniFiDrive = filter(cs.UniFiDrive, func(x config.UniFiDrive) bool { return keep("unifi_drive", x.Name) })
	cs.MSA = filter(cs.MSA, func(x config.MSA) bool { return keep("msa", x.Name) })
	cs.Storwize = filter(cs.Storwize, func(x config.Storwize) bool { return keep("storwize", x.Name) })
	cs.ILO = filter(cs.ILO, func(x config.ILO) bool { return keep("ilo", x.Name) })
	cs.Docker = filter(cs.Docker, func(x config.Docker) bool { return keep("docker", x.Name) })
	cs.SNMP = filter(cs.SNMP, func(x config.SNMP) bool { return keep("snmp", x.Name) })
	cs.Caddy = filter(cs.Caddy, func(x config.Caddy) bool { return keep("caddy", x.Name) })
	cs.NPM = filter(cs.NPM, func(x config.NPM) bool { return keep("npm", x.Name) })
	cs.Traefik = filter(cs.Traefik, func(x config.Traefik) bool { return keep("traefik", x.Name) })
	cs.Cloudflare = filter(cs.Cloudflare, func(x config.Cloudflare) bool { return keep("cloudflare", x.Name) })
	cs.OpenWrt = filter(cs.OpenWrt, func(x config.OpenWrt) bool { return keep("openwrt", x.Name) })
	cs.OPNsense = filter(cs.OPNsense, func(x config.OPNsense) bool { return keep("opnsense", x.Name) })
	cs.PfSense = filter(cs.PfSense, func(x config.PfSense) bool { return keep("pfsense", x.Name) })
	cs.FritzBox = filter(cs.FritzBox, func(x config.FritzBox) bool { return keep("fritzbox", x.Name) })
	cs.Kubernetes = filter(cs.Kubernetes, func(x config.Kubernetes) bool { return keep("kubernetes", x.Name) })
	cs.EdgeOS = filter(cs.EdgeOS, func(x config.EdgeOS) bool { return keep("edgeos", x.Name) })
	cs.GenieACS = filter(cs.GenieACS, func(x config.GenieACS) bool { return keep("genieacs", x.Name) })
	cs.Velop = filter(cs.Velop, func(x config.Velop) bool { return keep("velop", x.Name) })
	cs.Portainer = filter(cs.Portainer, func(x config.Portainer) bool { return keep("portainer", x.Name) })
	dm := func(kind string) func(config.DockerManager) bool {
		return func(x config.DockerManager) bool { return keep(kind, x.Name) }
	}
	cs.Komodo, cs.Arcane, cs.Dockhand = filter(cs.Komodo, dm("komodo")), filter(cs.Arcane, dm("arcane")), filter(cs.Dockhand, dm("dockhand"))
	cs.CrowdSec = filter(cs.CrowdSec, func(x config.CrowdSec) bool { return keep("crowdsec", x.Name) })
	cs.Headscale = filter(cs.Headscale, func(x config.Headscale) bool { return keep("headscale", x.Name) })
	cs.NetBird = filter(cs.NetBird, func(x config.NetBird) bool { return keep("netbird", x.Name) })
	cs.Pangolin = filter(cs.Pangolin, func(x config.Pangolin) bool { return keep("pangolin", x.Name) })
	cs.Pihole = filter(cs.Pihole, func(x config.Pihole) bool { return keep("pihole", x.Name) })
	cs.AdGuard = filter(cs.AdGuard, func(x config.AdGuard) bool { return keep("adguard", x.Name) })
	cs.Technitium = filter(cs.Technitium, func(x config.Technitium) bool { return keep("technitium", x.Name) })
	cs.TelltaleDNS = filter(cs.TelltaleDNS, func(x config.TelltaleDNS) bool { return keep("telltaledns", x.Name) })
	cs.Kea = filter(cs.Kea, func(x config.Kea) bool { return keep("kea", x.Name) })
	cs.PBS = filter(cs.PBS, func(x config.PBS) bool { return keep("pbs", x.Name) })
	cs.BackupStatus = filter(cs.BackupStatus, func(x config.BackupStatus) bool { return keep("backup_status", x.Name) })
	app := func(kind string) func(config.BackupApp) bool {
		return func(x config.BackupApp) bool { return keep(kind, x.Name) }
	}
	cs.Duplicati, cs.Kopia = filter(cs.Duplicati, app("duplicati")), filter(cs.Kopia, app("kopia"))
	cs.Backrest, cs.UrBackup = filter(cs.Backrest, app("backrest")), filter(cs.UrBackup, app("urbackup"))
	cs.Zerobyte = filter(cs.Zerobyte, func(x config.Zerobyte) bool { return keep("zerobyte", x.Name) })
	cs.Healthchecks = filter(cs.Healthchecks, func(x config.Healthchecks) bool { return keep("healthchecks", x.Name) })
	return &c
}

func filter[T any](xs []T, ok func(T) bool) []T {
	var out []T
	for _, x := range xs {
		if ok(x) {
			out = append(out, x)
		}
	}
	return out
}

func printJSON(stdout, stderr io.Writer, v any) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fmt.Fprintf(stderr, "rackward: %v\n", err)
		return 1
	}
	return 0
}
