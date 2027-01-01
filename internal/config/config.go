// Package config loads, expands, overlays and validates Rackward's YAML config.
//
// Load order:
//  1. Parse YAML (unknown keys are an error).
//  2. Expand ${VAR} references in every string value from the environment.
//  3. Apply defaults.
//  4. Overlay RACKWARD_<SECTION>_<KEY> env vars onto the scalar top-level
//     sections (server, storage, log, schedule, retention, faceplates).
//  5. Validate; every problem is reported with its field path.
package config

import (
	"net"
	"net/url"
	"time"
)

// Config is the whole configuration file. See config.example.yaml.
type Config struct {
	Server     Server     `yaml:"server"`
	Storage    Storage    `yaml:"storage"`
	Log        Log        `yaml:"log"`
	Schedule   Schedule   `yaml:"schedule"`
	Retention  Retention  `yaml:"retention"`
	Collectors Collectors `yaml:"collectors"`
	Faceplates Faceplates `yaml:"faceplates"`
	Services   Services   `yaml:"services"`
	Alerts     Alerts     `yaml:"alerts"`
	Media      Media      `yaml:"media"`
	Health     Health     `yaml:"health"`
	Logs       Logs       `yaml:"logs"`
	Updates    Updates    `yaml:"updates"`
	Power      Power      `yaml:"power"`
	Actions    Actions    `yaml:"actions"`
	Metrics    Metrics    `yaml:"metrics"`
}

// Metrics is GET /metrics, the Prometheus text format (M28, decision 0056).
// It always needs a `metrics` API token unless Public is set.
type Metrics struct {
	// Public lets anyone who can reach the server scrape /metrics with no
	// token, for a Prometheus on the LAN that can't send a header. Off by
	// default; check-config warns when it's on.
	Public bool `yaml:"public"`
}

// Power is the power page (M21, decision 0036).
type Power struct {
	// PricePerKWh and Currency price the lab's energy (cost per month). The
	// values set in the app override these once used.
	PricePerKWh float64 `yaml:"price_per_kwh"`
	Currency    string  `yaml:"currency"`
	// Watch: how often UPSes are asked whether they're on battery; a change
	// starts a collection cycle at once (default 30s, 0 = off, at least 10s).
	Watch *time.Duration `yaml:"watch"`
}

// WatchEvery is the UPS watch interval (0 = off).
func (p Power) WatchEvery() time.Duration {
	if p.Watch == nil {
		return 30 * time.Second
	}
	return *p.Watch
}

// Updates is the update tracker (M19, decision 0034). What systems say
// about their own updates (Proxmox, TrueNAS, UniFi, RouterOS) is always
// read; looking anything up on the internet is opt-in, here or in the app.
type Updates struct {
	// Online looks up the newest releases (GitHub, MikroTik, OpenWrt, Plex) and
	// images' newer tags (their registries) for what runs. Off by default;
	// the switch in the app overrides it once used.
	Online bool `yaml:"online"`
	// CVEs: with Online, also look up known CVEs per product (NVD). Default true.
	CVEs *bool `yaml:"cves"`
	// RackwardReleases checks GitHub hourly for a newer Rackward. Off by default.
	RackwardReleases bool `yaml:"rackward_releases"`
	// Interval between two lookups of one thing (default 24h, at least 6h).
	Interval time.Duration `yaml:"interval"`
	// GitHubToken (optional) raises GitHub's limit of 60 lookups an hour.
	GitHubToken string `yaml:"github_token"`
	// NVDAPIKey (optional) makes CVE lookups faster (NVD's rate limit).
	NVDAPIKey string `yaml:"nvd_api_key"`
}

// CVEsOn reports whether CVE lookups are on (with Online).
func (u Updates) CVEsOn() bool { return u.CVEs == nil || *u.CVEs }

// Logs is the log catalog (decision 0021): what Rackward records and keeps,
// and the syslog listener devices can send their logs to.
type Logs struct {
	// SyslogListen is the UDP + TCP address syslog is received on
	// (default ":5514"); "off" turns the listener off.
	SyslogListen string `yaml:"syslog_listen"`
	// SyslogAllow lists the senders accepted (IPs or CIDRs). Default: private
	// and link-local ranges only (10/8, 172.16/12, 192.168/16, 169.254/16,
	// fc00::/7, fe80::/10, loopback).
	SyslogAllow []string `yaml:"syslog_allow"`
	// SyslogRate caps messages per second per sender (default 200, bursts of 5×).
	SyslogRate int `yaml:"syslog_rate"`
	// SyslogLevel: syslog lines Rackward doesn't recognise are kept only at
	// this severity or above (default notice; "info" or "debug" keep more).
	// Recognised lines (sign-ins, SSH, sudo, failures, links) are always kept.
	SyslogLevel string `yaml:"syslog_level"`
	// ReadSources reads each source's own log (sign-ins, tasks, audit trail)
	// when it has one (default true).
	ReadSources *bool `yaml:"read_sources"`
	// Interval between source log reads (default 1m).
	Interval time.Duration `yaml:"interval"`
	// Backfill: how far back a source's first log read goes (default 24h).
	Backfill time.Duration `yaml:"backfill"`
	// Retention: entries older than this are removed (default 2160h = 90 days).
	Retention time.Duration `yaml:"retention"`
	// MaxEntries caps what is kept from syslog and sources, and apart from that
	// Rackward's own records; the oldest go first (default 500000, 0 = no cap).
	MaxEntries *int `yaml:"max_entries"`
	// KeepDebug keeps chatty lines (cron runs, PAM sessions) that are dropped by default.
	KeepDebug bool `yaml:"keep_debug"`
}

// SyslogOn reports whether the syslog listener runs.
func (l Logs) SyslogOn() bool { return l.SyslogListen != "off" }

// ReadSourcesOn reports whether sources' own logs are read.
func (l Logs) ReadSourcesOn() bool { return l.ReadSources == nil || *l.ReadSources }

// DefaultSyslogAllow are the senders accepted when logs.syslog_allow is empty.
var DefaultSyslogAllow = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16",
	"127.0.0.0/8", "fc00::/7", "fe80::/10", "::1/128"}

// Server is the HTTP listener and its login (decision 0001 D3, 0009).
type Server struct {
	Listen  string `yaml:"listen"`
	BaseURL string `yaml:"base_url"`

	// Auth is how the UI and API are protected:
	//   password: built-in login with one admin password (default)
	//   proxy:    a reverse proxy authenticates; Rackward trusts ProxyHeader,
	//             but only on requests from TrustedProxies
	//   none:     no login at all (logged as a warning)
	Auth              string        `yaml:"auth"`
	AdminPasswordHash string        `yaml:"admin_password_hash"` // bcrypt; `rackward hash-password`
	SessionTTL        time.Duration `yaml:"session_ttl"`
	ProxyHeader       string        `yaml:"proxy_header"`
	// ProxyGroupsHeader and ProxyAdminGroups (auth: proxy, decision 0145): only
	// people in one of these groups are admins, the rest is view-only. Both
	// empty: everyone the proxy lets in is an admin.
	ProxyGroupsHeader string   `yaml:"proxy_groups_header"`
	ProxyAdminGroups  []string `yaml:"proxy_admin_groups"`
	// TrustedProxies are the reverse proxies whose word is taken for who a
	// request is from: ProxyHeader and ProxyGroupsHeader (proxy) and X-Forwarded-For (every mode).
	// IPs or CIDRs; default: this host.
	TrustedProxies []string `yaml:"trusted_proxies"`
	// AllowedHosts are more names Rackward is opened under, besides IP
	// addresses, local names and base_url's. Needed only without a login, or
	// for the first visit (decision 0131).
	AllowedHosts []string `yaml:"allowed_hosts"`
}

// Auth modes.
const (
	AuthPassword = "password"
	AuthProxy    = "proxy"
	AuthNone     = "none"
)

// Storage is the SQLite database location.
type Storage struct {
	Path string `yaml:"path"`
}

// Log controls slog output.
type Log struct {
	Level  string `yaml:"level"`  // debug | info | warn | error
	Format string `yaml:"format"` // text | json
}

// Schedule holds loop intervals (plan §7).
type Schedule struct {
	Collectors       time.Duration `yaml:"collectors"`
	Checks           time.Duration `yaml:"checks"`
	Health           time.Duration `yaml:"health"`
	CollectorTimeout time.Duration `yaml:"collector_timeout"`
	GoneAfterCycles  int           `yaml:"gone_after_cycles"`
}

// Health holds the thresholds health items are graded against (M7). The
// sources' own verdicts (pool DEGRADED, SMART FAILED, backup failed) always
// count; these add what a number alone says.
type Health struct {
	StorageWarn     float64       `yaml:"storage_warn"`     // % used → warning (85)
	StorageDegraded float64       `yaml:"storage_degraded"` // % used → degraded (95)
	LifeLeftWarn    float64       `yaml:"life_left_warn"`   // SSD endurance left ≤ this % → warning (10)
	ScrubMaxAge     time.Duration `yaml:"scrub_max_age"`    // last scrub older → warning (840h = 35 days)
	BackupMaxAge    time.Duration `yaml:"backup_max_age"`   // last good backup older → warning (192h = 8 days)
	// Certificates (M11): warn / degrade when this little time is left, or a
	// fifth / a twelfth of the certificate's lifetime if that is less (a
	// short-lived certificate renews well inside 14 days).
	CertWarn     time.Duration `yaml:"cert_warn"`     // 336h = 14 days
	CertDegraded time.Duration `yaml:"cert_degraded"` // 72h = 3 days
	// FullWithin (decision 0133): a pool, storage or disk that will be full
	// within this, at the rate it has been growing → warning. 0 = never.
	FullWithin *time.Duration `yaml:"full_within"` // 720h = 30 days
}

// FullWarn is FullWithin, or its default.
func (h Health) FullWarn() time.Duration {
	if h.FullWithin == nil {
		return 30 * 24 * time.Hour
	}
	return *h.FullWithin
}

// Retention controls how long check data is kept (plan §4).
type Retention struct {
	CheckResults time.Duration `yaml:"check_results"`
	CheckRollups time.Duration `yaml:"check_rollups"`
}

// Faceplates controls the faceplate catalog (decision 0003).
type Faceplates struct {
	Online     bool   `yaml:"online"`
	CatalogRef string `yaml:"catalog_ref"`
	Dir        string `yaml:"dir"`
}

// Services controls service discovery and checks (M5, decision 0011). The
// check interval is schedule.checks.
type Services struct {
	// Checks: false turns service checks off altogether (M30): no checks, no
	// discovery probes, no page reads for the start page. For labs where
	// another tool does the monitoring. Default true.
	Checks *bool `yaml:"checks"`
	// Discover probes running guests' IPs for well-known ports (default true).
	Discover *bool `yaml:"discover"`
	// Rescan: probe each guest again this often (also whenever its IPs change).
	Rescan     time.Duration `yaml:"rescan"`
	ExtraPorts []int         `yaml:"extra_ports"` // more TCP ports to try on every guest
	SkipPorts  []int         `yaml:"skip_ports"`  // never probe these
	// Retry: a failing check that isn't down yet runs again after this, so a
	// stopped service is down in about schedule.checks + 2×retry.
	Retry   time.Duration   `yaml:"retry"`
	Timeout time.Duration   `yaml:"timeout"` // per check
	Manual  []ManualService `yaml:"manual"`
	// Identify reads each web service's page (title, icon) to recognise the
	// app for the start page (default true, decision 0024).
	Identify *bool `yaml:"identify"`
}

// ChecksOn reports whether service checks run at all (services.checks).
func (s Services) ChecksOn() bool { return s.Checks == nil || *s.Checks }

// DiscoverOn reports whether discovery is enabled (never with checks off).
func (s Services) DiscoverOn() bool { return s.ChecksOn() && (s.Discover == nil || *s.Discover) }

// IdentifyOn reports whether web pages are read for the start page (never
// with checks off: reading them is a probe too).
func (s Services) IdentifyOn() bool { return s.ChecksOn() && (s.Identify == nil || *s.Identify) }

// ManualService is a service to check that discovery doesn't find (or an
// ICMP check). The config is the truth for it.
type ManualService struct {
	Name     string        `yaml:"name"`
	Kind     string        `yaml:"kind"`   // tcp | http | icmp
	Target   string        `yaml:"target"` // host:port | URL | host
	Device   string        `yaml:"device"` // optional: device name or ID it runs on
	Interval time.Duration `yaml:"interval"`
	Timeout  time.Duration `yaml:"timeout"`
	Expect   string        `yaml:"expect"` // http: status codes, e.g. "200" or "200-299"
	Insecure bool          `yaml:"insecure"`
}

// Collectors lists every configured source. All are optional and read-only.
type Collectors struct {
	UniFi     []UniFi     `yaml:"unifi"`
	Omada     []Omada     `yaml:"omada"`
	Headscale []Headscale `yaml:"headscale"`
	CrowdSec  []CrowdSec  `yaml:"crowdsec"`
	NetBird   []NetBird   `yaml:"netbird"`
	MikroTik  []MikroTik  `yaml:"mikrotik"`
	SwOS      []SwOS      `yaml:"swos"`
	// EasySmart are TP-Link Easy Smart switches (decision 0188).
	EasySmart []EasySmart `yaml:"tplink_easysmart"`
	// CUPS are CUPS print servers; their USB printers become devices.
	CUPS    []CUPS    `yaml:"cups"`
	Proxmox []Proxmox `yaml:"proxmox"`
	TrueNAS []TrueNAS `yaml:"truenas"`
	// NAS systems (M12, decision 0026).
	Unraid   []Unraid   `yaml:"unraid"`
	Synology []Synology `yaml:"synology"`
	QNAP     []QNAP     `yaml:"qnap"`
	// A UniFi NAS (decision 0096).
	UniFiDrive []UniFiDrive `yaml:"unifi_drive"`
	MSA        []MSA        `yaml:"msa"`
	Storwize   []Storwize   `yaml:"storwize"`
	Docker     []Docker     `yaml:"docker"`
	// NodeExporter are plain Linux hosts read through Prometheus's node_exporter (decision 0156).
	NodeExporter []NodeExporter `yaml:"node_exporter"`
	// Kubernetes reads a Kubernetes or K3s cluster over its read-only REST API.
	Kubernetes []Kubernetes `yaml:"kubernetes"`
	// Portainer reads every Docker environment one Portainer manages (M14, decision 0029).
	Portainer []Portainer `yaml:"portainer"`
	// Other managers of Docker hosts (decision 0158).
	Komodo   []DockerManager `yaml:"komodo"`
	Arcane   []DockerManager `yaml:"arcane"`
	Dockhand []DockerManager `yaml:"dockhand"`
	// DNS and DHCP servers (M15, decision 0030).
	Pihole      []Pihole      `yaml:"pihole"`
	AdGuard     []AdGuard     `yaml:"adguard"`
	Technitium  []Technitium  `yaml:"technitium"`
	TelltaleDNS []TelltaleDNS `yaml:"telltaledns"`
	Kea         []Kea         `yaml:"kea"`
	SNMP        []SNMP        `yaml:"snmp"`
	// Reverse proxies and tunnels (M11, decision 0025).
	Caddy      []Caddy      `yaml:"caddy"`
	NPM        []NPM        `yaml:"npm"`
	Traefik    []Traefik    `yaml:"traefik"`
	Cloudflare []Cloudflare `yaml:"cloudflare"`
	// Pangolin is a Pangolin server's public names (decision 0158).
	Pangolin []Pangolin `yaml:"pangolin"`
	// Routers and firewalls (M13, decision 0028).
	OpenWrt  []OpenWrt  `yaml:"openwrt"`
	OPNsense []OPNsense `yaml:"opnsense"`
	PfSense  []PfSense  `yaml:"pfsense"`
	// FritzBox is a FRITZ!Box over TR-064 (decision 0080).
	FritzBox []FritzBox `yaml:"fritzbox"`
	// Velop is a Linksys Velop mesh over JNAP (decision 0137).
	Velop []Velop `yaml:"velop"`
	// EdgeOS is a Ubiquiti EdgeRouter over its web UI's API (decision 0180).
	EdgeOS []EdgeOS `yaml:"edgeos"`
	// GenieACS are routers managed over TR-069, read from their GenieACS server (decision 0203).
	GenieACS []GenieACS `yaml:"genieacs"`
	// Backups (M18, decision 0033).
	PBS          []PBS          `yaml:"pbs"`
	BackupStatus []BackupStatus `yaml:"backup_status"`
	// Backup programs (decision 0157).
	Duplicati []BackupApp `yaml:"duplicati"`
	Kopia     []BackupApp `yaml:"kopia"`
	Backrest  []BackupApp `yaml:"backrest"`
	UrBackup  []BackupApp `yaml:"urbackup"`
	// Decision 0212.
	Zerobyte     []Zerobyte     `yaml:"zerobyte"`
	Healthchecks []Healthchecks `yaml:"healthchecks"`
	// Power (M21, decision 0036). UPSes and PDUs over SNMP are SNMP sources.
	NUT       []NUT       `yaml:"nut"`
	SmartPlug []SmartPlug `yaml:"smartplug"`
	Redfish   []Redfish   `yaml:"redfish"`
	ILO       []ILO       `yaml:"ilo"`
}

// NUT is a Network UPS Tools server (upsd), read with LIST commands only.
type NUT struct {
	Name    string `yaml:"name"`
	Enabled bool   `yaml:"enabled"`
	Target  string `yaml:"target"` // host or host:port (default 3493)
}

// NodeExporter is one Linux host's node_exporter. A user and password only
// where its web.config.file asks for them.
type NodeExporter struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// SmartPlug is one Shelly or Tasmota plug, read over its local HTTP API.
type SmartPlug struct {
	Common   `yaml:",inline"`
	Type     string `yaml:"type"` // auto | shelly | tasmota
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// Redfish is a server's management controller (iDRAC, iLO, XClarity,
// Supermicro, ASRock Rack…) read over Redfish with a read-only account.
type Redfish struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// ILO is an HP iLO 3 (ProLiant G7), which has no Redfish, read over its XML
// interface with an account that may only log in (decision 0197).
type ILO struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// MSA is an HP P2000 G3 / MSA disk array read over its XML API with a user of
// the level "monitor" (decision 0197).
type MSA struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// Storwize is an IBM Storwize read over SSH with a user of the Monitor role
// (decision 0197).
type Storwize struct {
	Name     string `yaml:"name"`
	Enabled  bool   `yaml:"enabled"`
	Target   string `yaml:"target"` // host or host:port (default 22)
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	// HostKey is the fingerprint of the system's SSH key, "SHA256:…". Without
	// it nothing is read: the error says which key the system shows.
	HostKey string `yaml:"host_key"`
}

// PBS is a Proxmox Backup Server read with an API token that has the Audit
// role (setup guide §7b).
type PBS struct {
	Common      `yaml:",inline"`
	TokenID     string `yaml:"token_id"` // user@realm!tokenname
	TokenSecret string `yaml:"token_secret"`
}

// BackupStatus is a status file a backup script writes (restic, Borg or
// Rackward's own format; setup guide §7c), read over HTTP(S) or from a local
// path.
type BackupStatus struct {
	Common `yaml:",inline"` // URL: http(s)://… or file:///path
	// Username / Password: basic auth for an HTTP URL, when the server asks.
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// BackupApp is a backup program with a web address and a login (setup guide
// §14d): Duplicati (a password only), a Kopia server, Backrest, UrBackup.
type BackupApp struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// Zerobyte is a Zerobyte server (decision 0212), read with an API key of the
// user who made the backups: others don't see them.
type Zerobyte struct {
	Common `yaml:",inline"`
	APIKey string `yaml:"api_key"`
}

// Healthchecks is a Healthchecks project, hosted or on an own server
// (decision 0212), read with its read-only key. Tag: only the checks with it.
type Healthchecks struct {
	Common `yaml:",inline"`
	APIKey string `yaml:"api_key"`
	Tag    string `yaml:"tag"`
}

// OpenWrt is an OpenWrt router read over ubus (rpcd's JSON-RPC at /ubus) as
// an rpcd login with a read-only ACL (setup guide §5a).
type OpenWrt struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// OPNsense is an OPNsense firewall read over its API with the key and secret
// of a user that has only the pages Rackward reads (setup guide §5b).
type OPNsense struct {
	Common    `yaml:",inline"`
	APIKey    string `yaml:"api_key"`
	APISecret string `yaml:"api_secret"`
}

// FritzBox is a FRITZ!Box read over TR-064 with a FRITZ!OS user that has no
// rights ticked (setup guide §5e): its devices, DHCP leases, firmware updates
// and the WAN state (decision 0080).
type FritzBox struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// Velop is a Linksys Velop mesh read through its main node with the admin
// password: it has no login that can only read (setup guide §5f, decision 0137).
type Velop struct {
	Common   `yaml:",inline"`
	Password string `yaml:"password"`
}

// EdgeOS is a Ubiquiti EdgeRouter read over the API of its own web UI with a
// user of the level Operator, which can't change anything (setup guide §5g).
type EdgeOS struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	// SNMPCommunity, when set, also reads the ARP table over SNMP v2c: the
	// web API doesn't have it (decision 0186).
	SNMPCommunity string `yaml:"snmp_community"`
}

// GenieACS is one TR-069 router read from the GenieACS server it reports to,
// over that server's API (setup guide §5h).
type GenieACS struct {
	Common `yaml:",inline"`
	// DeviceID is the router's ID in GenieACS; empty when it has only one device.
	DeviceID string `yaml:"device_id"`
	// Username and Password are for a proxy in front of the API: GenieACS's
	// own API has no login.
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// PfSense is a pfSense firewall read over the REST API package (v2) with the
// key of a user that has only its read privileges (setup guide §5c).
type PfSense struct {
	Common `yaml:",inline"`
	APIKey string `yaml:"api_key"`
}

// Caddy is a Caddy server read through a read-only window on its admin API
// (GET /config only, behind basic auth; setup guide §11b).
type Caddy struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	TLSPort  int    `yaml:"tls_port"` // where it serves HTTPS (default 443): certificates are read there
}

// NPM is Nginx Proxy Manager, read with a View Only user.
type NPM struct {
	Common   `yaml:",inline"`
	Email    string `yaml:"email"`
	Password string `yaml:"password"`
	TLSPort  int    `yaml:"tls_port"`
}

// Traefik is a Traefik instance's API (read-only by design).
type Traefik struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"` // optional basic auth in front of the API
	Password string `yaml:"password"`
	TLSPort  int    `yaml:"tls_port"`
}

// Cloudflare reads Cloudflare Tunnels with an API token that can only read
// them (Account › Cloudflare Tunnel › Read).
type Cloudflare struct {
	Common    `yaml:",inline"` // url defaults to Cloudflare's API
	APIToken  string           `yaml:"api_token"`
	AccountID string           `yaml:"account_id"` // empty = every account the token can see
}

// Pangolin reads the public resources of one Pangolin organisation through its
// integration API, with a key that may only list them (decision 0158).
type Pangolin struct {
	Common `yaml:",inline"` // url: the integration API's address
	APIKey string           `yaml:"api_key"`
	OrgID  string           `yaml:"org"` // the organisation's ID
}

// Headscale is a Headscale server: the machines of a private network
// (decision 0178). Its API keys can't be limited; only GET is sent.
type Headscale struct {
	Common `yaml:",inline"`
	APIKey string `yaml:"api_key"`
}

// CrowdSec is a CrowdSec Local API: what it blocks (decision 0211), read with
// the key of a bouncer, which can only read.
type CrowdSec struct {
	Common `yaml:",inline"`
	APIKey string `yaml:"api_key"`
}

// NetBird is a NetBird network, hosted or on an own server (decision 0179),
// read with the token of a service user whose role is Auditor or User.
type NetBird struct {
	Common `yaml:",inline"`
	Token  string `yaml:"token"`
}

// Common fields shared by HTTP-based collectors.
type Common struct {
	Name     string `yaml:"name"`
	Enabled  bool   `yaml:"enabled"`
	URL      string `yaml:"url"`
	Insecure bool   `yaml:"insecure"` // skip TLS verification; logged as a warning
	CAFile   string `yaml:"ca_file"`
	// CertSHA256 remembers the server's certificate by its SHA-256: only that
	// one is accepted, and Insecure and CAFile aren't used (decision 0204).
	CertSHA256 string `yaml:"cert_sha256"`
}

// UniFi is a UniFi OS console or self-hosted controller.
type UniFi struct {
	Common   `yaml:",inline"`
	Flavor   string `yaml:"flavor"` // unifi-os | controller
	Site     string `yaml:"site"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
	APIKey   string `yaml:"api_key"`
}

// Omada is one site of a TP-Link Omada controller, read through its Open API
// with a client whose role is Viewer (decision 0175).
type Omada struct {
	Common       `yaml:",inline"`
	Site         string `yaml:"site"` // its name; empty: the controller's first site
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret"`
}

// MikroTik is a RouterOS v7 device reached over REST.
type MikroTik struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// SwOS is a MikroTik switch running SwitchOS, read through its web UI's data
// files (no official API, HTTP only, digest auth). See decision 0004.
type SwOS struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// EasySmart is a TP-Link Easy Smart switch, read through its web page (no API,
// HTTP only, admin account only). See decision 0188.
type EasySmart struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// CUPS is a CUPS print server, read with one IPP request. The URL's port is
// 631 when it names none; username and password are optional.
type CUPS struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// Proxmox is a PVE node or cluster reached with an API token.
type Proxmox struct {
	Common      `yaml:",inline"`
	TokenID     string `yaml:"token_id"` // user@realm!tokenname
	TokenSecret string `yaml:"token_secret"`
}

// TrueNAS is a TrueNAS host reached with an API key.
type TrueNAS struct {
	Common `yaml:",inline"`
	APIKey string `yaml:"api_key"`
	API    string `yaml:"api"` // auto | rest | jsonrpc
}

// Unraid is an Unraid server (7.2+, or the Unraid Connect plugin) read over
// its GraphQL API with a Viewer API key.
type Unraid struct {
	Common `yaml:",inline"`
	APIKey string `yaml:"api_key"`
}

// UniFiDrive is a UniFi NAS (UNAS) read through UniFi Drive with a local
// account of its own (setup guide §6c).
type UniFiDrive struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// Synology is a Synology NAS (DSM 7) read over its Web API with its own user.
type Synology struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// QNAP is a QNAP NAS (QTS, QuTS hero) read over its web pages' CGI calls with
// its own user (decision 0187).
type QNAP struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// Docker is a Docker host's Engine API (M14, decision 0029), read through a
// read-only socket proxy (setup guide §8): tcp://host:port, http(s)://, or a
// local unix:///var/run/docker.sock. Podman's Docker-compatible API works too.
type Docker struct {
	Common `yaml:",inline"`
}

// Kubernetes is a Kubernetes or K3s cluster read over its REST API (GET only).
// URL may be https://host:6443 or "in-cluster" when Rackward runs inside the cluster.
type Kubernetes struct {
	Common     `yaml:",inline"`
	Token      string `yaml:"token"`
	Namespaces string `yaml:"namespaces"`
	// Prometheus with Istio's numbers: the requests between apps are read from it. Optional.
	Prometheus string `yaml:"prometheus"`
}

// Pihole is a Pi-hole v6 server, read over its API with its web password or
// an application password (setup guide §5d). Empty when it has no password.
type Pihole struct {
	Common   `yaml:",inline"`
	Password string `yaml:"password"`
}

// AdGuard is an AdGuard Home server, read over its API with basic auth
// (setup guide §5d).
type AdGuard struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// Technitium is a Technitium DNS Server, read with the API token of a user
// that can only view (setup guide §5d).
type Technitium struct {
	Common `yaml:",inline"`
	Token  string `yaml:"token"`
}

// TelltaleDNS is a TelltaleDNS node, read with an API token of scope read
// (setup guide §5d).
type TelltaleDNS struct {
	Common `yaml:",inline"`
	Token  string `yaml:"token"`
}

// Kea is an ISC Kea DHCPv4 server, by itself (Kea 3) or through 2.x's Control Agent (setup
// guide §5d). Username / password only when the agent has basic auth on.
type Kea struct {
	Common   `yaml:",inline"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// Portainer is a Portainer server (M14, decision 0029): every Docker
// environment it manages, read with an access token (setup guide §8a).
type Portainer struct {
	Common `yaml:",inline"`
	APIKey string `yaml:"api_key"`
}

// DockerManager is a Komodo, Arcane or Dockhand server: every Docker host it
// looks after (decision 0158).
type DockerManager struct {
	Common    `yaml:",inline"`
	APIKey    string `yaml:"api_key"`    // Komodo's key, Arcane's key, Dockhand's token (none without a login)
	APISecret string `yaml:"api_secret"` // Komodo only
}

// SNMP is a device polled over SNMP v2c or v3.
type SNMP struct {
	Name         string `yaml:"name"`
	Enabled      bool   `yaml:"enabled"`
	Target       string `yaml:"target"`
	Version      string `yaml:"version"` // v1 | v2c | v3 (SwitchOS: v1)
	Community    string `yaml:"community"`
	Username     string `yaml:"username"`
	AuthProtocol string `yaml:"auth_protocol"`
	AuthPassword string `yaml:"auth_password"`
	PrivProtocol string `yaml:"priv_protocol"`
	PrivPassword string `yaml:"priv_password"`
}

// Alerts holds notification targets (shoutrrr URLs) and rules (M6, decision 0013).
type Alerts struct {
	// Targets: name → shoutrrr URL. The URLs carry tokens: keep them in env
	// vars (${RACKWARD_NOTIFY_…}). The API and UI only ever show the name and
	// the service (ntfy, telegram…).
	Targets map[string]string `yaml:"targets"`
	Rules   []AlertRule       `yaml:"rules"`
	// GroupWait: a new incident waits this long before its first message, so
	// problems with the same cause that show up meanwhile join it.
	GroupWait time.Duration `yaml:"group_wait"`
	// RecoveryWait: after a root cause clears, how long the things it took
	// down get to come back before the incident is closed anyway (the ones
	// still down then alert on their own).
	RecoveryWait time.Duration `yaml:"recovery_wait"`
}

// AlertRule matches events and sends them to named targets.
type AlertRule struct {
	Name   string     `yaml:"name"`
	Match  AlertMatch `yaml:"match"`
	Notify []string   `yaml:"notify"`
	// Cooldown: after this rule sent a message about something, the next one
	// about the same thing waits until the cooldown is over (and is dropped if
	// the problem cleared by then). nil = DefaultCooldown; 0 = none.
	Cooldown *time.Duration `yaml:"cooldown"`
	// Immediate: send this rule's problems as soon as they're recorded, without
	// waiting for a fresh look or other problems to group with (critical
	// services). Pair it with match.device / match.service.
	Immediate bool `yaml:"immediate"`
	// Remind: tell again this often about a problem that is still open and not
	// acknowledged (decision 0173). 0 = never.
	Remind time.Duration `yaml:"remind"`
}

// DefaultCooldown applies to rules that don't set one.
const DefaultCooldown = 10 * time.Minute

// CooldownOrDefault is the rule's effective cooldown.
func (r AlertRule) CooldownOrDefault() time.Duration {
	if r.Cooldown == nil {
		return DefaultCooldown
	}
	return *r.Cooldown
}

// AlertMatch selects events: by kind, and optionally by the device or service
// they're about. Device and Service are case-insensitive glob patterns
// ("plex*") matched against names and IDs; a guest also matches its host's.
type AlertMatch struct {
	Kind    []string `yaml:"kind"`
	Device  []string `yaml:"device"`
	Service []string `yaml:"service"`
}

// applyLateDefaults runs after the env overlay: defaults that depend on a
// value the environment may set (server.auth).
func (c *Config) applyLateDefaults() {
	if c.Server.Auth == AuthProxy && c.Server.ProxyHeader == "" {
		c.Server.ProxyHeader = "Remote-User"
	}
	if len(c.Server.TrustedProxies) == 0 {
		c.Server.TrustedProxies = []string{"127.0.0.1", "::1"}
	}
}

func (c *Config) applyDefaults() {
	def := func(s *string, v string) {
		if *s == "" {
			*s = v
		}
	}
	defDur := func(d *time.Duration, v time.Duration) {
		if *d == 0 {
			*d = v
		}
	}
	def(&c.Server.Listen, ":8080")
	def(&c.Server.Auth, AuthPassword)
	for i := range c.Collectors.SmartPlug {
		def(&c.Collectors.SmartPlug[i].Type, "auto")
	}
	defDur(&c.Server.SessionTTL, 7*24*time.Hour)
	def(&c.Storage.Path, "./data/rackward.db")
	def(&c.Log.Level, "info")
	def(&c.Log.Format, "text")
	defDur(&c.Schedule.Collectors, 5*time.Minute)
	defDur(&c.Schedule.Checks, 60*time.Second)
	defDur(&c.Schedule.Health, 15*time.Minute)
	defDur(&c.Schedule.CollectorTimeout, 45*time.Second)
	if c.Schedule.GoneAfterCycles == 0 {
		c.Schedule.GoneAfterCycles = 2
	}
	defDur(&c.Retention.CheckResults, 7*24*time.Hour)
	defDur(&c.Retention.CheckRollups, 365*24*time.Hour)
	def(&c.Faceplates.CatalogRef, "master")
	defDur(&c.Services.Rescan, 24*time.Hour)
	defDur(&c.Services.Retry, 20*time.Second)
	defDur(&c.Services.Timeout, 5*time.Second)
	defDur(&c.Alerts.GroupWait, 30*time.Second)
	defDur(&c.Alerts.RecoveryWait, 10*time.Minute)
	c.mediaDefaults()
	c.actionDefaults()
	def(&c.Logs.SyslogListen, ":5514")
	if len(c.Logs.SyslogAllow) == 0 {
		c.Logs.SyslogAllow = append([]string(nil), DefaultSyslogAllow...)
	}
	if c.Logs.SyslogRate == 0 {
		c.Logs.SyslogRate = 200
	}
	def(&c.Logs.SyslogLevel, "notice")
	defDur(&c.Logs.Interval, time.Minute)
	defDur(&c.Logs.Backfill, 24*time.Hour)
	defDur(&c.Logs.Retention, 90*24*time.Hour)
	if c.Logs.MaxEntries == nil {
		n := 500000
		c.Logs.MaxEntries = &n
	}
	defF := func(f *float64, v float64) {
		if *f == 0 {
			*f = v
		}
	}
	defF(&c.Health.StorageWarn, 85)
	defF(&c.Health.StorageDegraded, 95)
	defF(&c.Health.LifeLeftWarn, 10)
	defDur(&c.Health.ScrubMaxAge, 35*24*time.Hour)
	defDur(&c.Health.BackupMaxAge, 8*24*time.Hour)
	defDur(&c.Health.CertWarn, 14*24*time.Hour)
	defDur(&c.Health.CertDegraded, 3*24*time.Hour)
	defDur(&c.Updates.Interval, 24*time.Hour)
	for i := range c.Services.Manual {
		defDur(&c.Services.Manual[i].Interval, c.Schedule.Checks)
		defDur(&c.Services.Manual[i].Timeout, c.Services.Timeout)
	}
	for i := range c.Collectors.UniFi {
		def(&c.Collectors.UniFi[i].Flavor, "unifi-os")
		def(&c.Collectors.UniFi[i].Site, "default")
	}
	for i := range c.Collectors.SwOS {
		def(&c.Collectors.SwOS[i].Username, "admin")
	}
	for i := range c.Collectors.EasySmart {
		def(&c.Collectors.EasySmart[i].Username, "admin")
	}
	for i := range c.Collectors.CUPS {
		if u, err := url.Parse(c.Collectors.CUPS[i].URL); err == nil && u.Hostname() != "" && u.Port() == "" {
			u.Host = net.JoinHostPort(u.Hostname(), "631")
			c.Collectors.CUPS[i].URL = u.String()
		}
	}
	for i := range c.Collectors.Caddy {
		defInt(&c.Collectors.Caddy[i].TLSPort, 443)
	}
	for i := range c.Collectors.NPM {
		defInt(&c.Collectors.NPM[i].TLSPort, 443)
	}
	for i := range c.Collectors.Traefik {
		defInt(&c.Collectors.Traefik[i].TLSPort, 443)
	}
	for i := range c.Collectors.Cloudflare {
		def(&c.Collectors.Cloudflare[i].URL, "https://api.cloudflare.com/client/v4")
	}
	for i := range c.Collectors.TrueNAS {
		def(&c.Collectors.TrueNAS[i].API, "auto")
	}
	for i := range c.Collectors.SNMP {
		def(&c.Collectors.SNMP[i].Version, "v2c")
	}
}

func defInt(p *int, v int) {
	if *p == 0 {
		*p = v
	}
}
