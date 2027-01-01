// Package sources is the list of collectors Rackward reads (decision 0015):
// the ones in config.yaml (read-only here) and the ones added in the UI, whose
// secrets (passwords, tokens, keys) are stored sealed with internal/secret.
// The scheduler asks it for collectors every cycle, so a source added, edited
// or removed in the UI applies on the next cycle, without a restart.
//
// A UI source is built by the same code as a config one: its fields become a
// config holding that single entry (config.OneCollector: defaults and
// validation, no ${ENV} expansion), and the kind's registered factory builds it.
package sources

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/store"
)

// Field describes one setting of a source kind, for the UI's form.
type Field struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Type        string   `json:"type"` // text | password | bool | select
	Required    bool     `json:"required,omitempty"`
	Secret      bool     `json:"secret,omitempty"`
	Options     []string `json:"options,omitempty"`
	Default     any      `json:"default,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Help        string   `json:"help,omitempty"`
}

// KindSpec is a source kind the UI can add.
type KindSpec struct {
	Kind   string  `json:"kind"`
	Label  string  `json:"label"`
	Help   string  `json:"help"`
	Fields []Field `json:"fields"`
	// As: a preset, saved under its own kind but read by this collector with
	// these fields (decision 0060). Empty: the kind is its own collector.
	As string `json:"as,omitempty"`
	// Category, Short, Adds and Guide come from guides.go (decision 0027).
	Category string `json:"category"`
	Short    string `json:"short"`
	Adds     string `json:"adds"`
	Guide    Guide  `json:"guide"`
}

var insecureField = Field{Name: "insecure", Label: "Don't verify the TLS certificate", Type: "bool",
	Help: "Only for a self-signed certificate on a trusted network (logged as a warning). Remembering the certificate below is safer."}

var certField = Field{Name: "cert_sha256", Label: "Remembered certificate (SHA-256)", Type: "text",
	Help: "Filled in for a self-signed certificate: only the server that has it is accepted. It's the SHA-256 fingerprint your browser shows for the certificate. Empty: verified as usual."}

// specs: every kind that has a collector; only registered kinds are offered.
var specs = []KindSpec{
	{Kind: "unifi", Label: "UniFi Network",
		Help: "A UniFi OS console (UDM, UCG, Cloud Key Gen2+) or a self-hosted controller. Use a local account with the View Only role (setup guide §3).",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.1"},
			{Name: "flavor", Label: "Type", Type: "select", Options: []string{"unifi-os", "controller"}, Default: "unifi-os",
				Help: "unifi-os: a UniFi OS console; controller: a self-hosted Network application (usually :8443)."},
			{Name: "site", Label: "Site", Type: "text", Default: "default",
				Help: "default, or the site's code from the browser's address bar."},
			{Name: "username", Label: "Username", Type: "text", Help: "A local View Only account, MFA off."},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			{Name: "api_key", Label: "API key (instead of username + password)", Type: "password", Secret: true,
				Help: "Leave empty: the username and password are the tested way."},
			insecureField,
			certField,
		}},
	{Kind: "omada", Label: "TP-Link Omada",
		Help: "An Omada controller: OC200, OC300, OC400, or the software controller. Read through its Open API with a client that has the Viewer role (setup guide §3a). One source per site.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.3:8043",
				Help: "The software controller uses port 8043; an OC200, OC300 or OC400 needs no port."},
			{Name: "client_id", Label: "Client ID", Type: "text", Required: true},
			{Name: "client_secret", Label: "Client secret", Type: "password", Secret: true, Required: true},
			{Name: "site", Label: "Site", Type: "text", Help: "The site's name. Empty: the controller's first site."},
			insecureField,
			certField,
		}},
	{Kind: "proxmox", Label: "Proxmox VE",
		Help: "A node or cluster, read with an API token that has the PVEAuditor role (setup guide §2).",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.10:8006"},
			{Name: "token_id", Label: "Token ID", Type: "text", Required: true, Placeholder: "rackward@pve!rackward"},
			{Name: "token_secret", Label: "Token secret", Type: "password", Secret: true, Required: true,
				Help: "The UUID shown once when the token was created."},
			insecureField,
			certField,
		}},
	// ESXi is read by the snmp collector (decision 0051); the preset lists it with the servers (decision 0060).
	{Kind: "esxi", As: "snmp", Label: "VMware ESXi",
		Help: "A standalone ESXi host (6.7 or later), read over its own SNMP agent with an SNMPv3 user (setup guide §9b). The agent can't change anything: it has no SET support.",
		Fields: []Field{
			{Name: "target", Label: "Address", Type: "text", Required: true, Placeholder: "10.0.0.20"},
			{Name: "version", Label: "Version", Type: "select", Options: []string{"v3"}, Default: "v3"},
			{Name: "username", Label: "User", Type: "text", Required: true, Default: "rackward",
				Help: "The user created with esxcli system snmp set --users."},
			{Name: "auth_protocol", Label: "Authentication", Type: "select", Options: []string{"SHA"}, Default: "SHA",
				Help: "SHA, which esxcli calls SHA1: the only one ESXi offers."},
			{Name: "auth_password", Label: "Authentication password", Type: "password", Secret: true, Required: true},
			{Name: "priv_protocol", Label: "Privacy", Type: "select", Options: []string{"AES"}, Default: "AES",
				Help: "AES, which esxcli calls AES128: the only one ESXi offers."},
			{Name: "priv_password", Label: "Privacy password", Type: "password", Secret: true, Required: true},
		}},
	{Kind: "mikrotik", Label: "MikroTik RouterOS",
		Help: "RouterOS v7 over its REST API (HTTPS), with a user in a read-only group (setup guide §4).",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.2"},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "swos", Label: "MikroTik SwitchOS",
		Help: "A switch running SwitchOS, read through its web UI (HTTP only, its single admin account; setup guide §5).",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.2"},
			{Name: "username", Label: "Username", Type: "text", Default: "admin"},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
		}},
	{Kind: "tplink_easysmart", Label: "TP-Link Easy Smart",
		Help: "A TP-Link TL-SG108E or TL-SG108PE, read through its web page (HTTP only, its single admin account; setup guide §5h): ports and speed, LAGs, VLANs. It doesn't say which device is on which port.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.8"},
			{Name: "username", Label: "Username", Type: "text", Default: "admin"},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true},
		}},
	// Cisco is read by the snmp collector too (decision 0174); its guide has the commands for its switches and controllers.
	{Kind: "cisco", As: "snmp", Label: "Cisco",
		Help: "A Cisco switch, wireless controller, or access point without a controller, read over SNMP (setup guide §9c): ports, VLANs, the MAC table of every VLAN, neighbours over CDP and LLDP, PoE, access points and who is on their Wi-Fi. Read-only: GET requests only. One source per switch or controller.",
		Fields: []Field{
			{Name: "target", Label: "Address", Type: "text", Required: true, Placeholder: "10.0.0.2"},
			{Name: "version", Label: "Version", Type: "select", Options: []string{"v2c", "v3"}, Default: "v2c",
				Help: "v2c: a read-only community. v3: a user with two passwords, encrypted on the way."},
			{Name: "community", Label: "Community (v2c)", Type: "password", Secret: true},
			{Name: "username", Label: "User (v3)", Type: "text"},
			{Name: "auth_protocol", Label: "Authentication (v3)", Type: "select",
				Options: []string{"", "SHA", "SHA224", "SHA256", "SHA384", "SHA512", "MD5"}, Help: "\"auth sha\" on the switch is SHA here."},
			{Name: "auth_password", Label: "Authentication password (v3)", Type: "password", Secret: true},
			{Name: "priv_protocol", Label: "Privacy (v3)", Type: "select",
				Options: []string{"", "AES", "AES192", "AES256", "AES192C", "AES256C", "DES"},
				Help:    "\"priv aes 128\" is AES here; \"priv aes 192\" and \"priv aes 256\" are AES192C and AES256C."},
			{Name: "priv_password", Label: "Privacy password (v3)", Type: "password", Secret: true},
		}},
	{Kind: "snmp", Label: "SNMP device",
		Help: "Any switch, router, UPS, PDU or VMware ESXi host that answers SNMP (v3 preferred; SwitchOS: v1/v2c). Reads ports, LLDP neighbours, the MAC table, VLANs and the model; a UPS's battery, runtime and load, a PDU's outlets; an ESXi host's VMs and datastores (or add it under Servers → VMware ESXi, with its settings filled in). Read-only: GET requests only (setup guide §9, §9b, §14g).",
		Fields: []Field{
			{Name: "target", Label: "Address", Type: "text", Required: true, Placeholder: "10.0.0.3 (or 10.0.0.3:161)"},
			{Name: "version", Label: "Version", Type: "select", Options: []string{"v2c", "v3", "v1"}, Default: "v2c"},
			{Name: "community", Label: "Community (v1 / v2c)", Type: "password", Secret: true},
			{Name: "username", Label: "User (v3)", Type: "text"},
			{Name: "auth_protocol", Label: "Authentication (v3)", Type: "select",
				Options: []string{"", "SHA", "SHA224", "SHA256", "SHA384", "SHA512", "MD5"}},
			{Name: "auth_password", Label: "Authentication password (v3)", Type: "password", Secret: true},
			{Name: "priv_protocol", Label: "Privacy (v3)", Type: "select",
				Options: []string{"", "AES", "AES192", "AES256", "AES192C", "AES256C", "DES"}},
			{Name: "priv_password", Label: "Privacy password (v3)", Type: "password", Secret: true},
		}},
	{Kind: "openwrt", Label: "OpenWrt",
		Help: "An OpenWrt router over ubus (LuCI's /ubus), as an rpcd login with a read-only ACL (setup guide §5a): interfaces, VLANs, WAN, ARP, DHCP leases, port forwards, WireGuard peers.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.1"},
			{Name: "username", Label: "Username", Type: "text", Required: true, Default: "rackward"},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "opnsense", Label: "OPNsense",
		Help: "An OPNsense firewall over its API, with the key and secret of a user that has only the pages Rackward reads (setup guide §5b). Rackward sends GET requests only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.1"},
			{Name: "api_key", Label: "API key", Type: "password", Secret: true, Required: true},
			{Name: "api_secret", Label: "API secret", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "pfsense", Label: "pfSense",
		Help: "A pfSense firewall with the REST API package (v2), with the key of a user that has only its read privileges (setup guide §5c). Rackward sends GET requests only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.1"},
			{Name: "api_key", Label: "API key", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "fritzbox", Label: "FRITZ!Box",
		Help: "A FRITZ!Box over TR-064, with a FRITZ!OS user that has no rights ticked (setup guide §5e): its devices and how they connect, DHCP leases, firmware updates and the internet connection. Rackward sends only the read actions that need no rights.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.1",
				Help: "The box's address. Rackward talks to TR-064 on port 49000 (http) or 49443 (https) unless you give another port."},
			{Name: "username", Label: "Username", Type: "text", Required: true, Default: "rackward"},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "velop", Label: "Linksys Velop",
		Help: "A Linksys Velop mesh (setup guide §5f): its nodes, which node each device is on and over Wi-Fi or cable, signal, DHCP leases, firmware updates and the internet connection. It needs the admin password, because a Velop has no login that can only read; Rackward sends only a fixed list of reads.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.1",
				Help: "The main (parent) node's address: usually the router's."},
			{Name: "password", Label: "Admin password", Type: "password", Secret: true, Required: true,
				Help: "The one for the Velop's own web page, not your Linksys cloud account."},
			insecureField,
			certField,
		}},
	{Kind: "edgeos", Label: "Ubiquiti EdgeRouter",
		Help: "An EdgeRouter (EdgeOS) over the API of its own web page, with a user of the level Operator (setup guide §5g): ports, networks and VLANs, the internet connection, DHCP leases and reservations, port forwards. Rackward sends GET requests only, plus the login and one subscription to the port state. With an SNMP community it also reads the devices behind the router.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.1"},
			{Name: "username", Label: "Username", Type: "text", Required: true, Default: "rackward"},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true},
			{Name: "snmp_community", Label: "SNMP community (optional)", Type: "password", Secret: true,
				Help: "Finds the devices behind the router: only its SNMP agent (System → SNMP Agent) gives the ARP table. Leave empty if the router is also added as an SNMP device."},
			insecureField,
			certField,
		}},
	{Kind: "genieacs", Label: "TR-069 router (GenieACS)",
		Help: "A router with TR-069 management, read from the GenieACS server it reports to (setup guide §5h): model and firmware, ports, networks, the internet connection, DHCP, connected devices, port forwards, Wi-Fi and its settings. Rackward sends GET requests only. One source per router.",
		Fields: []Field{
			{Name: "url", Label: "GenieACS API address", Type: "text", Required: true, Placeholder: "http://10.0.0.5:7557",
				Help: "GenieACS's API, port 7557 by default. Not its web page (3000), and not the address the router reports to (7547)."},
			{Name: "device_id", Label: "Device ID (optional)", Type: "text", Placeholder: "00AABB-Router-SERIAL0001",
				Help: "The router's ID on GenieACS's Devices page. Leave empty if GenieACS has only one device."},
			{Name: "username", Label: "Username (optional)", Type: "text",
				Help: "Only if a proxy in front of the API asks for a login: GenieACS's API has none of its own. These aren't the router's ACS username and password."},
			{Name: "password", Label: "Password (optional)", Type: "password", Secret: true},
			insecureField,
			certField,
		}},
	{Kind: "pihole", Label: "Pi-hole",
		Help: "A Pi-hole v6 server over its API (setup guide §5d): local DNS records, upstreams, blocking on/off, DHCP pool, leases and reservations. Its names name your devices; its DNS port is checked.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.5"},
			{Name: "password", Label: "App password", Type: "password", Secret: true,
				Help: "Settings → Web interface / API → Configure app password. Leave empty if your Pi-hole has no password."},
			insecureField,
			certField,
		}},
	{Kind: "adguard", Label: "AdGuard Home",
		Help: "An AdGuard Home server over its API (setup guide §5d): DNS rewrites, upstreams, protection on/off, DHCP, leases, named clients. GET only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.6:3000"},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "technitium", Label: "Technitium DNS",
		Help: "A Technitium DNS Server, with the API token of a user that can only view (setup guide §5d): zones, forwarders, blocking, DHCP scopes and leases. GET only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.7:5380"},
			{Name: "token", Label: "API token", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "telltaledns", Label: "TelltaleDNS",
		Help: "A TelltaleDNS node, with an API token of scope read (setup guide §5d): local names, upstreams, blocking, and the names it knows your devices by. GET only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.9:8053"},
			{Name: "token", Label: "API token", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "kea", Label: "Kea DHCP",
		Help: "An ISC Kea DHCPv4 server (setup guide §5d): subnets, pools, reservations and leases. Rackward sends only config-get and lease4-get-all.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.8:8004", Help: "Kea 3: the DHCP server's own http socket. Kea 2.x: its Control Agent, port 8000."},
			{Name: "username", Label: "Username", Type: "text", Help: "Only if you turned basic auth on."},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			insecureField,
			certField,
		}},
	{Kind: "pbs", Label: "Proxmox Backup Server",
		Help: "A Proxmox Backup Server, read with an API token that has the Audit role (setup guide §14d): datastores, the newest backup of every guest and host, verify, prune, sync and garbage-collection jobs. GET only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.12:8007"},
			{Name: "token_id", Label: "Token ID", Type: "text", Required: true, Placeholder: "rackward@pbs!rackward"},
			{Name: "token_secret", Label: "Token secret", Type: "password", Secret: true, Required: true,
				Help: "The UUID shown once when the token was created."},
			insecureField,
			certField,
		}},
	{Kind: "backup_status", Label: "Backup status file (restic, Borg)",
		Help: "A JSON file your backup script writes: restic snapshots --json, borg list --json, or Rackward's own format to report failures (setup guide §14d). Read over HTTP(S) or from a path on the Rackward host.",
		Fields: []Field{
			{Name: "url", Label: "Address or file", Type: "text", Required: true, Placeholder: "https://10.0.0.20/restic-status.json or file:///var/lib/backup/status.json"},
			{Name: "username", Label: "Username", Type: "text", Help: "Only if the web server asks for one."},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			insecureField,
			certField,
		}},
	{Kind: "duplicati", Label: "Duplicati",
		Help: "Duplicati 2.1 or newer: every backup job with its last good run and why it failed (setup guide §14d). Only reads, after a login.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.21:8200"},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true, Help: "The password of Duplicati's own page."},
			insecureField,
			certField,
		}},
	{Kind: "kopia", Label: "Kopia server",
		Help: "A Kopia server: every folder it backs up, with its last snapshot (setup guide §14d). GET only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.21:51515"},
			{Name: "username", Label: "Username", Type: "text", Help: "The one given with --server-username."},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			insecureField,
			certField,
		}},
	{Kind: "backrest", Label: "Backrest (restic)",
		Help: "Backrest, the web page for restic: every plan with its last runs (setup guide §14d). One call, and it only reads.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.21:9898"},
			{Name: "username", Label: "Username", Type: "text", Help: "Leave both empty when Backrest asks for no login."},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			insecureField,
			certField,
		}},
	{Kind: "urbackup", Label: "UrBackup server",
		Help: "An UrBackup server: every computer with its last file and image backup (setup guide §14d). Only reads, after a login.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.21:55414"},
			{Name: "username", Label: "Username", Type: "text", Help: "A user that may only see the status. Leave both empty when UrBackup asks for no login."},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			insecureField,
			certField,
		}},
	{Kind: "zerobyte", Label: "Zerobyte",
		Help: "Zerobyte: every backup with its last run, and its copies to other repositories (setup guide §14d). GET only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.21:4096"},
			{Name: "api_key", Label: "API key", Type: "password", Secret: true, Required: true, Help: "From the account that made the backups."},
			insecureField,
			certField,
		}},
	{Kind: "healthchecks", Label: "Healthchecks",
		Help: "A Healthchecks project, hosted or your own: every job that calls it, and which one failed or didn't call (setup guide §14d). GET only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://healthchecks.io"},
			{Name: "api_key", Label: "Read-only API key", Type: "password", Secret: true, Required: true},
			{Name: "tag", Label: "Only with this tag", Type: "text", Placeholder: "backup", Help: "Everything read here is shown as a backup. If the project watches other jobs too, give the backups a tag and write it here. Empty: every check."},
			insecureField,
			certField,
		}},
	{Kind: "node_exporter", Label: "Linux host (node_exporter)",
		Help: "Any Linux machine, through Prometheus's node_exporter: disks, temperatures, processor and memory, waiting updates and whether a restart is needed (setup guide §7a). GET only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "10.0.0.30", Help: "The host's address. node_exporter answers on port 9100 unless you changed it: then write 10.0.0.30:9200."},
			{Name: "username", Label: "Username", Type: "text", Help: "Only if you gave node_exporter a login."},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			insecureField,
			certField,
		}},
	{Kind: "nut", Label: "UPS via NUT",
		Help: "A Network UPS Tools server (upsd) and every UPS it watches: on battery, charge, runtime, load, watts, who shuts down on it. Read with LIST commands only, no login (setup guide §14g).",
		Fields: []Field{
			{Name: "target", Label: "Address of the NUT server", Type: "text", Required: true, Placeholder: "10.0.0.5 (or 10.0.0.5:3493)"},
		}},
	{Kind: "cups", Label: "CUPS printers",
		Help: "A CUPS print server: its USB printers, on the map with their machine, and names for network printers. Asks only for the list of printers, never print jobs (setup guide §7b).",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.11:631", Help: "The address of the machine the printer is plugged into, not localhost"},
			{Name: "username", Label: "Username", Type: "text"},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			insecureField,
			certField,
		}},
	{Kind: "smartplug", Label: "Smart plug (Shelly, Tasmota)",
		Help: "One smart plug with a meter, over its local HTTP API: watts, energy, relay on/off. Never switches it (setup guide §14g).",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.40"},
			{Name: "type", Label: "Type", Type: "select", Options: []string{"auto", "shelly", "tasmota"}, Default: "auto"},
			{Name: "username", Label: "Username", Type: "text", Help: "Only if the plug has a password: admin for Shelly and Tasmota."},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
		}},
	{Kind: "redfish", Label: "Server controller (Redfish: iDRAC, iLO…)",
		Help: "A server's management controller over Redfish with a read-only account: watts, temperatures, fans, power supplies and power state. GET only (setup guide §14g).",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.20"},
			{Name: "username", Label: "Username", Type: "text", Required: true, Placeholder: "rackward"},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "ilo", Label: "HP iLO 3 (ProLiant G7)",
		Help: "The management controller of an older HP server, which has no Redfish, over its XML interface with an account that may only log in (setup guide §14g). For iLO 4 and newer add a Server controller (Redfish) instead.",
		Fields: []Field{
			{Name: "url", Label: "Address of the iLO", Type: "text", Required: true, Placeholder: "https://10.0.0.22",
				Help: "The iLO's own address, not the server's."},
			{Name: "username", Label: "Login name", Type: "text", Required: true, Placeholder: "rackward"},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "caddy", Label: "Caddy",
		Help: "A Caddy reverse proxy, read through a read-only window on its admin API (GET /config/apps/http only, with a password; setup guide §11b). Its certificates are read on its HTTPS port.",
		Fields: []Field{
			{Name: "url", Label: "Address of the read-only window", Type: "text", Required: true, Placeholder: "http://10.0.0.30:2020"},
			{Name: "username", Label: "Username", Type: "text", Default: "rackward"},
			{Name: "password", Label: "Password", Type: "password", Secret: true},
			{Name: "tls_port", Label: "HTTPS port", Type: "number", Default: 443},
			insecureField,
			certField,
		}},
	{Kind: "npm", Label: "Nginx Proxy Manager",
		Help: "Nginx Proxy Manager, read with a user whose Proxy Hosts and Certificates permissions are View Only (setup guide §11b).",
		Fields: []Field{
			{Name: "url", Label: "Address (admin port)", Type: "text", Required: true, Placeholder: "http://10.0.0.31:81"},
			{Name: "email", Label: "User's email", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true},
			{Name: "tls_port", Label: "HTTPS port", Type: "number", Default: 443},
			insecureField,
			certField,
		}},
	{Kind: "traefik", Label: "Traefik",
		Help: "Traefik's API (read-only by design), with basic auth if you put it behind one (setup guide §11b).",
		Fields: []Field{
			{Name: "url", Label: "API address", Type: "text", Required: true, Placeholder: "http://10.0.0.32:8080"},
			{Name: "username", Label: "Username (optional)", Type: "text"},
			{Name: "password", Label: "Password (optional)", Type: "password", Secret: true},
			{Name: "tls_port", Label: "HTTPS port", Type: "number", Default: 443},
			insecureField,
			certField,
		}},
	{Kind: "cloudflare", Label: "Cloudflare Tunnel",
		Help: "Your Cloudflare Tunnels' public hostnames, read with an API token that can only read tunnels (Account › Cloudflare Tunnel › Read; setup guide §11b).",
		Fields: []Field{
			{Name: "api_token", Label: "API token", Type: "password", Secret: true, Required: true},
			{Name: "account_id", Label: "Account ID", Type: "text",
				Help: "On your account's home page in the Cloudflare dashboard. A token that can only read tunnels can't look it up itself."},
		}},
	{Kind: "crowdsec", Label: "CrowdSec",
		Help: "Which addresses it blocks and why, next to what the internet can reach, and whether one of them is yours (setup guide §11e). A bouncer's key, which can only read.",
		Fields: []Field{
			{Name: "url", Label: "Address of its Local API", Type: "text", Required: true, Placeholder: "http://10.0.0.5:8080"},
			{Name: "api_key", Label: "Bouncer key", Type: "password", Secret: true, Required: true, Help: "On the CrowdSec host: cscli bouncers add rackward"},
			insecureField,
			certField,
		}},
	{Kind: "headscale", Label: "Headscale",
		Help: "Your own server for a private network with the Tailscale apps: every machine in it, what is open through which one, and whose key runs out soon (setup guide §11c). GET only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://headscale.example.com"},
			{Name: "api_key", Label: "API key", Type: "password", Secret: true, Required: true, Help: "On the server: headscale apikeys create --expiration 365d"},
			insecureField,
			certField,
		}},
	{Kind: "netbird", Label: "NetBird",
		Help: "A NetBird network, hosted or on your own server: every machine in it, what is open through which one, and sign-ins that run out soon, with a token that can only look (setup guide §11d).",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://api.netbird.io",
				Help: "The hosted service: https://api.netbird.io. Your own server: the address of its dashboard."},
			{Name: "token", Label: "Access token", Type: "password", Secret: true, Required: true, Help: "Of a service user with the role Auditor or User, not Admin"},
			insecureField,
			certField,
		}},
	{Kind: "pangolin", Label: "Pangolin",
		Help: "The public names and ports of a Pangolin server, where each one leads and whether visitors must sign in first, with an API key that can only list them (setup guide §11b). GET only.",
		Fields: []Field{
			{Name: "url", Label: "Integration API address", Type: "text", Required: true, Placeholder: "https://api.example.com",
				Help: "The integration API, not the dashboard. It is off until you switch it on; the guide says how."},
			{Name: "api_key", Label: "API key", Type: "password", Secret: true, Required: true},
			{Name: "org", Label: "Organization ID", Type: "text", Required: true, Placeholder: "home",
				Help: "In the dashboard's address, after the domain: https://pangolin.example.com/home/settings → home."},
			insecureField,
			certField,
		}},
	{Kind: "truenas", Label: "TrueNAS",
		Help: "TrueNAS 25.04 or newer over its JSON-RPC API, with an API key of a Read-only Administrator user (setup guide §6).",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.20",
				Help: "Use https://: TrueNAS revokes a key sent over http."},
			{Name: "api_key", Label: "API key", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "docker", Label: "Docker host",
		Help: "A Docker (or Podman) host's Engine API through a read-only socket proxy (setup guide §8): its containers, their images, published ports, networks and health checks. GET only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "tcp://10.0.0.30:2375",
				Help: "The socket proxy: tcp://<host>:2375. unix:///var/run/docker.sock only for Docker on the Rackward host itself."},
			insecureField,
			certField,
		}},
	{Kind: "kubernetes", Label: "Kubernetes / K3s",
		Help: "A Kubernetes or K3s cluster: its nodes, its apps and what they use, open ports and Ingress and HTTPRoute names, with a read-only ServiceAccount token (setup guide §8b). GET only.",
		Fields: []Field{
			{Name: "url", Label: "API server", Type: "text", Required: true, Placeholder: "https://10.0.0.10:6443",
				Help: "The address of the Kubernetes API: a control plane node, usually port 6443."},
			{Name: "token", Label: "Bearer token", Type: "password", Secret: true,
				Help: "The token of a ServiceAccount that can only read. The guide has the commands."},
			{Name: "namespaces", Label: "Namespaces (optional)", Type: "text", Placeholder: "default,monitoring,apps",
				Help: "Only these, separated by commas. Leave empty for all."},
			{Name: "prometheus", Label: "Prometheus with Istio's numbers (optional)", Type: "text", Placeholder: "http://10.0.0.10:9090",
				Help: "Only if the cluster has Istio: the Cluster page then shows how many requests go between apps. No login is sent. The remembered certificate below is only the cluster's: use http:// here, or an https:// address whose certificate this host trusts."},
			insecureField,
			certField,
		}},
	{Kind: "portainer", Label: "Portainer",
		Help: "A Portainer server: every Docker environment it manages, with an access token (setup guide §8a). GET only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.32:9443"},
			{Name: "api_key", Label: "Access token", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "komodo", Label: "Komodo",
		Help: "A Komodo Core: the containers of every server it looks after, with the key of a user that can only read (setup guide §8c).",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.33:9120"},
			{Name: "api_key", Label: "API key", Type: "password", Secret: true, Required: true},
			{Name: "api_secret", Label: "API secret", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "arcane", Label: "Arcane",
		Help: "An Arcane server: the containers of every environment it looks after, with an API key that can only read (setup guide §8c). GET only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.34:3552"},
			{Name: "api_key", Label: "API key", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "dockhand", Label: "Dockhand",
		Help: "A Dockhand server: the containers of every environment it looks after, with an API token (setup guide §8c). GET only.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "http://10.0.0.35:3000"},
			{Name: "api_key", Label: "API token", Type: "password", Secret: true,
				Help: "Leave it empty only if your Dockhand has no login."},
			insecureField,
			certField,
		}},
	{Kind: "unraid", Label: "Unraid",
		Help: "Unraid 7.2 or newer (or the Unraid Connect plugin) over its API, with an API key that has the Viewer role (setup guide §6a).",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.21"},
			{Name: "api_key", Label: "API key", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "synology", Label: "Synology",
		Help: "A Synology NAS on DSM 7, with its own user for Rackward (setup guide §6b). Disks and volumes need that user in the administrators group; Rackward only reads.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.22:5001"},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "qnap", Label: "QNAP",
		Help: "A QNAP NAS on QTS or QuTS hero, with its own user for Rackward (setup guide §6d). That user needs the System Monitoring role; Rackward only reads.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.24"},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "unifi_drive", Label: "UniFi NAS (UNAS)",
		Help: "A UniFi NAS running UniFi Drive, with a local account on the NAS itself (setup guide §6c). Not your gateway: that is the UniFi Network source.",
		Fields: []Field{
			{Name: "url", Label: "Address", Type: "text", Required: true, Placeholder: "https://10.0.0.23",
				Help: "The NAS's own address, not your gateway's."},
			{Name: "username", Label: "Username", Type: "text", Required: true},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "msa", Label: "HP P2000 / MSA disk array",
		Help: "An HP P2000 G3 (or an MSA with the same XML API) through one of its management ports, with a user of the level monitor (setup guide §6e).",
		Fields: []Field{
			{Name: "url", Label: "Address of a management port", Type: "text", Required: true, Placeholder: "https://10.0.0.41",
				Help: "Either controller's network port. How the servers are attached (SAS, FC, iSCSI) makes no difference."},
			{Name: "username", Label: "Username", Type: "text", Required: true, Placeholder: "rackward"},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true},
			insecureField,
			certField,
		}},
	{Kind: "storwize", Label: "IBM Storwize",
		Help: "An IBM Storwize V3500, V3700, V5000 or V7000 over SSH, with a user of its Monitor group (setup guide §6f).",
		Fields: []Field{
			{Name: "target", Label: "Management address", Type: "text", Required: true, Placeholder: "10.0.0.51 (or 10.0.0.51:22)"},
			{Name: "username", Label: "Username", Type: "text", Required: true, Placeholder: "rackward"},
			{Name: "password", Label: "Password", Type: "password", Secret: true, Required: true},
			{Name: "host_key", Label: "SSH key fingerprint", Type: "text", Placeholder: "SHA256:…",
				Help: "Leave it empty and press Test: the message shows the system's fingerprint to copy here. The password isn't sent before it matches."},
		}},
}

func spec(kind string) (KindSpec, bool) {
	for _, s := range specs {
		if s.Kind == kind && slices.Contains(collector.Kinds(), collectorKind(kind)) {
			return s, true
		}
	}
	return KindSpec{}, false
}

// collectorKind is the collector that reads a kind: a preset's (As), else the
// kind's own. A source keeps its preset's kind in the store, so the app shows
// it as added (decision 0060).
func collectorKind(kind string) string {
	for _, s := range specs {
		if s.Kind == kind && s.As != "" {
			return s.As
		}
	}
	return kind
}

// Kinds lists the kinds the UI can add, with their setup guides.
func Kinds() []KindSpec {
	var out []KindSpec
	for _, s := range specs {
		if _, ok := spec(s.Kind); ok {
			g := guides[s.Kind]
			s.Category, s.Short, s.Adds, s.Guide = g.Category, g.Short, g.Adds, g.Guide
			s.Guide.Tips = append(slices.Clone(g.Guide.Tips), addressTips(s.Kind, s.Fields)...)
			out = append(out, s)
		}
	}
	return out
}

// addressTips are what a Test can say about any source reached at a web
// address, whatever answers there.
func addressTips(kind string, fields []Field) []string {
	has := func(name string) bool {
		return slices.ContainsFunc(fields, func(f Field) bool { return f.Name == name })
	}
	if !has("url") {
		return nil
	}
	var out []string
	if kind != "backup_status" { // its address is a file's, path and all
		out = append(out, "Write the address like the example in the field, without anything the browser shows after the port.")
	}
	out = append(out,
		"\"connection refused\": nothing listens on that port, or the device only allows other addresses.",
		"\"deadline exceeded\" or \"i/o timeout\": wrong address, or a firewall between the Rackward host and it.",
		"\"no such host\": the Rackward host can't resolve the name. Use the IP address.",
		"\"server gave HTTP response to HTTPS client\": the address should start with http://.",
		"\"HTTP 301\" or \"HTTP 302\": it redirects, which Rackward doesn't follow. Use the address you're sent to (often https://).")
	if has("insecure") {
		out = append(out, "\"x509\" or \"certificate\": it can't be verified. See the note under \"Don't verify the TLS certificate\".",
			"\"isn't the remembered one\": the server has a new certificate, or something else answers there. If you renewed it, press Check the certificate and remember the new one.")
	}
	return out
}

// Store is what the catalog needs from the database.
type Store interface {
	Sources(ctx context.Context) ([]store.Source, error)
	AddSource(ctx context.Context, x store.Source) error
	UpdateSource(ctx context.Context, x store.Source) error
	DeleteSource(ctx context.Context, name string) error
}

// Catalog lists, builds and edits sources.
type Catalog struct {
	Config  *config.Config // config.yaml sources (built once)
	Store   Store
	Box     *secret.Box
	Timeout time.Duration // a test run's limit (schedule.collector_timeout)
	Log     *slog.Logger
	Changed func() // a source was added, edited or removed (run a cycle)

	mu      sync.Mutex
	cfgOnce sync.Once
	cfgColl []collector.Collector
	cfgErr  error
	cache   map[string]collector.Collector // fingerprint → built UI collector
}

// Where a source comes from.
const (
	FromConfig = "config"
	FromUI     = "ui"
)

// Info is a source as the UI may see it: never a secret.
type Info struct {
	Name        string          `json:"name"`
	Kind        string          `json:"kind"`
	From        string          `json:"from"`
	Enabled     bool            `json:"enabled"`
	Fields      map[string]any  `json:"fields"`  // non-secret settings
	SecretsSet  map[string]bool `json:"secrets"` // which secret fields have a value
	SecretError string          `json:"secret_error,omitempty"`
}

// Input is an add/edit from the UI. Secrets: nil value = keep the stored
// one, "" = clear it, anything else = replace it.
type Input struct {
	Name    string             `json:"name"`
	Kind    string             `json:"kind"`
	Fields  map[string]any     `json:"fields"`
	Secrets map[string]*string `json:"secrets"`
	Enabled *bool              `json:"enabled,omitempty"`
}

// ErrInvalid wraps field problems.
type ErrInvalid struct{ Problems []config.FieldProblem }

func (e *ErrInvalid) Error() string {
	var parts []string
	for _, p := range e.Problems {
		if p.Field == "" {
			parts = append(parts, p.Message)
		} else {
			parts = append(parts, p.Field+": "+p.Message)
		}
	}
	return strings.Join(parts, "; ")
}

// Errors for the API.
var (
	ErrFromConfig = errors.New("this source is defined in config.yaml: edit it there")
	ErrNoBox      = errors.New("no secret key: sources can't be added in the UI")
	ErrKind       = errors.New("unknown source kind")
)

var reName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._()-]{0,62}$`)

func (c *Catalog) log() *slog.Logger {
	if c.Log == nil {
		return slog.Default()
	}
	return c.Log
}

func sealContext(name string) func(field string) string {
	return func(field string) string { return "source:" + strings.ToLower(name) + ":" + field }
}

// configEntries lists config.yaml's collectors as kind + field maps.
func (c *Catalog) configEntries() []struct {
	kind   string
	fields map[string]any
} {
	var out []struct {
		kind   string
		fields map[string]any
	}
	if c.Config == nil {
		return out
	}
	add := func(kind string, entries any) {
		b, err := yaml.Marshal(entries)
		if err != nil {
			return
		}
		var list []map[string]any
		if yaml.Unmarshal(b, &list) != nil {
			return
		}
		for _, m := range list {
			out = append(out, struct {
				kind   string
				fields map[string]any
			}{kind, m})
		}
	}
	cc := c.Config.Collectors
	add("unifi", cc.UniFi)
	add("omada", cc.Omada)
	add("mikrotik", cc.MikroTik)
	add("swos", cc.SwOS)
	add("tplink_easysmart", cc.EasySmart)
	add("proxmox", cc.Proxmox)
	add("truenas", cc.TrueNAS)
	add("unraid", cc.Unraid)
	add("synology", cc.Synology)
	add("qnap", cc.QNAP)
	add("unifi_drive", cc.UniFiDrive)
	add("docker", cc.Docker)
	add("kubernetes", cc.Kubernetes)
	add("snmp", cc.SNMP)
	add("caddy", cc.Caddy)
	add("npm", cc.NPM)
	add("traefik", cc.Traefik)
	add("cloudflare", cc.Cloudflare)
	add("pangolin", cc.Pangolin)
	add("crowdsec", cc.CrowdSec)
	add("headscale", cc.Headscale)
	add("netbird", cc.NetBird)
	add("openwrt", cc.OpenWrt)
	add("opnsense", cc.OPNsense)
	add("pfsense", cc.PfSense)
	add("fritzbox", cc.FritzBox)
	add("velop", cc.Velop)
	add("edgeos", cc.EdgeOS)
	add("genieacs", cc.GenieACS)
	add("portainer", cc.Portainer)
	add("komodo", cc.Komodo)
	add("arcane", cc.Arcane)
	add("dockhand", cc.Dockhand)
	add("pihole", cc.Pihole)
	add("adguard", cc.AdGuard)
	add("technitium", cc.Technitium)
	add("telltaledns", cc.TelltaleDNS)
	add("kea", cc.Kea)
	add("pbs", cc.PBS)
	add("backup_status", cc.BackupStatus)
	add("duplicati", cc.Duplicati)
	add("kopia", cc.Kopia)
	add("backrest", cc.Backrest)
	add("urbackup", cc.UrBackup)
	add("zerobyte", cc.Zerobyte)
	add("healthchecks", cc.Healthchecks)
	add("node_exporter", cc.NodeExporter)
	add("nut", cc.NUT)
	add("cups", cc.CUPS)
	add("smartplug", cc.SmartPlug)
	add("redfish", cc.Redfish)
	add("ilo", cc.ILO)
	add("msa", cc.MSA)
	add("storwize", cc.Storwize)
	return out
}

var allSecretNames = []string{"password", "api_key", "token_secret", "community", "auth_password", "priv_password", "api_token", "api_secret", "token"}

func (c *Catalog) configNames() map[string]bool {
	out := map[string]bool{}
	for _, e := range c.configEntries() {
		if n, _ := e.fields["name"].(string); n != "" {
			out[strings.ToLower(n)] = true
		}
	}
	return out
}

// List returns every source: config ones first.
func (c *Catalog) List(ctx context.Context) ([]Info, error) {
	var out []Info
	for _, e := range c.configEntries() {
		info := Info{Kind: e.kind, From: FromConfig, Fields: map[string]any{}, SecretsSet: map[string]bool{}}
		for k, v := range e.fields {
			switch {
			case k == "name":
				info.Name, _ = v.(string)
			case k == "enabled":
				info.Enabled, _ = v.(bool)
			case slices.Contains(allSecretNames, k):
				s, _ := v.(string)
				info.SecretsSet[k] = s != ""
			default:
				if v != nil && v != "" && v != false {
					info.Fields[k] = v
				}
			}
		}
		info.Fields = hideLogins(info.Fields)
		out = append(out, info)
	}
	xs, err := c.Store.Sources(ctx)
	if err != nil {
		return nil, err
	}
	cfgNames := c.configNames()
	for _, x := range xs {
		if cfgNames[strings.ToLower(x.Name)] {
			continue
		}
		info := Info{Name: x.Name, Kind: x.Kind, From: FromUI, Enabled: x.Enabled, Fields: hideLogins(x.Fields), SecretsSet: map[string]bool{}}
		ctxOf := sealContext(x.Name)
		for k, sealed := range x.Secrets {
			info.SecretsSet[k] = sealed != ""
			if sealed != "" && info.SecretError == "" {
				if c.Box == nil {
					info.SecretError = ErrNoBox.Error()
				} else if _, err := c.Box.Open(sealed, ctxOf(k)); err != nil {
					info.SecretError = "a stored secret can't be read (the secret key changed?): enter it again"
				}
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// entry builds the config fields of a UI source with its secrets opened.
func (c *Catalog) entry(x store.Source) (map[string]any, error) {
	m := map[string]any{}
	for k, v := range x.Fields {
		m[k] = v
	}
	m["name"], m["enabled"] = x.Name, true
	ctxOf := sealContext(x.Name)
	for k, sealed := range x.Secrets {
		if sealed == "" {
			continue
		}
		if c.Box == nil {
			return nil, ErrNoBox
		}
		plain, err := c.Box.Open(sealed, ctxOf(k))
		if err != nil {
			return nil, fmt.Errorf("source %s: %w", x.Name, err)
		}
		m[k] = plain
	}
	return m, nil
}

func fingerprint(kind string, m map[string]any) string {
	b, _ := json.Marshal(m) // map keys are sorted
	h := sha256.Sum256(append([]byte(kind+"|"), b...))
	return hex.EncodeToString(h[:])
}

// build makes the collector of one source from its fields.
func (c *Catalog) build(kind string, m map[string]any) (collector.Collector, []config.FieldProblem, error) {
	kind = collectorKind(kind)
	cfg, probs, _, err := config.OneCollector(kind, m)
	if err != nil {
		return nil, []config.FieldProblem{{Message: err.Error()}}, nil
	}
	if len(probs) > 0 {
		return nil, probs, nil
	}
	cs, err := collector.BuildOne(kind, cfg, c.log())
	if err != nil {
		return nil, nil, err
	}
	if len(cs) != 1 {
		return nil, nil, fmt.Errorf("source built %d collectors", len(cs))
	}
	return cs[0], nil, nil
}

// Collectors returns every enabled source's collector, for the scheduler.
// Config ones are built once; UI ones while their settings don't change.
func (c *Catalog) Collectors(ctx context.Context) ([]collector.Collector, error) {
	c.cfgOnce.Do(func() {
		if c.Config != nil {
			c.cfgColl, c.cfgErr = collector.Build(c.Config, c.log())
		}
	})
	if c.cfgErr != nil {
		return nil, c.cfgErr
	}
	out := slices.Clone(c.cfgColl)
	xs, err := c.Store.Sources(ctx)
	if err != nil {
		return nil, err
	}
	cfgNames := c.configNames()
	c.mu.Lock()
	defer c.mu.Unlock()
	next := map[string]collector.Collector{}
	for _, x := range xs {
		if !x.Enabled || cfgNames[strings.ToLower(x.Name)] {
			continue
		}
		m, err := c.entry(x)
		if err != nil {
			c.log().Warn("source skipped: its stored secret can't be read; enter it again", "source", x.Name)
			continue
		}
		fp := fingerprint(x.Kind, m)
		if col, ok := c.cache[fp]; ok {
			next[fp] = col
			out = append(out, col)
			continue
		}
		col, probs, err := c.build(x.Kind, m)
		if err != nil || len(probs) > 0 {
			c.log().Error("source skipped", "source", x.Name, "err", err, "problems", (&ErrInvalid{probs}).Error())
			continue
		}
		next[fp] = col
		out = append(out, col)
	}
	c.cache = next
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind() != out[j].Kind() {
			return out[i].Kind() < out[j].Kind()
		}
		return out[i].Name() < out[j].Name()
	})
	return out, nil
}

func (c *Catalog) stored(ctx context.Context, name string) (store.Source, error) {
	xs, err := c.Store.Sources(ctx)
	if err != nil {
		return store.Source{}, err
	}
	for _, x := range xs {
		if strings.EqualFold(x.Name, name) {
			return x, nil
		}
	}
	return store.Source{}, store.ErrNotFound
}

// prepare validates an input and seals its secrets, on top of cur's.
func (c *Catalog) prepare(in Input, cur store.Source) (store.Source, error) {
	s, ok := spec(in.Kind)
	if !ok {
		return store.Source{}, ErrKind
	}
	x := store.Source{Name: in.Name, Kind: in.Kind, Fields: map[string]any{}, Secrets: map[string]string{},
		Enabled: in.Enabled == nil || *in.Enabled}
	ctxOf := sealContext(in.Name)
	plain := map[string]any{"name": in.Name, "enabled": true}
	moved := movedTo(cur, in.Fields)
	var probs []config.FieldProblem
	for _, f := range s.Fields {
		if f.Secret {
			v, given := in.Secrets[f.Name]
			switch {
			case given && v != nil && *v != "":
				sealed, err := c.Box.Seal(*v, ctxOf(f.Name))
				if err != nil {
					return x, err
				}
				x.Secrets[f.Name], plain[f.Name] = sealed, *v
			case given && v != nil: // "" clears it
			case cur.Secrets[f.Name] != "" && moved:
				probs = append(probs, config.FieldProblem{Field: f.Name, Message: "enter it again: the address changed, and a stored secret isn't sent to another one"})
			case cur.Secrets[f.Name] != "":
				x.Secrets[f.Name] = cur.Secrets[f.Name]
				p, err := c.Box.Open(cur.Secrets[f.Name], ctxOf(f.Name))
				if err == nil {
					plain[f.Name] = p
				}
			}
			continue
		}
		v, ok := in.Fields[f.Name]
		if !ok || v == nil || v == "" {
			continue
		}
		if f.Type == "bool" {
			b, _ := v.(bool)
			if !b {
				continue
			}
			v = true
		} else if f.Type == "number" {
			switch t := v.(type) {
			case float64:
				v = int(t)
			case string:
				n, err := strconv.Atoi(strings.TrimSpace(t))
				if err != nil {
					return x, &ErrInvalid{[]config.FieldProblem{{Field: f.Name, Message: "must be a whole number"}}}
				}
				v = n
			}
		} else if str, isStr := v.(string); isStr {
			v = strings.TrimSpace(str)
			if f.Name == "url" {
				v = strings.TrimSuffix(v.(string), "/")
			}
			// Kept as they are when only turned on or off (Fields = the stored ones).
			if config.HasLogin(v.(string)) && v != cur.Fields[f.Name] {
				probs = append(probs, config.FieldProblem{Field: f.Name, Message: "leave the username and password out of the address: they'd be stored unencrypted. They have their own fields"})
			}
		}
		x.Fields[f.Name], plain[f.Name] = v, v
	}
	for k := range in.Fields {
		known := false
		for _, f := range s.Fields {
			known = known || (f.Name == k && !f.Secret)
		}
		if !known {
			return x, &ErrInvalid{[]config.FieldProblem{{Field: k, Message: "not a setting of " + s.Label}}}
		}
	}
	if len(probs) > 0 {
		return x, &ErrInvalid{probs}
	}
	if _, probs, _, err := config.OneCollector(collectorKind(in.Kind), plain); err != nil {
		return x, &ErrInvalid{[]config.FieldProblem{{Message: err.Error()}}}
	} else if len(probs) > 0 {
		return x, &ErrInvalid{probs}
	}
	return x, nil
}

// movedTo reports whether the new settings reach another server than the
// stored source does (decision 0131).
func movedTo(cur store.Source, fields map[string]any) bool {
	for _, k := range []string{"url", "target"} {
		was, _ := cur.Fields[k].(string)
		is, _ := fields[k].(string)
		if was != "" && !config.SameServer(was, is) {
			return true
		}
	}
	return false
}

// hideLogins returns a source's fields as they may be shown: no password in an address.
func hideLogins(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		if s, ok := v.(string); ok {
			v = config.HideLogin(s)
		}
		out[k] = v
	}
	return out
}

// Add stores a new UI source (secrets sealed).
func (c *Catalog) Add(ctx context.Context, in Input) error {
	if c.Box == nil {
		return ErrNoBox
	}
	in.Name = strings.TrimSpace(in.Name)
	if !reName.MatchString(in.Name) {
		return &ErrInvalid{[]config.FieldProblem{{Field: "name", Message: "letters, digits, spaces and . _ ( ) - (up to 63)"}}}
	}
	if c.configNames()[strings.ToLower(in.Name)] {
		return ErrFromConfig
	}
	x, err := c.prepare(in, store.Source{})
	if err != nil {
		return err
	}
	if err := c.Store.AddSource(ctx, x); err != nil {
		return err
	}
	c.log().Info("source added", "source", in.Name, "kind", in.Kind)
	c.changed()
	return nil
}

// Update edits a UI source (kind and name are fixed).
func (c *Catalog) Update(ctx context.Context, name string, in Input) error {
	if c.configNames()[strings.ToLower(name)] {
		return ErrFromConfig
	}
	if c.Box == nil {
		return ErrNoBox
	}
	cur, err := c.stored(ctx, name)
	if err != nil {
		return err
	}
	in.Name, in.Kind = cur.Name, cur.Kind
	if in.Enabled == nil {
		in.Enabled = &cur.Enabled
	}
	if in.Fields == nil { // turning on/off only: keep the settings
		in.Fields = cur.Fields
	}
	x, err := c.prepare(in, cur)
	if err != nil {
		return err
	}
	if err := c.Store.UpdateSource(ctx, x); err != nil {
		return err
	}
	c.log().Info("source edited", "source", name)
	c.changed()
	return nil
}

// Remove deletes a UI source. Devices only it reported go "gone" after the
// usual debounce (decision 0008).
func (c *Catalog) Remove(ctx context.Context, name string) error {
	if c.configNames()[strings.ToLower(name)] {
		return ErrFromConfig
	}
	if err := c.Store.DeleteSource(ctx, name); err != nil {
		return err
	}
	c.log().Info("source removed", "source", name)
	c.changed()
	return nil
}

func (c *Catalog) changed() {
	if c.Changed != nil {
		c.Changed()
	}
}

// TestResult is one test collection.
type TestResult struct {
	OK       bool                  `json:"ok"`
	Error    string                `json:"error,omitempty"`
	Problems []config.FieldProblem `json:"problems,omitempty"`
	Counts   map[string]int        `json:"counts,omitempty"`
	Warnings []string              `json:"warnings,omitempty"`
	// Name suggests what to call the source: its device's own name.
	Name   string `json:"name,omitempty"`
	TookMS int64  `json:"took_ms"`
}

// Test runs one collection with the given settings (missing secrets: the
// stored ones of the source with that name) and reports what it saw.
// Nothing is saved.
func (c *Catalog) Test(ctx context.Context, in Input) TestResult {
	if c.Box == nil {
		return TestResult{Error: ErrNoBox.Error()}
	}
	cur, _ := c.stored(ctx, in.Name)
	if cur.Kind != "" && cur.Kind != in.Kind {
		cur = store.Source{}
	}
	if in.Name == "" {
		in.Name = "test"
	}
	x, err := c.prepare(in, cur)
	var inv *ErrInvalid
	if errors.As(err, &inv) {
		return TestResult{Error: "check the settings", Problems: inv.Problems}
	} else if err != nil {
		return TestResult{Error: err.Error()}
	}
	m, err := c.entry(x)
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	col, probs, err := c.build(x.Kind, m)
	if err != nil || len(probs) > 0 {
		return TestResult{Error: "check the settings", Problems: probs}
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	start := time.Now()
	res := collector.RunAll(ctx, []collector.Collector{col}, timeout)[0]
	out := TestResult{TookMS: time.Since(start).Milliseconds()}
	if res.Err != nil {
		out.Error = res.Err.Error()
		return out
	}
	s := res.Snapshot
	out.OK, out.Warnings = true, s.Warnings
	out.Name = c.suggestName(ctx, s)
	out.Counts = map[string]int{"devices": len(s.Devices), "ports": len(s.Interfaces), "neighbors": len(s.Neighbors),
		"mac_table": len(s.FDB), "guests": len(s.Guests), "addresses": len(s.Addresses),
		"routes": len(s.Routes), "power_readings": len(s.Power)}
	for _, d := range s.DNS {
		out.Counts["dns_records"] += len(d.Records)
		out.Counts["dhcp_leases"] += len(d.Leases)
	}
	for _, b := range s.Backups {
		out.Counts["backup_jobs"] += len(b.Jobs)
		out.Counts["backup_copies"] += len(b.Copies)
	}
	return out
}

var notInName = regexp.MustCompile(`[^A-Za-z0-9 ._()-]+`)

// suggestName is the name of the one device a source reads, as a source may
// be called. Empty when it reads several (clients and devices it only saw
// don't count), the device has no name, or another source is called that.
func (c *Catalog) suggestName(ctx context.Context, s *collector.Snapshot) string {
	name, n := "", 0
	for _, d := range s.Devices {
		if !d.Observed && d.Kind != model.KindClient {
			name = d.Name
			n++
		}
	}
	if n != 1 {
		return ""
	}
	name = strings.TrimLeft(notInName.ReplaceAllString(name, "-"), " ._()-")
	name = strings.TrimRight(name[:min(len(name), 63)], " -")
	if !reName.MatchString(name) {
		return ""
	}
	list, err := c.List(ctx)
	if err != nil || slices.ContainsFunc(list, func(x Info) bool { return strings.EqualFold(x.Name, name) }) {
		return ""
	}
	return name
}

// Lend returns a source's kind, address and fields with its secrets opened,
// for one home widget read (M32, decision 0065: a widget uses a source's
// credentials without a copy). Never for the API.
func (c *Catalog) Lend(ctx context.Context, name string) (kind string, fields map[string]string, err error) {
	str := func(m map[string]any) map[string]string {
		out := map[string]string{}
		for k, v := range m {
			switch x := v.(type) {
			case string:
				out[k] = x
			case bool:
				out[k] = strconv.FormatBool(x)
			case int, int64, float64:
				out[k] = fmt.Sprint(x)
			}
		}
		return out
	}
	for _, e := range c.configEntries() {
		if n, _ := e.fields["name"].(string); strings.EqualFold(n, name) {
			if en, ok := e.fields["enabled"].(bool); ok && !en {
				return "", nil, fmt.Errorf("source %s is off", name)
			}
			return e.kind, str(e.fields), nil
		}
	}
	x, err := c.stored(ctx, name)
	if err != nil {
		return "", nil, err
	}
	if !x.Enabled {
		return "", nil, fmt.Errorf("source %s is off", name)
	}
	m, err := c.entry(x)
	if err != nil {
		return "", nil, err
	}
	return x.Kind, str(m), nil
}
