// Info widget "resources", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/components/widgets/resources/*.jsx and src/pages/api/widgets/resources.js. Homepage is licensed under the
// GNU GPL v3.0; this is a changed version: rewritten in Go, reading Linux's /proc and /sys directly instead of the
// systeminformation library (sysstats_linux.go).

package widgets

import (
	"context"
	"fmt"
	"strings"
)

// maxResourceDisks caps the mount points one resources widget shows.
const maxResourceDisks = 4

// resourceDisks is the widget's mount points, in order.
func resourceDisks(c *Conf) []string {
	var out []string
	for _, p := range strings.Split(defaultStr(c.In("disk"), "/"), ",") {
		if p = strings.TrimSpace(p); p != "" && len(out) < maxResourceDisks {
			out = append(out, p)
		}
	}
	return out
}

// tempField shows degrees Celsius, or Fahrenheit as text when asked.
func tempValue(c float64, conf *Conf) any {
	if conf.In("units") == "imperial" {
		return Labeled{Format: FText, Value: fmt.Sprintf("%.0f °F", c*9/5+32)}
	}
	return c
}

func init() {
	adapter := AdapterFunc(func(ctx context.Context, _ *Client, conf *Conf, _ []string) (Docs, error) {
		m, err := sysStats(ctx, resourceDisks(conf), strings.TrimSpace(conf.In("network")))
		if err != nil {
			return nil, err
		}
		return Docs{"sys": m}, nil
	})
	sys := []string{"sys"}
	fields := []Field{
		{Key: "cpu", Label: "CPU", Format: FPercent, Default: true, From: sys, Path: "cpu"},
		{Key: "load", Label: "Load", Format: FNumber, From: sys, Path: "load1"},
		{Key: "memory", Label: "Memory", Format: FPercent, Default: true, From: sys, Value: func(d Docs, _ *Conf) (any, error) {
			t, err := getNum(d, "sys", "mem_total")
			if err != nil || t <= 0 {
				return nil, errorText("no memory total")
			}
			u, _ := getNum(d, "sys", "mem_used")
			return u / t * 100, nil
		}},
		{Key: "mem_used", Label: "Memory used", Format: FBytes, From: sys, Path: "mem_used"},
		{Key: "mem_free", Label: "Memory free", Format: FBytes, From: sys, Path: "mem_avail"},
		{Key: "mem_total", Label: "Memory total", Format: FBytes, From: sys, Path: "mem_total"},
	}
	for i := 0; i < maxResourceDisks; i++ {
		disk := func(d Docs, c *Conf) (map[string]any, error) {
			ds := resourceDisks(c)
			if i >= len(ds) {
				return nil, errAbsent
			}
			for _, m := range objs(anyList(get(d, "sys", "disks"))) {
				if str(m, "path") == ds[i] {
					if e := str(m, "error"); e != "" {
						return nil, errorText(e)
					}
					return m, nil
				}
			}
			return nil, fmt.Errorf("%s: not read", ds[i])
		}
		fields = append(fields,
			Field{Key: fmt.Sprintf("disk%d", i+1), Label: fmt.Sprintf("Disk %d used", i+1), Format: FPercent, Default: i == 0,
				From: sys, Optional: true, Value: func(d Docs, c *Conf) (any, error) {
					m, err := disk(d, c)
					if err != nil {
						return nil, err
					}
					t, _ := num(m["total"])
					u, _ := num(m["used"])
					if t <= 0 {
						return nil, errorText("empty file system")
					}
					return Labeled{Label: str(m, "path"), Format: FPercent, Value: u / t * 100}, nil
				}},
			Field{Key: fmt.Sprintf("disk%d_free", i+1), Label: fmt.Sprintf("Disk %d free", i+1), Format: FBytes, From: sys,
				Optional: true, Value: func(d Docs, c *Conf) (any, error) {
					m, err := disk(d, c)
					if err != nil {
						return nil, err
					}
					f, _ := num(m["free"])
					return Labeled{Label: str(m, "path") + " free", Format: FBytes, Value: f}, nil
				}})
	}
	fields = append(fields,
		Field{Key: "uptime", Label: "Uptime", Format: FDuration, From: sys, Path: "uptime"},
		Field{Key: "temp", Label: "CPU temperature", Format: FTemp, From: sys, Value: func(d Docs, c *Conf) (any, error) {
			t, ok := num(get(d, "sys", "temp"))
			if !ok {
				return nil, errorText("no temperature sensor this host can read")
			}
			return tempValue(t, c), nil
		}},
		Field{Key: "net_rx", Label: "Received", Format: FByteRate, From: sys, Path: "net.rx"},
		Field{Key: "net_tx", Label: "Sent", Format: FByteRate, From: sys, Path: "net.tx"},
	)
	register(&Def{
		Slug: "resources", Name: "This host's resources", Info: true, InfoOnly: true, Local: true, NoURL: true,
		Upstream: "src/components/widgets/resources/*.jsx, src/pages/api/widgets/resources.js",
		Inputs: []Input{
			{Name: "disk", Label: "Mount points", Type: "text", Default: "/", Help: "Comma-separated, up to 4 (/, /mnt/data)."},
			{Name: "network", Label: "Network interface", Type: "text", Help: "Empty = the one with the default route."},
			{Name: "units", Label: "Temperature in", Type: "select", Options: []string{"metric", "imperial"}, Default: "metric"},
		},
		Adapter: adapter,
		Fields:  fields,
		Guide: Guide{
			Needs: "Nothing: Rackward reads the machine it runs on.",
			Steps: []string{"Pick the fields to show. CPU, memory and network rates are measured over half a second.",
				"For a disk, name its mount point as `df` shows it (Mounted on)."},
			ReadOnly: "Rackward reads /proc and /sys on its own host and sends no request at all.",
			Failures: []string{"No temperature: the host has no sensor Linux exposes (common in VMs and containers).",
				"A disk says not found: the mount point isn't mounted where Rackward runs (in an LXC, mount it there)."},
		},
	})
}

// anyList is v as a list (nil when it isn't one).
func anyList(v any) []any {
	a, _ := v.([]any)
	return a
}
