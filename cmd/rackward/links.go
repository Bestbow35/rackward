package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/model"
)

const linksUsage = `Usage: rackward links [flags]

Runs every enabled collector (in parallel, each with its own timeout),
correlates the results and prints one row per cable.

Flags:
`

func links(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("links", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, linksUsage); fs.PrintDefaults() }
	configPath := fs.String("config", defaultConfigPath(), "config file (env RACKWARD_CONFIG)")
	snapDir := fs.String("snapshots", "", "correlate snapshot JSON files (from probe or -save) in this directory instead of running collectors")
	save := fs.String("save", "", "also write each collector's snapshot as JSON into this directory")
	asJSON := fs.Bool("json", false, "print the full correlated result as JSON")
	infra := fs.Bool("infra", false, "hide links whose far end is an ordinary client")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	var snaps []*collector.Snapshot
	failed := 0
	if *snapDir != "" {
		var err error
		snaps, err = readSnapshots(*snapDir)
		if err != nil {
			fmt.Fprintf(stderr, "rackward links: %v\n", err)
			return 1
		}
	} else {
		cfg, log, ok := loadConfig(*configPath, stderr)
		if !ok {
			return 1
		}
		cs, err := collector.Build(cfg, log)
		if err != nil {
			fmt.Fprintf(stderr, "rackward links: %v\n", err)
			return 1
		}
		if len(cs) == 0 {
			fmt.Fprintln(stderr, "rackward links: no collectors enabled in", *configPath)
			return 1
		}
		start := time.Now().UTC()
		for _, r := range collector.RunAll(ctx, cs, cfg.Schedule.CollectorTimeout) {
			if r.Err != nil {
				failed++
				log.Error("collector failed", "collector", r.Collector.Name(), "took", r.Took.Round(time.Millisecond), "err", r.Err)
				continue
			}
			r.Snapshot.CollectedAt = start
			log.Info("collected", "collector", r.Collector.Name(), "took", r.Took.Round(time.Millisecond),
				"devices", len(r.Snapshot.Devices), "neighbors", len(r.Snapshot.Neighbors), "fdb", len(r.Snapshot.FDB))
			for _, w := range r.Snapshot.Warnings {
				log.Warn(w, "collector", r.Collector.Name())
			}
			snaps = append(snaps, r.Snapshot)
		}
	}
	if *save != "" {
		if err := writeSnapshots(*save, snaps); err != nil {
			fmt.Fprintf(stderr, "rackward links: %v\n", err)
			return 1
		}
	}

	res := correlate.Correlate(snaps)
	if *asJSON {
		if code := printJSON(stdout, stderr, res); code != 0 {
			return code
		}
	} else {
		printLinks(stdout, res, !*infra)
	}
	if failed > 0 {
		fmt.Fprintf(stderr, "rackward links: %d collector(s) failed; the table is incomplete\n", failed)
		return 1
	}
	return 0
}

func readSnapshots(dir string) ([]*collector.Snapshot, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s: no *.json snapshots", dir)
	}
	sort.Strings(files)
	var out []*collector.Snapshot
	for _, f := range files {
		b, err := os.ReadFile(f) //nolint:gosec // operator-chosen snapshot directory
		if err != nil {
			return nil, err
		}
		var s collector.Snapshot
		if err := json.Unmarshal(b, &s); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		out = append(out, &s)
	}
	return out, nil
}

func writeSnapshots(dir string, snaps []*collector.Snapshot) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for _, s := range snaps {
		b, err := json.MarshalIndent(s, "", "  ")
		if err != nil {
			return err
		}
		name := strings.Map(func(r rune) rune {
			if r == '/' || r == ' ' || r == '(' || r == ')' {
				return '_'
			}
			return r
		}, s.Kind+"-"+s.Collector) + ".json"
		if err := os.WriteFile(filepath.Join(dir, name), append(b, '\n'), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func isInfra(d *model.Device) bool {
	return d != nil && d.Kind != model.KindClient && !d.IsGuest()
}

func printLinks(w io.Writer, res *correlate.Result, all bool) {
	port := func(e model.Endpoint) string {
		if e.Interface == "" {
			return "?"
		}
		if i := res.Interface(e.DeviceID, e.Interface); i != nil {
			return i.Display()
		}
		return e.Interface
	}
	dev := func(id string) string {
		d := res.Device(id)
		if d == nil {
			return id
		}
		n := d.Name
		if n == "" {
			n = d.Hostname
		}
		if n == "" && len(d.MACs) > 0 {
			n = "[" + d.MACs[0] + "]"
		}
		if n == "" {
			n = id
		}
		return n
	}
	bond := func(l model.Link) string {
		if l.A.Bond == "" && l.B.Bond == "" {
			return ""
		}
		b := l.B.Bond
		if b == "" && l.B.Interface != "" {
			if i := res.Interface(l.B.DeviceID, l.B.Interface); i != nil && i.Kind == model.IfBond {
				b = i.Name
			}
		}
		return orDash(l.A.Bond) + " ↔ " + orDash(b)
	}

	tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "A DEVICE\tA PORT\tB DEVICE\tB PORT\tSOURCE\tCONF\tBOND")
	shown, hidden := 0, 0
	for _, l := range res.Links {
		if !all && (!isInfra(res.Device(l.A.DeviceID)) || !isInfra(res.Device(l.B.DeviceID))) {
			hidden++
			continue
		}
		shown++
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\t%s\n",
			dev(l.A.DeviceID), port(l.A), dev(l.B.DeviceID), port(l.B), l.Source, l.Confidence, bond(l))
	}
	_ = tw.Flush()

	infra, clients, guests := 0, 0, 0
	for i := range res.Devices {
		switch d := &res.Devices[i]; {
		case d.IsGuest():
			guests++
		case d.Kind == model.KindClient:
			clients++
		default:
			infra++
		}
	}
	fmt.Fprintf(w, "\n%d links shown", shown)
	if hidden > 0 {
		fmt.Fprintf(w, " (%d more to clients hidden by -infra)", hidden)
	}
	fmt.Fprintf(w, " · %d devices: %d infrastructure, %d clients, %d guests\n", len(res.Devices), infra, clients, guests)

	if dups := correlate.Duplicates(res); len(dups) > 0 {
		fmt.Fprintf(w, "\nPOSSIBLE DUPLICATES (%d):\n", len(dups))
		for _, d := range dups {
			fmt.Fprintln(w, "  "+d)
		}
	}
	if guests > 0 {
		byHost := map[string][]string{}
		for i := range res.Devices {
			if d := &res.Devices[i]; d.IsGuest() {
				byHost[d.ParentID] = append(byHost[d.ParentID], fmt.Sprintf("%s(%s %s)", d.Name, d.GuestKind, d.GuestID))
			}
		}
		fmt.Fprintln(w, "\nGuests (attached to their host, not physical devices):")
		hosts := make([]string, 0, len(byHost))
		for h := range byHost {
			hosts = append(hosts, h)
		}
		sort.Strings(hosts)
		for _, h := range hosts {
			sort.Strings(byHost[h])
			fmt.Fprintf(w, "  %s: %s\n", dev(h), strings.Join(byHost[h], " "))
		}
	}
	if len(res.Unresolved) > 0 {
		fmt.Fprintln(w, "\nUnresolved evidence:")
		for _, u := range res.Unresolved {
			fmt.Fprintf(w, "  %s %s [%s]: %s\n", dev(u.DeviceID), u.Port, u.Kind, u.Detail)
		}
	}
	if len(res.Notes) > 0 {
		fmt.Fprintln(w, "\nNotes:")
		for _, n := range res.Notes {
			fmt.Fprintln(w, "  "+n)
		}
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
