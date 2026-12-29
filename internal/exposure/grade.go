package exposure

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// Levels, worst first.
const (
	LevelDanger  = "danger"  // fix it: an admin UI, a database, SSH, an app without a login…
	LevelWarning = "warning" // look at it: plain HTTP, no login seen, an unknown service
	LevelOK      = "ok"      // nothing wrong Rackward can see
)

// Facts are what's known about where an exposure goes.
type Facts struct {
	Kind     string
	RawPort  bool   // a tunnel's port without a name: not a web page by itself
	Protocol string // tcp | udp | tcp/udp
	Port     int    // the service's port (the forward's internal port, the backend's)
	ExtPort  int    // the port the internet uses
	TLS      bool   // the internet side is TLS (a proxy's HTTPS name, a tunnel)
	Scheme   string // what the service speaks: http | https | tcp | "" (not a known service)
	App      string // the web app recognised on it (M10 fingerprint slug)
	AppName  string
	Status   int  // the HTTP status its page answered (401/403: it asks for a login)
	Resolved bool // the target is a device Rackward knows
	Peer     string
	Login    string // what its proxy asks a visitor for first ("" = not known, model.LoginNone = nothing)
}

// risky ports: a service that shouldn't face the internet, whatever runs it.
var riskyPorts = map[int]string{
	21: "FTP (passwords in the clear)", 22: "SSH", 23: "Telnet (passwords in the clear)", 53: "DNS (an open resolver gets abused)",
	111: "rpcbind", 135: "Windows RPC", 139: "SMB", 161: "SNMP", 445: "SMB", 1433: "SQL Server", 1883: "MQTT",
	2049: "NFS", 2375: "the Docker API without TLS (full control of the host)", 2376: "the Docker API",
	3306: "MySQL / MariaDB", 3389: "Remote Desktop", 5432: "PostgreSQL", 5900: "VNC", 5901: "VNC",
	6379: "Redis", 8006: "the Proxmox VE web UI", 9200: "Elasticsearch", 11211: "memcached", 27017: "MongoDB",
}

// adminApps: apps that manage the lab itself. Their login is the only thing
// between the internet and every machine they control.
var adminApps = map[string]bool{
	"proxmox": true, "proxmox-backup": true, "truenas": true, "unraid": true, "synology": true, "qnap": true,
	"openmediavault": true, "xen-orchestra": true, "esxi": true, "portainer": true, "dockge": true, "komodo": true,
	"arcane": true, "dockhand": true, "pangolin": true,
	"rancher": true, "cockpit": true, "webmin": true, "idrac": true, "ilo": true, "opnsense": true, "pfsense": true,
	"openwrt": true, "edgeos": true, "unifi": true, "omada": true, "routeros": true, "swos": true, "nginx-proxy-manager": true,
	"traefik": true, "zoraxy": true, "pihole": true, "adguard": true, "technitium": true, "telltaledns": true, "rackward": true,
	"meshcentral": true, "guacamole": true, "fritzbox": true,
	"npmplus": true, "proxmox-datacenter-manager": true, "termix": true, "casaos": true, "umbrel": true,
}

// webServers: a start page says which server answers, not what is behind it or whether that asks for a login.
var webServers = map[string]bool{"nginx": true, "apache": true}

// noLogin: apps that answer without asking who you are, out of the box.
var noLogin = map[string]bool{
	"homepage": true, "dashy": true, "homer": true, "heimdall": true, "flaresolverr": true, "byparr": true,
	"prometheus": true, "node-exporter": true, "cadvisor": true, "glances": true, "it-tools": true,
	"librespeed": true, "metube": true, "uptime-kuma-status": true, "speedtest-tracker": true,
}

// Grade says how worrying an exposure is, with the reasons, worst first.
func Grade(f Facts) (string, []string) {
	var danger, warn, ok []string
	switch f.Kind {
	case KindVPN:
		if f.Peer != "" {
			ok = append(ok, "a site-to-site tunnel: accepts only "+f.Peer)
		} else {
			ok = append(ok, "a VPN: a client needs its key to get in")
		}
		return LevelOK, ok
	case KindUPnP:
		warn = append(warn, "opened by a device on its own (UPnP), not by you")
	}
	for _, p := range []int{f.Port, f.ExtPort} {
		if what, bad := riskyPorts[p]; bad && (f.App == "" || p == 2375 || p == 2376) {
			danger = append(danger, fmt.Sprintf("port %d: %s should be reached through a VPN, not opened to the internet", p, what))
			break
		}
	}
	if webServers[f.App] {
		f.App, f.AppName, f.Scheme = "", "", cmp.Or(f.Scheme, "http")
	}
	name := f.AppName
	if name == "" {
		name = f.App
	}
	asks := f.Login != "" && f.Login != model.LoginNone
	if asks {
		ok = append(ok, "asks for a login first: "+f.Login)
	}
	switch {
	case adminApps[f.App] && asks:
		warn = append(warn, name+" manages your lab: a VPN keeps it off the internet altogether")
	case asks: // nobody gets as far as the app without it
	case adminApps[f.App]:
		danger = append(danger, name+" manages your lab: keep it behind a VPN")
	case noLogin[f.App]:
		danger = append(danger, name+" has no login by default: anyone can use it")
	case f.Status == 401 || f.Status == 403:
		ok = append(ok, fmt.Sprintf("asks for a login (HTTP %d)", f.Status))
	case f.App != "":
		ok = append(ok, name+" has its own login")
	}
	web := f.Scheme == "http" || f.Scheme == "https" || f.App != "" || (f.Kind == KindTunnel && !f.RawPort) || f.Kind == KindDomain
	switch {
	case !web:
	case f.TLS || f.Scheme == "https":
		ok = append(ok, "encrypted (HTTPS)")
	default:
		warn = append(warn, "plain HTTP: logins cross the internet unencrypted")
	}
	if web && !asks && f.App == "" && f.Status != 401 && f.Status != 403 {
		if f.Login == model.LoginNone {
			warn = append(warn, "nothing in front asks for a login, and Rackward can't tell whether the app does")
		} else {
			warn = append(warn, "Rackward can't tell whether it asks for a login")
		}
	}
	if !web && len(danger) == 0 && f.Kind != KindUPnP {
		if f.Scheme == "" {
			warn = append(warn, "no service Rackward knows answers there")
		} else {
			warn = append(warn, "not a web page: check what listens on it")
		}
	}
	if !f.Resolved && f.Kind != KindTunnel {
		warn = append(warn, "goes to an address no known device has")
	}
	reasons := append(append(danger, warn...), ok...)
	switch {
	case len(danger) > 0:
		return LevelDanger, reasons
	case len(warn) > 0:
		return LevelWarning, reasons
	}
	return LevelOK, reasons
}

// Rank orders levels: danger 3, warning 2, ok 1.
func Rank(level string) int {
	switch level {
	case LevelDanger:
		return 3
	case LevelWarning:
		return 2
	}
	return 1
}

// ProtoTCP reports whether a protocol includes TCP ("", "any", "tcp", "tcp/udp").
func ProtoTCP(p string) bool {
	p = strings.ToLower(p)
	return p == "" || p == "any" || strings.Contains(p, "tcp")
}
