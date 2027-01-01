package config

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

// validator collects problems with field paths, e.g. "collectors.proxmox[0].url: ...".
type validator struct {
	problems []string
	warnings []string
}

func (v *validator) bad(path, format string, args ...any) {
	v.problems = append(v.problems, path+": "+fmt.Sprintf(format, args...))
}

func (v *validator) warn(path, format string, args ...any) {
	v.warnings = append(v.warnings, path+": "+fmt.Sprintf(format, args...))
}

// tls checks how an address's certificate is judged and reports whether
// verification is off: with a remembered certificate it isn't (decision 0204).
func (v *validator) tls(path, certSHA256, address string, insecure bool) (off bool) {
	if certSHA256 == "" {
		return insecure
	}
	if _, err := httpx.ParseFingerprint(certSHA256); err != nil {
		v.bad(path+".cert_sha256", "%s", err)
	}
	if insecure {
		v.warn(path+".insecure", "not used: only the certificate in cert_sha256 is accepted")
	}
	if u, err := url.Parse(address); err == nil && slices.Contains([]string{"http", "tcp", "unix"}, u.Scheme) {
		v.warn(path+".cert_sha256", "not used: the address isn't https")
	}
	return false
}

func (v *validator) required(path, value string) {
	if strings.TrimSpace(value) == "" {
		v.bad(path, "required")
	}
}

func (v *validator) oneOf(path, value string, allowed ...string) {
	if !slices.Contains(allowed, value) {
		v.bad(path, "must be one of %s, got %q", strings.Join(allowed, " | "), value)
	}
}

func (c *Config) validate() (warnings, problems []string) {
	v := &validator{}

	if _, _, err := net.SplitHostPort(c.Server.Listen); err != nil {
		v.bad("server.listen", "must be host:port or :port, got %q", c.Server.Listen)
	}
	if c.Server.BaseURL != "" {
		if u, err := url.Parse(c.Server.BaseURL); err != nil || u.Host == "" ||
			(u.Scheme != "http" && u.Scheme != "https") {
			v.bad("server.base_url", "must be an absolute http(s) URL, got %q", c.Server.BaseURL)
		}
	}
	c.validateAuth(v)
	v.required("storage.path", c.Storage.Path)
	v.oneOf("log.level", c.Log.Level, "debug", "info", "warn", "error")
	v.oneOf("log.format", c.Log.Format, "text", "json")

	s := c.Schedule
	for _, d := range []struct {
		path string
		val  int64
	}{
		{"schedule.collectors", int64(s.Collectors)},
		{"schedule.checks", int64(s.Checks)},
		{"schedule.health", int64(s.Health)},
		{"schedule.collector_timeout", int64(s.CollectorTimeout)},
		{"retention.check_results", int64(c.Retention.CheckResults)},
		{"retention.check_rollups", int64(c.Retention.CheckRollups)},
	} {
		if d.val <= 0 {
			v.bad(d.path, "must be a positive duration")
		}
	}
	if s.CollectorTimeout >= s.Collectors && s.Collectors > 0 {
		v.bad("schedule.collector_timeout", "must be shorter than schedule.collectors (%s)", s.Collectors)
	}
	h := c.Health
	for _, x := range []struct {
		path string
		val  float64
	}{{"health.storage_warn", h.StorageWarn}, {"health.storage_degraded", h.StorageDegraded}, {"health.life_left_warn", h.LifeLeftWarn}} {
		if x.val <= 0 || x.val > 100 {
			v.bad(x.path, "must be a percentage (0–100], got %g", x.val)
		}
	}
	if h.StorageDegraded < h.StorageWarn {
		v.bad("health.storage_degraded", "must be at least health.storage_warn (%g)", h.StorageWarn)
	}
	if h.ScrubMaxAge <= 0 {
		v.bad("health.scrub_max_age", "must be a positive duration")
	}
	if h.BackupMaxAge <= 0 {
		v.bad("health.backup_max_age", "must be a positive duration")
	}
	if d := h.FullWarn(); d < 0 || d > 365*24*time.Hour {
		v.bad("health.full_within", "must be between 0 (never warn) and 8760h (a year), got %s", d)
	}
	c.validateLogs(v)
	if s.GoneAfterCycles < 1 {
		v.bad("schedule.gone_after_cycles", "must be at least 1")
	}

	c.validateCollectors(v)
	c.validateServices(v)
	c.validateAlerts(v)
	c.validateMedia(v)
	c.validateActions(v)
	if c.Metrics.Public {
		v.warn("metrics.public", "true: /metrics answers anyone who can reach %s with no token (device, service and link names, never a secret)", c.Server.Listen)
	}
	if w := c.Power.WatchEvery(); w != 0 && w < 10*time.Second {
		v.bad("power.watch", "must be 0 (off) or at least 10s, got %s", w)
	}
	if c.Power.PricePerKWh < 0 {
		v.bad("power.price_per_kwh", "can't be negative")
	}
	if c.Updates.Interval < 6*time.Hour {
		v.bad("updates.interval", "must be at least 6h (lookups are daily by default), got %s", c.Updates.Interval)
	}
	return v.warnings, v.problems
}

var proxmoxTokenID = regexp.MustCompile(`^[^@\s]+@[^!\s]+![^\s]+$`)

func (c *Config) validateCollectors(v *validator) {
	names := map[string]string{} // name -> first path

	checkName := func(path, name string) {
		if strings.TrimSpace(name) == "" {
			v.bad(path+".name", "required")
			return
		}
		if prev, dup := names[name]; dup {
			v.bad(path+".name", "duplicate collector name %q (also used by %s)", name, prev)
			return
		}
		names[name] = path
	}

	// checkURL is checkHTTP for an entry whose name is already checked.
	checkURL := func(path string, cm Common) {
		if !cm.Enabled {
			return
		}
		u, err := url.Parse(cm.URL)
		switch {
		case cm.URL == "":
			v.bad(path+".url", "required")
		case err != nil || u.Host == "":
			v.bad(path+".url", "must be an absolute URL, got %q", cm.URL)
		case u.Scheme == "http":
			v.warn(path+".url", "plain http: credentials are sent unencrypted")
		case u.Scheme != "https":
			v.bad(path+".url", "scheme must be https (or http), got %q", u.Scheme)
		}
		if err == nil && u.User != nil {
			v.warn(path+".url", "the address carries a login: put the username and password in their own settings")
		}
		if v.tls(path, cm.CertSHA256, cm.URL, cm.Insecure) {
			v.warn(path+".insecure", "TLS certificate verification is disabled")
		}
	}
	checkHTTP := func(path string, cm Common) {
		checkName(path, cm.Name)
		checkURL(path, cm)
	}

	for i, x := range c.Collectors.UniFi {
		p := fmt.Sprintf("collectors.unifi[%d]", i)
		checkHTTP(p, x.Common)
		if !x.Enabled {
			continue
		}
		v.oneOf(p+".flavor", x.Flavor, "unifi-os", "controller")
		if x.APIKey == "" {
			if x.Username == "" || x.Password == "" {
				v.bad(p, "needs username + password, or api_key")
			}
		}
	}
	for i, x := range c.Collectors.Omada {
		p := fmt.Sprintf("collectors.omada[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".client_id", x.ClientID)
			v.required(p+".client_secret", x.ClientSecret)
		}
	}
	for i, x := range c.Collectors.MikroTik {
		p := fmt.Sprintf("collectors.mikrotik[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".username", x.Username)
			v.required(p+".password", x.Password)
		}
	}
	for i, x := range c.Collectors.SwOS {
		p := fmt.Sprintf("collectors.swos[%d]", i)
		checkName(p, x.Name)
		if !x.Enabled {
			continue
		}
		u, err := url.Parse(x.URL)
		switch {
		case x.URL == "":
			v.bad(p+".url", "required")
		case err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https"):
			v.bad(p+".url", "must be an absolute http(s) URL, got %q", x.URL)
		case u.Scheme == "http":
			// SwitchOS has no HTTPS; this is expected, but the operator should know.
			v.warn(p+".url", "SwitchOS supports only plain HTTP (digest auth): keep its management on a trusted VLAN")
		}
		if v.tls(p, x.CertSHA256, x.URL, x.Insecure) {
			v.warn(p+".insecure", "TLS certificate verification is disabled")
		}
		if x.Password == "" {
			// SwitchOS ships with a blank admin password, so this can be a real login.
			v.warn(p+".password", "empty: the switch accepts a blank admin password — anyone on the network can reconfigure it; set one on the System tab")
		}
	}
	for i, x := range c.Collectors.EasySmart {
		p := fmt.Sprintf("collectors.tplink_easysmart[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".password", x.Password)
		}
	}
	for i, x := range c.Collectors.CUPS {
		p := fmt.Sprintf("collectors.cups[%d]", i)
		// Refused before checkURL, whose messages repeat the address and so the password in it.
		if x.Enabled && strings.Contains(x.URL, "@") {
			checkName(p, x.Name)
			v.bad(p+".url", "leave the login out of the address: use username and password")
			continue
		}
		checkHTTP(p, x.Common)
	}
	// Reverse proxies and tunnels (M11).
	checkPort := func(p string, n int) {
		if n < 1 || n > 65535 {
			v.bad(p+".tls_port", "must be a port (1-65535), got %d", n)
		}
	}
	for i, x := range c.Collectors.Caddy {
		p := fmt.Sprintf("collectors.caddy[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			checkPort(p, x.TLSPort)
			if x.Password == "" {
				v.warn(p+".password", "empty: keep Caddy's admin API behind the read-only window with a password (setup guide §11b)")
			}
		}
	}
	for i, x := range c.Collectors.NPM {
		p := fmt.Sprintf("collectors.npm[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			checkPort(p, x.TLSPort)
			v.required(p+".email", x.Email)
			v.required(p+".password", x.Password)
		}
	}
	for i, x := range c.Collectors.Traefik {
		p := fmt.Sprintf("collectors.traefik[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			checkPort(p, x.TLSPort)
		}
	}
	for i, x := range c.Collectors.Cloudflare {
		p := fmt.Sprintf("collectors.cloudflare[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".api_token", x.APIToken)
		}
	}
	for i, x := range c.Collectors.Proxmox {
		p := fmt.Sprintf("collectors.proxmox[%d]", i)
		checkHTTP(p, x.Common)
		if !x.Enabled {
			continue
		}
		if !proxmoxTokenID.MatchString(x.TokenID) {
			v.bad(p+".token_id", "must look like user@realm!tokenname, got %q", x.TokenID)
		}
		v.required(p+".token_secret", x.TokenSecret)
	}
	for i, x := range c.Collectors.TrueNAS {
		p := fmt.Sprintf("collectors.truenas[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".api_key", x.APIKey)
			if x.API == "rest" {
				v.bad(p+".api", "rest isn't supported: TrueNAS 25.04+ answers API keys over JSON-RPC only (decision 0005, 0016); use jsonrpc")
			} else {
				v.oneOf(p+".api", x.API, "auto", "jsonrpc")
			}
		}
	}
	for i, x := range c.Collectors.Unraid {
		p := fmt.Sprintf("collectors.unraid[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".api_key", x.APIKey)
		}
	}
	for i, x := range c.Collectors.Synology {
		p := fmt.Sprintf("collectors.synology[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".username", x.Username)
			v.required(p+".password", x.Password)
		}
	}
	for i, x := range c.Collectors.QNAP {
		p := fmt.Sprintf("collectors.qnap[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".username", x.Username)
			v.required(p+".password", x.Password)
		}
	}
	for i, x := range c.Collectors.UniFiDrive {
		p := fmt.Sprintf("collectors.unifi_drive[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".username", x.Username)
			v.required(p+".password", x.Password)
		}
	}
	for i, x := range c.Collectors.OpenWrt {
		p := fmt.Sprintf("collectors.openwrt[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".username", x.Username)
			v.required(p+".password", x.Password)
			if x.Username == "root" {
				v.warn(p+".username", "root can change the router: make a read-only rpcd login (setup guide §5a)")
			}
		}
	}
	for i, x := range c.Collectors.OPNsense {
		p := fmt.Sprintf("collectors.opnsense[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".api_key", x.APIKey)
			v.required(p+".api_secret", x.APISecret)
		}
	}
	for i, x := range c.Collectors.PfSense {
		p := fmt.Sprintf("collectors.pfsense[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".api_key", x.APIKey)
		}
	}
	for i, x := range c.Collectors.FritzBox {
		p := fmt.Sprintf("collectors.fritzbox[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".username", x.Username)
			v.required(p+".password", x.Password)
		}
	}
	for i, x := range c.Collectors.Velop {
		p := fmt.Sprintf("collectors.velop[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".password", x.Password)
		}
	}
	for i, x := range c.Collectors.EdgeOS {
		p := fmt.Sprintf("collectors.edgeos[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".username", x.Username)
			v.required(p+".password", x.Password)
			if x.Username == "ubnt" {
				v.warn(p+".username", "ubnt is EdgeOS's administrator: make a user with the level Operator (setup guide §5g)")
			}
		}
	}
	for i, x := range c.Collectors.GenieACS {
		p := fmt.Sprintf("collectors.genieacs[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled && (x.Username == "") != (x.Password == "") {
			v.bad(p, "needs both username and password, or neither")
		}
	}
	for i, x := range c.Collectors.PBS {
		p := fmt.Sprintf("collectors.pbs[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".token_id", x.TokenID)
			v.required(p+".token_secret", x.TokenSecret)
			if x.TokenID != "" && !strings.Contains(x.TokenID, "!") {
				v.bad(p+".token_id", "must be user@realm!tokenname, got %q", x.TokenID)
			}
		}
	}
	backupApp := func(kind string, list []BackupApp, rule func(p string, x BackupApp)) {
		for i, x := range list {
			p := fmt.Sprintf("collectors.%s[%d]", kind, i)
			checkHTTP(p, x.Common)
			if x.Enabled {
				rule(p, x)
			}
		}
	}
	both := func(p string, x BackupApp) {
		if (x.Username == "") != (x.Password == "") {
			v.bad(p+".password", "username and password go together (or neither)")
		}
	}
	backupApp("duplicati", c.Collectors.Duplicati, func(p string, x BackupApp) { v.required(p+".password", x.Password) })
	backupApp("kopia", c.Collectors.Kopia, both)
	backupApp("backrest", c.Collectors.Backrest, both)
	backupApp("urbackup", c.Collectors.UrBackup, both)
	for i, x := range c.Collectors.Zerobyte {
		p := fmt.Sprintf("collectors.zerobyte[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".api_key", x.APIKey)
		}
	}
	for i, x := range c.Collectors.Healthchecks {
		p := fmt.Sprintf("collectors.healthchecks[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".api_key", x.APIKey)
		}
	}
	for i, x := range c.Collectors.BackupStatus {
		p := fmt.Sprintf("collectors.backup_status[%d]", i)
		checkName(p, x.Name)
		if !x.Enabled {
			continue
		}
		u, err := url.Parse(x.URL)
		switch {
		case x.URL == "" || err != nil:
			v.bad(p+".url", "must be http(s)://… or file:///path, got %q", x.URL)
		case u.Scheme == "file":
			if !strings.HasPrefix(u.Path, "/") || u.Host != "" {
				v.bad(p+".url", "a file URL needs an absolute path: file:///var/lib/backup/status.json, got %q", x.URL)
			}
		case u.Scheme == "http" || u.Scheme == "https":
			checkURL(p, x.Common)
		default:
			v.bad(p+".url", "must be http(s)://… or file:///path, got %q", x.URL)
		}
		if (x.Username == "") != (x.Password == "") {
			v.bad(p+".password", "username and password go together (or neither)")
		}
	}
	for i, x := range c.Collectors.Docker {
		p := fmt.Sprintf("collectors.docker[%d]", i)
		checkName(p, x.Name)
		if !x.Enabled {
			continue
		}
		u, err := url.Parse(x.URL)
		if x.URL == "" || err != nil || !slices.Contains([]string{"tcp", "unix", "http", "https"}, u.Scheme) {
			v.bad(p+".url", "must be tcp://host:port, unix:///path, or http(s)://, got %q", x.URL)
		}
		if v.tls(p, x.CertSHA256, x.URL, x.Insecure) {
			v.warn(p+".insecure", "TLS certificate verification is disabled")
		}
	}
	for i, x := range c.Collectors.Kubernetes {
		p := fmt.Sprintf("collectors.kubernetes[%d]", i)
		checkName(p, x.Name)
		if !x.Enabled {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(x.URL), "in-cluster") {
			u, err := url.Parse(x.URL)
			if x.URL == "" || err != nil || !slices.Contains([]string{"http", "https"}, u.Scheme) || u.Host == "" {
				v.bad(p+".url", "must be http(s)://host:port or in-cluster, got %q", x.URL)
			}
		}
		if x.Prometheus != "" {
			if u, err := url.Parse(x.Prometheus); err != nil || !slices.Contains([]string{"http", "https"}, u.Scheme) || u.Host == "" || u.User != nil {
				v.bad(p+".prometheus", "must be http(s)://host:port, got %q", x.Prometheus)
			}
		}
		if v.tls(p, x.CertSHA256, x.URL, x.Insecure) {
			v.warn(p+".insecure", "TLS certificate verification is disabled")
		}
	}
	for i, x := range c.Collectors.Pihole {
		checkHTTP(fmt.Sprintf("collectors.pihole[%d]", i), x.Common)
	}
	for i, x := range c.Collectors.AdGuard {
		p := fmt.Sprintf("collectors.adguard[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".username", x.Username)
			v.required(p+".password", x.Password)
		}
	}
	for i, x := range c.Collectors.Technitium {
		p := fmt.Sprintf("collectors.technitium[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".token", x.Token)
		}
	}
	for i, x := range c.Collectors.TelltaleDNS {
		p := fmt.Sprintf("collectors.telltaledns[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".token", x.Token)
		}
	}
	for i, x := range c.Collectors.Kea {
		p := fmt.Sprintf("collectors.kea[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled && (x.Username == "") != (x.Password == "") {
			v.bad(p+".password", "username and password go together (or neither, when the agent has no basic auth)")
		}
	}
	for i, x := range c.Collectors.Portainer {
		p := fmt.Sprintf("collectors.portainer[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".api_key", x.APIKey)
		}
	}
	for kind, list := range map[string][]DockerManager{"komodo": c.Collectors.Komodo, "arcane": c.Collectors.Arcane, "dockhand": c.Collectors.Dockhand} {
		for i, x := range list {
			p := fmt.Sprintf("collectors.%s[%d]", kind, i)
			checkHTTP(p, x.Common)
			if x.Enabled && kind != "dockhand" { // a Dockhand without a login has no tokens
				v.required(p+".api_key", x.APIKey)
			}
			if x.Enabled && kind == "komodo" {
				v.required(p+".api_secret", x.APISecret)
			}
		}
	}
	for i, x := range c.Collectors.Headscale {
		p := fmt.Sprintf("collectors.headscale[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".api_key", x.APIKey)
		}
	}
	for i, x := range c.Collectors.CrowdSec {
		p := fmt.Sprintf("collectors.crowdsec[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".api_key", x.APIKey)
		}
	}
	for i, x := range c.Collectors.NetBird {
		p := fmt.Sprintf("collectors.netbird[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".token", x.Token)
		}
	}
	for i, x := range c.Collectors.Pangolin {
		p := fmt.Sprintf("collectors.pangolin[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".api_key", x.APIKey)
			v.required(p+".org", x.OrgID)
		}
	}
	for i, x := range c.Collectors.NUT {
		p := fmt.Sprintf("collectors.nut[%d]", i)
		checkName(p, x.Name)
		if x.Enabled {
			v.required(p+".target", x.Target)
		}
	}
	for i, x := range c.Collectors.NodeExporter {
		p := fmt.Sprintf("collectors.node_exporter[%d]", i)
		checkName(p, x.Name)
		if !x.Enabled {
			continue
		}
		if x.URL == "" {
			v.bad(p+".url", "required")
		} else if u, err := x.Address(); err != nil {
			v.bad(p+".url", "%s", err)
		} else if u.Scheme == "http" && x.Password != "" {
			v.warn(p+".url", "plain http: the password is sent unencrypted")
		}
		if v.tls(p, x.CertSHA256, x.URL, x.Insecure) {
			v.warn(p+".insecure", "TLS certificate verification is disabled")
		}
	}
	for i, x := range c.Collectors.SmartPlug {
		p := fmt.Sprintf("collectors.smartplug[%d]", i)
		checkName(p, x.Name)
		if !x.Enabled {
			continue
		}
		u, err := url.Parse(x.URL)
		switch {
		case x.URL == "":
			v.bad(p+".url", "required")
		case err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https":
			v.bad(p+".url", "must be the plug's address, http://10.0.0.40, got %q", x.URL)
		case u.Scheme == "http" && x.Password != "":
			v.warn(p+".url", "plain http: the password is sent unencrypted (plugs have no HTTPS)")
		}
		v.oneOf(p+".type", x.Type, "auto", "shelly", "tasmota")
		if v.tls(p, x.CertSHA256, x.URL, x.Insecure) {
			v.warn(p+".insecure", "TLS certificate verification is disabled")
		}
	}
	for i, x := range c.Collectors.Redfish {
		p := fmt.Sprintf("collectors.redfish[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".username", x.Username)
			v.required(p+".password", x.Password)
		}
	}
	for i, x := range c.Collectors.ILO {
		p := fmt.Sprintf("collectors.ilo[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".username", x.Username)
			v.required(p+".password", x.Password)
		}
	}
	for i, x := range c.Collectors.MSA {
		p := fmt.Sprintf("collectors.msa[%d]", i)
		checkHTTP(p, x.Common)
		if x.Enabled {
			v.required(p+".username", x.Username)
			v.required(p+".password", x.Password)
		}
	}
	for i, x := range c.Collectors.Storwize {
		p := fmt.Sprintf("collectors.storwize[%d]", i)
		checkName(p, x.Name)
		if x.Enabled {
			v.required(p+".target", x.Target)
			v.required(p+".username", x.Username)
			v.required(p+".password", x.Password)
			if k := strings.TrimSpace(x.HostKey); k != "" && !strings.HasPrefix(k, "SHA256:") {
				v.bad(p+".host_key", "must start with SHA256: (leave it empty and test: the message shows the system's)")
			}
		}
	}
	for i, x := range c.Collectors.SNMP {
		p := fmt.Sprintf("collectors.snmp[%d]", i)
		checkName(p, x.Name)
		if !x.Enabled {
			continue
		}
		v.required(p+".target", x.Target)
		v.oneOf(p+".version", x.Version, "v1", "v2c", "v3")
		switch x.Version {
		case "v1", "v2c":
			v.required(p+".community", x.Community)
		case "v3":
			v.required(p+".username", x.Username)
			if x.AuthProtocol != "" {
				v.oneOf(p+".auth_protocol", x.AuthProtocol, "MD5", "SHA", "SHA224", "SHA256", "SHA384", "SHA512")
				v.required(p+".auth_password", x.AuthPassword)
				if x.AuthPassword != "" && len(x.AuthPassword) < 8 {
					v.bad(p+".auth_password", "must be at least 8 characters (SNMPv3 rejects shorter ones)")
				}
			}
			if x.PrivProtocol != "" {
				if x.AuthProtocol == "" {
					v.bad(p+".priv_protocol", "requires auth_protocol (SNMPv3 has no privacy without auth)")
				}
				v.oneOf(p+".priv_protocol", x.PrivProtocol, "DES", "AES", "AES192", "AES256", "AES192C", "AES256C")
				v.required(p+".priv_password", x.PrivPassword)
				if x.PrivPassword != "" && len(x.PrivPassword) < 8 {
					v.bad(p+".priv_password", "must be at least 8 characters (SNMPv3 rejects shorter ones)")
				}
			}
		}
	}
}

// Event kinds a rule can match (decision 0013). Problem kinds open an
// incident that gets a recovery message; notice kinds are told at once (health_warning also when it is over, 0173).
var (
	AlertProblemKinds = []string{"service_down", "guest_stopped", "device_down", "device_gone", "link_down",
		"media_stage_down", "media_request_stuck", "health_degraded", "ups_on_battery", "ups_low_battery"}
	AlertNoticeKinds = []string{"device_new", "ip_changed", "link_moved", "media_request_available", "health_warning",
		"ip_conflict", "ip_conflict_cleared", "own_blocked", "own_unblocked", "exposure_new", "exposure_gone", "backup_failed", "backup_missing", "restore_test_due", "version_changed", "config_changed",
		"warranty_ending", "wifi_roamed", "login_failures", "port_up", "port_down", "port_speed", "port_flapping",
		"source_failing", "source_answers", "update_available", "security_issue"}
	// Recovery kinds aren't matched: the recovery message is sent by itself
	// when the problem's root cause clears.
	AlertRecoveryKinds = []string{"service_up", "guest_started", "device_up", "device_back", "link_up",
		"media_stage_up", "media_request_unstuck", "health_ok", "ups_on_mains", "ups_battery_ok"}
)

func (c *Config) validateAlerts(v *validator) {
	a := c.Alerts
	if a.GroupWait < 0 || a.GroupWait > 10*time.Minute {
		v.bad("alerts.group_wait", "must be between 0 and 10m, got %s", a.GroupWait)
	}
	if a.RecoveryWait < time.Minute || a.RecoveryWait > 24*time.Hour {
		v.bad("alerts.recovery_wait", "must be between 1m and 24h, got %s", a.RecoveryWait)
	}
	used := map[string]bool{}
	names := map[string]bool{}
	for i, r := range a.Rules {
		p := fmt.Sprintf("alerts.rules[%d]", i)
		v.required(p+".name", r.Name)
		if names[r.Name] {
			v.bad(p+".name", "duplicate rule name %q", r.Name)
		}
		names[r.Name] = true
		if len(r.Notify) == 0 {
			v.bad(p+".notify", "must name at least one target")
		}
		for j, t := range r.Notify {
			if _, ok := a.Targets[t]; !ok {
				// It may be a target added in the app (decision 0015): checked when sending.
				v.warn(fmt.Sprintf("%s.notify[%d]", p, j), "target %q isn't in alerts.targets: add it there or on the Alerts page", t)
			}
			used[t] = true
		}
		if r.Cooldown != nil && *r.Cooldown < 0 {
			v.bad(p+".cooldown", "must not be negative")
		}
		if r.Remind != 0 && (r.Remind < time.Hour || r.Remind > 30*24*time.Hour) {
			v.bad(p+".remind", "must be 1h to 720h (30 days), or 0 for no reminders")
		}
		matchable := 0
		if len(r.Match.Kind) == 0 {
			v.bad(p+".match.kind", "must list at least one event kind (%s)", strings.Join(AlertProblemKinds, ", "))
		}
		for j, k := range r.Match.Kind {
			kp := fmt.Sprintf("%s.match.kind[%d]", p, j)
			switch {
			case slices.Contains(AlertProblemKinds, k), slices.Contains(AlertNoticeKinds, k):
				matchable++
			case slices.Contains(AlertRecoveryKinds, k):
				v.warn(kp, "%s is ignored: recovery messages are sent automatically when the problem clears", k)
			default:
				v.bad(kp, "unknown event kind %q (problems: %s; notices: %s)", k,
					strings.Join(AlertProblemKinds, ", "), strings.Join(AlertNoticeKinds, ", "))
			}
		}
		if len(r.Match.Kind) > 0 && matchable == 0 {
			v.bad(p+".match.kind", "lists only recovery kinds: add the problem kinds (e.g. service_down)")
		}
		for field, pats := range map[string][]string{"device": r.Match.Device, "service": r.Match.Service} {
			for j, pat := range pats {
				if _, err := path.Match(strings.ToLower(pat), ""); err != nil || strings.TrimSpace(pat) == "" {
					v.bad(fmt.Sprintf("%s.match.%s[%d]", p, field, j), "not a valid glob pattern: %q", pat)
				}
			}
		}
	}
	for name, u := range a.Targets {
		if strings.TrimSpace(u) == "" && used[name] {
			v.bad("alerts.targets."+name, "empty, but used by a rule")
		}
		if !targetName.MatchString(name) {
			v.bad("alerts.targets."+name, "target names may use letters, digits, '-' and '_' only")
		}
	}
}

var targetName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// bcrypt hashes look like $2a$10$<53 chars>.
var bcryptHash = regexp.MustCompile(`^\$2[aby]\$\d\d\$[./A-Za-z0-9]{53}$`)

func (c *Config) validateAuth(v *validator) {
	s := c.Server
	v.oneOf("server.auth", s.Auth, AuthPassword, AuthProxy, AuthNone)
	if s.SessionTTL < time.Minute {
		v.bad("server.session_ttl", "must be at least 1m, got %s", s.SessionTTL)
	}
	for i, p := range s.TrustedProxies {
		if _, err := ParsePrefix(p); err != nil {
			v.bad(fmt.Sprintf("server.trusted_proxies[%d]", i), "must be an IP or CIDR, got %q", p)
		}
	}
	for i, h := range s.AllowedHosts {
		if h == "" || strings.ContainsAny(h, "/:*@ ") {
			v.bad(fmt.Sprintf("server.allowed_hosts[%d]", i), "must be a host name alone, like rackward.example.com, got %q", h)
		}
	}
	// One without the other would make everyone view-only, or everyone an admin.
	if s.ProxyGroupsHeader == "" && len(s.ProxyAdminGroups) > 0 {
		v.bad("server.proxy_groups_header", "is needed with proxy_admin_groups: the header your proxy sends groups in, like Remote-Groups")
	}
	if s.ProxyGroupsHeader != "" && len(s.ProxyAdminGroups) == 0 {
		v.bad("server.proxy_admin_groups", "is needed with proxy_groups_header: the groups whose members may change things")
	}
	for i, g := range s.ProxyAdminGroups {
		if g == "" || g != strings.TrimSpace(g) || strings.ContainsAny(g, ",|") {
			v.bad(fmt.Sprintf("server.proxy_admin_groups[%d]", i), "must be one group's name, without commas or |, got %q", g)
		}
	}
	if s.ProxyGroupsHeader != "" && s.Auth != AuthProxy {
		v.warn("server.proxy_groups_header", "is only used with server.auth: proxy")
	}
	switch s.Auth {
	case AuthPassword:
		// An empty hash is fine: the first visit to the UI creates the
		// admin account (decision 0027).
		if s.AdminPasswordHash != "" && !bcryptHash.MatchString(s.AdminPasswordHash) {
			v.bad("server.admin_password_hash", "must be a bcrypt hash (generate one with `rackward hash-password`)")
		}
	case AuthProxy:
		v.required("server.proxy_header", s.ProxyHeader)
	case AuthNone:
		v.warn("server.auth", "none: the UI and API are open to anyone who can reach %s", s.Listen)
	}
}

func (c *Config) validateLogs(v *validator) {
	l := c.Logs
	if l.SyslogOn() {
		if _, _, err := net.SplitHostPort(l.SyslogListen); err != nil {
			v.bad("logs.syslog_listen", "must be host:port (e.g. \":5514\") or \"off\", got %q", l.SyslogListen)
		}
	}
	for i, p := range l.SyslogAllow {
		if _, err := ParsePrefix(p); err != nil {
			v.bad(fmt.Sprintf("logs.syslog_allow[%d]", i), "must be an IP or CIDR, got %q", p)
		}
	}
	if l.SyslogRate < 1 {
		v.bad("logs.syslog_rate", "must be at least 1")
	}
	v.oneOf("logs.syslog_level", l.SyslogLevel, "debug", "info", "notice", "warning", "error", "critical")
	for _, d := range []struct {
		path string
		val  time.Duration
	}{{"logs.interval", l.Interval}, {"logs.backfill", l.Backfill}, {"logs.retention", l.Retention}} {
		if d.val <= 0 {
			v.bad(d.path, "must be a positive duration")
		}
	}
	if l.MaxEntries != nil && *l.MaxEntries < 0 {
		v.bad("logs.max_entries", "must be 0 (no cap) or more")
	}
}

// ParsePrefix parses an IP ("10.0.0.5") or CIDR ("10.0.0.0/24").
func ParsePrefix(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		return p.Masked(), err
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()), nil
}

// RequireAuthReady checks what `serve` needs beyond validation. Password
// login without a hash is fine since decision 0027: the first visit to the UI
// creates the admin account. Kept for check-config -ready.
func (c *Config) RequireAuthReady() error { return nil }

func (c *Config) validateServices(v *validator) {
	sv := c.Services
	if !sv.ChecksOn() {
		v.warn("services.checks", "false: no service checks, no discovery probes and no page reads; services and alerts on them stay paused")
		if len(sv.Manual) > 0 {
			v.warn("services.manual", "%d listed, none checked: services.checks is false", len(sv.Manual))
		}
	}
	for _, d := range []struct {
		path string
		val  time.Duration
	}{{"services.rescan", sv.Rescan}, {"services.retry", sv.Retry}, {"services.timeout", sv.Timeout}} {
		if d.val <= 0 {
			v.bad(d.path, "must be a positive duration")
		}
	}
	if sv.Timeout >= c.Schedule.Checks && c.Schedule.Checks > 0 {
		v.bad("services.timeout", "must be shorter than schedule.checks (%s)", c.Schedule.Checks)
	}
	for i, p := range sv.ExtraPorts {
		if p < 1 || p > 65535 {
			v.bad(fmt.Sprintf("services.extra_ports[%d]", i), "must be a TCP port (1-65535), got %d", p)
		}
	}
	for i, p := range sv.SkipPorts {
		if p < 1 || p > 65535 {
			v.bad(fmt.Sprintf("services.skip_ports[%d]", i), "must be a TCP port (1-65535), got %d", p)
		}
	}
	names := map[string]bool{}
	for i, m := range sv.Manual {
		path := fmt.Sprintf("services.manual[%d]", i)
		v.required(path+".name", m.Name)
		if names[m.Name] {
			v.bad(path+".name", "duplicate service name %q", m.Name)
		}
		names[m.Name] = true
		v.oneOf(path+".kind", m.Kind, "tcp", "http", "icmp")
		v.required(path+".target", m.Target)
		switch m.Kind {
		case "tcp":
			if _, port, err := net.SplitHostPort(m.Target); err != nil || port == "" {
				v.bad(path+".target", "tcp needs host:port, got %q", m.Target)
			}
		case "http":
			if u, err := url.Parse(m.Target); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
				v.bad(path+".target", "http needs an http(s) URL, got %q", m.Target)
			}
		case "icmp":
			if strings.ContainsAny(m.Target, ":/") && net.ParseIP(m.Target) == nil {
				v.bad(path+".target", "icmp needs a host name or IP, got %q", m.Target)
			}
		}
		if m.Expect != "" && m.Kind != "http" {
			v.bad(path+".expect", "only for kind http")
		} else if m.Expect != "" && !validExpect.MatchString(m.Expect) {
			v.bad(path+".expect", "status codes or ranges, e.g. 200, 200-299 or 200,204; got %q", m.Expect)
		}
		if m.Interval < 5*time.Second {
			v.bad(path+".interval", "must be at least 5s")
		}
		if m.Timeout <= 0 || m.Timeout >= m.Interval {
			v.bad(path+".timeout", "must be positive and shorter than the interval")
		}
		if m.Insecure {
			v.warn(path+".insecure", "TLS certificate verification is disabled for this check")
		}
	}
}

var validExpect = regexp.MustCompile(`^\s*[1-5]\d\d(\s*-\s*[1-5]\d\d)?(\s*,\s*[1-5]\d\d(\s*-\s*[1-5]\d\d)?)*\s*$`)
