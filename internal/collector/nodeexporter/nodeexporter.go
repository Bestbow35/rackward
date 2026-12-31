// Package nodeexporter reads a plain Linux host through Prometheus's
// node_exporter (decision 0156): the system and its network cards, how full
// its disks are, RAID arrays and ZFS pools, temperatures, processor and
// memory. With the textfile scripts Debian packages beside it
// (prometheus-node-exporter-collectors) also each disk's SMART verdict, the
// updates that wait and whether a restart is needed.
//
// Read-only: node_exporter has no other calls than GET /metrics.
package nodeexporter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
)

// Kind is the collector type name.
const Kind = "node_exporter"

// Raw files, only the lines Parse reads.
const (
	FileMetrics = "metrics.txt"
	FileCPU     = "cpu-before.txt" // the processor's counters a moment earlier
	FileHost    = "_host.txt"      // the address it was read at, "" when that isn't the host's own
)

const (
	callTimeout = 15 * time.Second
	// cpuGap: node_exporter counts processor time since the start; how busy it
	// is now takes two readings this far apart.
	cpuGap = 2 * time.Second
)

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.NodeExporter {
			if !c.Enabled {
				continue
			}
			x, err := New(c, log)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", c.Name, err)
			}
			out = append(out, x)
		}
		return out, nil
	})
}

// Collector reads one node_exporter.
type Collector struct {
	name string
	url  *url.URL
	hc   *http.Client
	gap  time.Duration
}

// New builds a collector from its config entry.
func New(c config.NodeExporter, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := c.Address()
	if err != nil {
		return nil, fmt.Errorf("node_exporter: %w", err)
	}
	user, pass := c.Username, c.Password
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log, Timeout: callTimeout,
		Auth: func(r *http.Request) {
			if user != "" || pass != "" {
				r.SetBasicAuth(user, pass)
			}
		}})
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, url: u, hc: hc, gap: cpuGap}, nil
}

// Name implements collector.Collector.
func (c *Collector) Name() string { return c.name }

// Kind implements collector.Collector.
func (c *Collector) Kind() string { return Kind }

// Collect implements collector.Collector.
func (c *Collector) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *Collector) Parse(raw collector.Raw) (*collector.Snapshot, error) { return Parse(c.name, raw) }

// Fetch reads the processor's counters, waits a moment, then reads the page.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{FileHost: []byte(c.host(ctx) + "\n")}
	one := *c.url
	q := one.Query()
	q.Add("collect[]", "cpu")
	one.RawQuery = q.Encode()
	before, err := httpx.Get(ctx, c.hc, one.String())
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case refused(err):
		return nil, errors.New("node_exporter: it asks for a login: fill in its user name and password")
	case err == nil:
		raw[FileCPU] = keep(before)
		select {
		case <-time.After(c.gap):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	} // else: something in between that doesn't pass the filter on; the page itself says more
	b, err := httpx.Get(ctx, c.hc, c.url.String())
	if err != nil {
		return nil, fmt.Errorf("node_exporter: %w", err)
	}
	if !bytes.Contains(b, []byte("node_")) {
		return nil, fmt.Errorf("node_exporter: %s answers, but not with node_exporter's page: check the address and the port (usually 9100)", c.url.Host)
	}
	raw[FileMetrics] = keep(b)
	return raw, nil
}

func refused(err error) bool {
	var se *httpx.StatusError
	return errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden)
}

// host is the address the machine itself answers on. Behind a web server's own
// port the address is that server's, which says nothing about this machine.
func (c *Collector) host(ctx context.Context) string {
	if p := c.url.Port(); p == "" || p == "80" || p == "443" {
		return ""
	}
	h := c.url.Hostname()
	if a, err := netip.ParseAddr(h); err == nil {
		return a.Unmap().String()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", h)
	if err != nil {
		return ""
	}
	for _, a := range ips {
		if a = a.Unmap(); a.Is4() {
			return a.String()
		}
	}
	return ""
}

// keep drops every line Parse doesn't read: a page has thousands, and a
// recording should hold no more than what is used.
func keep(b []byte) []byte {
	var out bytes.Buffer
	for line := range bytes.Lines(b) {
		name := line
		if i := bytes.IndexAny(line, "{ \t"); i >= 0 {
			name = line[:i]
		}
		if wanted(string(bytes.TrimSpace(name))) {
			out.Write(bytes.TrimRight(line, "\r\n"))
			out.WriteByte('\n')
		}
	}
	return out.Bytes()
}

var names = map[string]bool{
	"node_uname_info": true, "node_os_info": true, "node_dmi_info": true, "node_boot_time_seconds": true, "node_time_seconds": true,
	"node_load1": true, "node_cpu_seconds_total": true, "node_memory_MemTotal_bytes": true, "node_memory_MemAvailable_bytes": true,
	"node_memory_MemFree_bytes": true, "node_memory_Buffers_bytes": true, "node_memory_Cached_bytes": true,
	"node_network_info": true, "node_network_speed_bytes": true, "node_network_protocol_type": true,
	"node_network_address_info": true, "node_network_address_assign_type": true,
	"node_filesystem_size_bytes": true, "node_filesystem_free_bytes": true, "node_filesystem_avail_bytes": true,
	"node_filesystem_readonly": true, "node_filesystem_device_error": true,
	"node_md_state": true, "node_md_disks": true, "node_md_disks_required": true, "node_zfs_zpool_state": true,
	"node_hwmon_chip_names": true, "node_hwmon_sensor_label": true, "node_hwmon_temp_celsius": true,
	"node_hwmon_temp_crit_celsius": true, "node_hwmon_temp_crit_alarm_celsius": true, "node_thermal_zone_temp": true,
	"node_textfile_mtime_seconds": true, "node_textfile_scrape_error": true,
	"node_reboot_required": true, "apt_upgrades_pending": true, "yum_upgrades_pending": true, "pacman_updates_pending": true,
	"apt_package_cache_timestamp_seconds": true,
}

func wanted(name string) bool {
	return names[name] || strings.HasPrefix(name, "smartmon_") || strings.HasPrefix(name, "nvme_")
}
