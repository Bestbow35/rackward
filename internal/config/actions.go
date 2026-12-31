package config

import (
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Actions are the opt-in writes (M26, decisions 0023 and 0042): everything
// Rackward may change somewhere else. Off unless Enabled, and then only what
// an entry's allow list names, with that entry's own address and credential.
type Actions struct {
	Enabled bool          `yaml:"enabled"`
	Timeout time.Duration `yaml:"timeout"` // per action (default 60s)

	WoL ActionWoL `yaml:"wol"`
	// Keyed by the source's name (collectors:), so a device is matched to the
	// entry by the sources that report it.
	Proxmox   map[string]ActionProxmox   `yaml:"proxmox"`
	Docker    map[string]ActionDocker    `yaml:"docker"`
	Portainer map[string]ActionPortainer `yaml:"portainer"`
	UniFi     map[string]ActionUniFi     `yaml:"unifi"`
	// Keyed by the media app's name.
	QBittorrent map[string]ActionQBittorrent `yaml:"qbittorrent"`
	// Keyed by any name: hosts whose services may be restarted over SSH.
	SSH map[string]ActionSSH `yaml:"ssh"`
	// Upgrade isn't needed any more: the helper install.sh --allow-upgrades
	// installs is the switch (decision 0164). Configs that have it still load.
	Upgrade bool `yaml:"upgrade"`
}

// Action kinds.
const (
	ActionKindWoL              = "wol"
	ActionKindGuestPower       = "guest_power"
	ActionKindContainerRestart = "container_restart"
	ActionKindServiceRestart   = "service_restart"
	ActionKindAPReboot         = "ap_reboot"
	ActionKindPortCycle        = "port_cycle"
	ActionKindDownloadPause    = "download_pause"
	ActionKindUpgrade          = "rackward_upgrade"
)

// ActionWoL is Wake-on-LAN: no credential, a magic packet.
type ActionWoL struct {
	Enabled bool `yaml:"enabled"`
	// Broadcast: more addresses to send to (a directed broadcast address of
	// another subnet whose router forwards it).
	Broadcast []string `yaml:"broadcast"`
}

// ActionTarget is what HTTP action entries share: their own address.
type ActionTarget struct {
	Allow      []string `yaml:"allow"`
	URL        string   `yaml:"url"`
	Insecure   bool     `yaml:"insecure"`
	CAFile     string   `yaml:"ca_file"`
	CertSHA256 string   `yaml:"cert_sha256"` // as in Common
}

// ActionProxmox starts and stops guests with its own API token.
type ActionProxmox struct {
	ActionTarget `yaml:",inline"`
	TokenID      string `yaml:"token_id"`
	TokenSecret  string `yaml:"token_secret"`
}

// ActionDocker restarts containers through a Docker API address of its own
// (a second socket proxy that allows restarts). Username / Password: basic
// auth in front of it, if any.
type ActionDocker struct {
	ActionTarget `yaml:",inline"`
	Username     string `yaml:"username"`
	Password     string `yaml:"password"`
}

// ActionPortainer restarts containers with its own access token.
type ActionPortainer struct {
	ActionTarget `yaml:",inline"`
	APIKey       string `yaml:"api_key"`
}

// ActionUniFi reboots access points and power-cycles PoE ports with its own
// local account.
type ActionUniFi struct {
	ActionTarget `yaml:",inline"`
	Flavor       string `yaml:"flavor"` // unifi-os (default) | controller
	Site         string `yaml:"site"`   // default "default"
	Username     string `yaml:"username"`
	Password     string `yaml:"password"`
}

// ActionQBittorrent pauses and resumes every download.
type ActionQBittorrent struct {
	ActionTarget `yaml:",inline"`
	Username     string `yaml:"username"`
	Password     string `yaml:"password"`
}

// ActionSSH restarts listed systemd units on one host.
type ActionSSH struct {
	Allow []string `yaml:"allow"`
	// Device: the inventory device (name or ID) the buttons appear on;
	// empty = the device that has Address.
	Device  string   `yaml:"device"`
	Address string   `yaml:"address"` // host or host:port (default 22)
	User    string   `yaml:"user"`
	KeyFile string   `yaml:"key_file"`
	HostKey string   `yaml:"host_key"` // "ssh-ed25519 AAAA…" (ssh-keyscan)
	Sudo    *bool    `yaml:"sudo"`     // default: true unless user is root
	Units   []string `yaml:"units"`
}

// SudoOn reports whether the command is run through sudo.
func (s ActionSSH) SudoOn() bool {
	if s.Sudo != nil {
		return *s.Sudo
	}
	return s.User != "root"
}

// UnitName is what a systemd unit in actions.ssh may look like: nothing a
// shell would read as more than one word.
var UnitName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9@_.:-]{0,127}$`)

var sshUser = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,31}\$?$`)

func (c *Config) actionDefaults() {
	if c.Actions.Timeout == 0 {
		c.Actions.Timeout = time.Minute
	}
	for k, u := range c.Actions.UniFi {
		if u.Flavor == "" {
			u.Flavor = "unifi-os"
		}
		if u.Site == "" {
			u.Site = "default"
		}
		c.Actions.UniFi[k] = u
	}
}

func sortedNames[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// validateActions checks the actions section. Entries are only checked when
// actions are enabled; every enabled kind is warned about, so check-config
// and every start say what Rackward may change.
func (c *Config) validateActions(v *validator) {
	a := c.Actions
	if a.Timeout < 5*time.Second || a.Timeout > 10*time.Minute {
		v.bad("actions.timeout", "must be between 5s and 10m, got %s", a.Timeout)
	}
	if !a.Enabled {
		return
	}
	if c.Server.Auth == AuthNone {
		v.bad("actions.enabled", "actions need a login: set server.auth to password or proxy (it is none)")
	}
	on := 0
	enabled := func(path, kind, what string) {
		on++
		v.warn(path, "%s is enabled%s: Rackward can change things there (write access)", kind, what)
	}
	if a.WoL.Enabled {
		on++
		v.warn("actions.wol", "wol is enabled: anyone logged in can send Wake-on-LAN packets")
	}
	for i, b := range a.WoL.Broadcast {
		if ip, err := netip.ParseAddr(b); err != nil || !ip.Is4() {
			v.bad("actions.wol.broadcast["+strconv.Itoa(i)+"]", "must be an IPv4 broadcast address, got %q", b)
		}
	}

	// allow checks an entry's allow list against the kinds it can do.
	allow := func(path, name string, got []string, kinds ...string) {
		if len(got) == 0 {
			v.warn(path+".allow", "empty: nothing is enabled for this entry (it can do %s)", strings.Join(kinds, ", "))
			return
		}
		for _, k := range got {
			if !slices.Contains(kinds, k) {
				v.bad(path+".allow", "%q is not something this entry can do (%s)", k, strings.Join(kinds, ", "))
				continue
			}
			enabled(path, k, " for "+name)
		}
	}
	target := func(path string, t ActionTarget, schemes ...string) {
		u, err := url.Parse(t.URL)
		switch {
		case t.URL == "":
			v.bad(path+".url", "required: actions never reuse a source's address")
		case err != nil || !slices.Contains(schemes, u.Scheme) || (u.Host == "" && u.Scheme != "unix"):
			v.bad(path+".url", "must be %s://…, got %q", strings.Join(schemes, ":// or "), t.URL)
		}
		if v.tls(path, t.CertSHA256, t.URL, t.Insecure) {
			v.warn(path+".insecure", "TLS certificate verification is off for an address that receives a write credential")
		}
	}

	read := map[string]Proxmox{}
	for _, p := range c.Collectors.Proxmox {
		read[p.Name] = p
	}
	for _, n := range sortedNames(a.Proxmox) {
		e, path := a.Proxmox[n], "actions.proxmox."+n
		allow(path, n, e.Allow, ActionKindGuestPower)
		target(path, e.ActionTarget, "https", "http")
		if !proxmoxTokenID.MatchString(e.TokenID) {
			v.bad(path+".token_id", "must be user@realm!tokenname, got %q", e.TokenID)
		}
		v.required(path+".token_secret", e.TokenSecret)
		for _, p := range read {
			if e.TokenID != "" && e.TokenID == p.TokenID {
				v.bad(path+".token_id", "is source %q's read token: actions need a token of their own", p.Name)
			}
		}
	}
	for _, n := range sortedNames(a.Docker) {
		e, path := a.Docker[n], "actions.docker."+n
		allow(path, n, e.Allow, ActionKindContainerRestart)
		target(path, e.ActionTarget, "tcp", "http", "https", "unix")
		for _, d := range c.Collectors.Docker {
			if e.URL != "" && sameAddress(e.URL, d.URL) {
				v.bad(path+".url", "is the address source %q reads from: restarts need a socket proxy of their own", d.Name)
			}
		}
	}
	for _, n := range sortedNames(a.Portainer) {
		e, path := a.Portainer[n], "actions.portainer."+n
		allow(path, n, e.Allow, ActionKindContainerRestart)
		target(path, e.ActionTarget, "https", "http")
		v.required(path+".api_key", e.APIKey)
		for _, p := range c.Collectors.Portainer {
			if e.APIKey != "" && e.APIKey == p.APIKey {
				v.bad(path+".api_key", "is source %q's read token: actions need a token of their own", p.Name)
			}
		}
	}
	for _, n := range sortedNames(a.UniFi) {
		e, path := a.UniFi[n], "actions.unifi."+n
		allow(path, n, e.Allow, ActionKindAPReboot, ActionKindPortCycle)
		target(path, e.ActionTarget, "https", "http")
		v.oneOf(path+".flavor", e.Flavor, "unifi-os", "controller")
		v.required(path+".username", e.Username)
		v.required(path+".password", e.Password)
		for _, u := range c.Collectors.UniFi {
			if e.Username != "" && strings.EqualFold(e.Username, u.Username) && sameAddress(e.URL, u.URL) {
				v.bad(path+".username", "is source %q's read account: actions need an account of their own", u.Name)
			}
		}
	}
	for _, n := range sortedNames(a.QBittorrent) {
		e, path := a.QBittorrent[n], "actions.qbittorrent."+n
		allow(path, n, e.Allow, ActionKindDownloadPause)
		target(path, e.ActionTarget, "https", "http")
		v.required(path+".username", e.Username)
		v.required(path+".password", e.Password)
	}
	for _, n := range sortedNames(a.SSH) {
		e, path := a.SSH[n], "actions.ssh."+n
		allow(path, n, e.Allow, ActionKindServiceRestart)
		host := e.Address
		if h, p, err := net.SplitHostPort(e.Address); err == nil {
			host = h
			if x, err := strconv.Atoi(p); err != nil || x < 1 || x > 65535 {
				v.bad(path+".address", "bad port in %q", e.Address)
			}
		}
		if host == "" || strings.ContainsAny(host, " /@") {
			v.bad(path+".address", "must be a host or host:port, got %q", e.Address)
		}
		if !sshUser.MatchString(e.User) {
			v.bad(path+".user", "must be a user name, got %q", e.User)
		}
		v.required(path+".key_file", e.KeyFile)
		f := strings.Fields(e.HostKey)
		if keyed := len(f) >= 2 && (strings.HasPrefix(f[0], "ssh-") || strings.HasPrefix(f[0], "ecdsa-")); !keyed {
			v.bad(path+".host_key", `required: the host's public key, e.g. "ssh-ed25519 AAAA…" (ssh-keyscan -t ed25519 <host>)`)
		}
		if len(e.Units) == 0 {
			v.bad(path+".units", "list the systemd units that may be restarted")
		}
		for _, u := range e.Units {
			if !UnitName.MatchString(u) {
				v.bad(path+".units", "%q is not a unit name (letters, digits and @ _ . : -)", u)
			}
		}
	}
	if a.Upgrade {
		enabled("actions.upgrade", ActionKindUpgrade, "")
	}
	if on == 0 {
		v.warn("actions.enabled", "actions are on but no kind is enabled: nothing changes")
	}
}

// sameAddress compares two URLs by host and port; tcp:// is http.
func sameAddress(a, b string) bool {
	norm := func(s string) string {
		u, err := url.Parse(strings.TrimRight(s, "/"))
		if err != nil {
			return s
		}
		if u.Scheme == "unix" {
			return "unix:" + u.Path
		}
		port := u.Port()
		if port == "" {
			port = map[string]string{"https": "443", "tcp": "2375"}[u.Scheme]
			if port == "" {
				port = "80"
			}
		}
		return strings.ToLower(u.Hostname()) + ":" + port + u.Path
	}
	return a != "" && b != "" && norm(a) == norm(b)
}
