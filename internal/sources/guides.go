package sources

// Step-by-step setup guides shown next to the "Add a source" form (decision
// 0027). Every source kind with a registered collector must have a guide and a
// category here: TestEveryKindHasAGuide fails otherwise, so a new collector
// can't ship without telling people how to set it up. Keep each guide in step
// with its section of docs/setup-guide.md (the long form, with verify commands).

// Guide is how to get a source working, in the order a person does it.
type Guide struct {
	// Needs: what to have ready before starting.
	Needs []string `json:"needs"`
	// Steps: what to do on the device, then in Rackward.
	Steps []GuideStep `json:"steps"`
	// Check: how to tell the access is read-only.
	Check string `json:"check,omitempty"`
	// Tips: common problems and what they mean.
	Tips []string `json:"tips,omitempty"`
	// Doc: the setup guide section with the full version.
	Doc string `json:"doc"`
}

// GuideStep is one step; Code is a command or snippet to copy, if any.
type GuideStep struct {
	Text string `json:"text"`
	Code string `json:"code,omitempty"`
}

// Category groups source kinds on the Sources page, in the order people add them.
type Category struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Help  string `json:"help"`
}

// Categories, in the order to set them up: the network first (it places
// everything), then what runs on it.
var Categories = []Category{
	{ID: "network", Label: "Network: routers, switches and Wi-Fi",
		Help: "Start here. These give Rackward the map: every device, every port and which cable goes where."},
	{ID: "servers", Label: "Servers and virtual machines",
		Help: "Your hypervisors and container hosts. Rackward finds the VMs and containers on them, their addresses and the web apps they run (Services, Home and Media build on this)."},
	{ID: "storage", Label: "NAS and storage",
		Help: "Disks, pools, shares and the apps on your NAS, with health alerts when a disk or pool has trouble."},
	{ID: "proxies", Label: "Domains, reverse proxies and tunnels",
		Help: "Every name your proxy serves, the certificate behind it (with expiry alerts) and the path from the name to the switch port."},
	{ID: "power", Label: "Power: UPSes, PDUs, smart plugs and server controllers",
		Help: "What each device draws, what it costs a month, and what happens in a power cut: battery, runtime, what each UPS powers and the order things shut down. Optional: nothing else depends on it."},
	{ID: "backups", Label: "Backups",
		Help: "Proxmox and TrueNAS backups are read with their sources. Add a backup server or a backup script's status file here: Rackward lists every guest and dataset without a recent copy."},
}

// kindInfo is a kind's category and the one line about what it adds.
type kindInfo struct {
	Category string
	Adds     string
	Guide    Guide
}

const (
	stepTest = "In Rackward: fill in the form, press Test (it reads the source once and shows what it found), then Save. The next scan starts right away."
)

var guides = map[string]kindInfo{
	"nut": {Category: "power",
		Adds: "Every UPS a Network UPS Tools server watches (a UPS on USB to your NAS, Proxmox host or a Pi): on battery or mains, charge, runtime, load and watts, and the machines set to shut down on its signal. A power cut is noticed within seconds.",
		Guide: Guide{
			Needs: []string{
				"NUT's server (upsd) running on the machine the UPS is plugged into, listening on the network (port 3493). TrueNAS, Synology, Unraid and OPNsense have it built in (their UPS service); on Debian or Proxmox: apt install nut.",
				"The address of that machine.",
			},
			Steps: []GuideStep{
				{Text: "Let upsd answer on the network, not only on localhost (TrueNAS, Synology: enable \"network UPS server\" / \"Enable network UPS server\" and allow the Rackward host). On Debian, in /etc/nut/upsd.conf:",
					Code: "LISTEN 0.0.0.0 3493"},
				{Text: "Restart it, then check from the Rackward host that it lists the UPS:",
					Code: "systemctl restart nut-server\nupsc -l <nut-host>"},
				{Text: "In Rackward: Address is the NUT host (add :port if it isn't 3493). No account is needed: reading is open in NUT."},
				{Text: stepTest},
			},
			Check: "Rackward sends only LIST UPS, LIST VAR, LIST CLIENT and GET VAR. It never logs in, so it can't run a UPS command (shutdown, beeper, test) or change a setting: those need a NUT user with \"actions\" or \"instcmds\", which Rackward doesn't have.",
			Tips: []string{
				"Connection refused: upsd listens on 127.0.0.1 only (LISTEN in upsd.conf), or a firewall blocks TCP 3493.",
				"\"clients … ACCESS-DENIED\": an older NUT answers LIST CLIENT only after a login; everything else still works, only the shutdown list on the Power page stays empty.",
				"The same UPS read here and over its network card (SNMP) shows once when both report its serial.",
			},
			Doc: "§14g Power and UPS",
		}},
	"smartplug": {Category: "power",
		Adds: "One smart plug with a power meter (Shelly or Tasmota): what the thing plugged into it draws, its energy counter and whether the relay is on.",
		Guide: Guide{
			Needs: []string{
				"A Shelly (Gen1, Plus/Pro Gen2, Gen3) or a plug running Tasmota, on your network, with a fixed address (a DHCP reservation).",
				"Its password, if you set one in its web page.",
			},
			Steps: []GuideStep{
				{Text: "Open the plug's own web page once (http://<plug-ip>) to check it answers there, not only in the vendor's app or cloud."},
				{Text: "Optional, from the Rackward host: check what it reports.",
					Code: "curl http://<plug-ip>/shelly\ncurl 'http://<plug-ip>/cm?cmnd=Status%200'"},
				{Text: "In Rackward: Address is http://<plug-ip>. Leave Type on auto unless it guesses wrong. Shelly: the user is admin; Tasmota: the web admin's password, if any."},
				{Text: stepTest},
				{Text: "On the Power page, say what the plug powers (Power → the plug → What's on it), so its watts count for that device."},
			},
			Check: "Rackward reads Shelly's status pages and runs exactly one Tasmota command, Status 0 (read-only); the code can send no other. It can't switch the relay. Plugs have no read-only account, so keep the password to Rackward's source only.",
			Tips: []string{
				"401: a password is set on the plug; fill it in (Shelly Gen2+ uses digest auth with user admin).",
				"\"the plug has no power meter\": a plug without metering (Shelly Plug without PM, a Sonoff Basic): only on/off is shown.",
				"Plugs answer over plain HTTP only: keep them on a trusted network or VLAN.",
			},
			Doc: "§14g Power and UPS",
		}},
	"redfish": {Category: "power",
		Adds: "A server's management controller (Dell iDRAC, HPE iLO, Lenovo XClarity, Supermicro, ASRock Rack…) over Redfish: what the server draws, its temperatures, fans and power supplies (with health alerts), and whether it's on, even when its OS is down.",
		Guide: Guide{
			Needs: []string{
				"The controller's address (https://<idrac-ip>) and an administrator login to its web page, to create a read-only account.",
				"Redfish on the controller: iDRAC 7/8 with firmware 2.40 or later, iDRAC 9, iLO 4 (2.30+) / 5 / 6, Supermicro X10 and later, most others since 2016.",
			},
			Steps: []GuideStep{
				{Text: "Create a read-only account. iDRAC: iDRAC Settings → Users → Local Users → Add, role Read Only (or the privilege Login only). iLO: Administration → User Administration → New, tick only \"Login\". Supermicro: Users → Add, privilege User. Or with Dell's racadm:",
					Code: "racadm set iDRAC.Users.<n>.UserName rackward\nracadm set iDRAC.Users.<n>.Password '<password>'\nracadm set iDRAC.Users.<n>.Privilege 0x1\nracadm set iDRAC.Users.<n>.Enable 1"},
				{Text: "Check from the Rackward host that the account reads:",
					Code: "curl -sk -u rackward:'<password>' https://<idrac-ip>/redfish/v1/Systems"},
				{Text: "In Rackward: Address is https://<controller-ip>, with that account. Tick \"Don't verify the TLS certificate\" for the controller's self-signed one."},
				{Text: stepTest},
			},
			Check: "A Read Only / Login-only account can't power the server on or off, change BIOS settings or mount media; the controller refuses it. Rackward also sends only GET requests with basic auth (it opens no session).",
			Tips: []string{
				"\"the account was refused (401)\": the user or password is wrong, or Redfish is off for it (iDRAC: the user needs the Redfish interface allowed on older firmware).",
				"Slow answers: controllers take a second or two per page; one read is about fifteen pages.",
				"The server shows once: Rackward merges it with what the OS's own source reports by its network cards' addresses.",
			},
			Doc: "§14g Power and UPS",
		}},
	"pbs": {Category: "backups",
		Adds: "Your Proxmox Backup Server: datastores and how full they are, the newest backup of every guest and host (it counts for the Proxmox guest it came from), verify, prune, sync and garbage-collection jobs, and failed backups.",
		Guide: Guide{
			Needs: []string{
				"A shell on the backup server as root (Administration → Shell in its web UI works).",
				"Its address: https://<pbs-ip>:8007.",
			},
			Steps: []GuideStep{
				{Text: "Create a user and an API token, both with the read-only Audit role:",
					Code: "proxmox-backup-manager user create rackward@pbs --comment \"Rackward read-only\"\nproxmox-backup-manager acl update / Audit --auth-id rackward@pbs\nproxmox-backup-manager user generate-token rackward@pbs rackward\nproxmox-backup-manager acl update / Audit --auth-id 'rackward@pbs!rackward'"},
				{Text: "Copy the token's value (a UUID) from the output. It's shown only once."},
				{Text: "In Rackward: Token ID is rackward@pbs!rackward, Token secret is the UUID. Tick \"Don't verify the TLS certificate\" for the server's default self-signed one."},
				{Text: stepTest},
			},
			Check: "Audit holds only Datastore.Audit and Sys.Audit: the token can list backups and jobs, never read their contents, start a job or delete anything. Rackward also sends GET requests only.",
			Tips: []string{
				"401: the token ID or secret is wrong (the ID includes \"!rackward\"; the separator before the secret is a colon).",
				"403 or an empty list: the token's ACL is missing (tokens don't inherit the user's): run the last line again.",
				"A guest's PBS backups count for the Proxmox guest when the backup's comment is the guest's name, which is Proxmox's default notes template ({{guestname}}).",
			},
			Doc: "§14d Backups",
		}},
	"backup_status": {Category: "backups",
		Adds: "Backups made by a script (restic, Borg, anything else): the newest copy of each host, and failed runs when the script reports them.",
		Guide: Guide{
			Needs: []string{
				"A backup script you can add one line to, and somewhere Rackward can read its output: a web server, or a path on the Rackward host.",
			},
			Steps: []GuideStep{
				{Text: "restic: after each backup, write the snapshot list where Rackward can read it:",
					Code: "restic snapshots --json > /var/www/html/restic-status.json"},
				{Text: "Borg: the same with borg list:",
					Code: "borg list --json \"$BORG_REPO\" > /var/www/html/borg-status.json"},
				{Text: "To report failures too, write Rackward's own format instead (one job per backup; status ok, warning or failed):",
					Code: "{\"rackward_backup_status\": 1, \"jobs\": [{\"name\": \"nightly\", \"host\": \"web-01\", \"tool\": \"restic\",\n  \"last_run\": \"2026-11-26T02:00:00Z\", \"status\": \"failed\", \"error\": \"repository locked\",\n  \"last_success\": \"2026-11-25T02:00:00Z\"}]}"},
				{Text: "In Rackward: the file's address (http://<host>/restic-status.json) or file:///path on the Rackward host."},
				{Text: stepTest},
			},
			Check: "Rackward only reads the file. It never talks to the repository, and needs no repository password.",
			Tips: []string{
				"\"not a restic, Borg or Rackward status file\": the file is empty or something else; open it in a browser.",
				"A file:// path must be readable by the rackward user (the systemd unit runs as it).",
				"restic and Borg list only backups that worked: a run that fails shows as the copy getting old, not as a failure. Use Rackward's format to report failures.",
			},
			Doc: "§14d Backups",
		}},
	"unifi": {Category: "network",
		Adds: "Every UniFi switch, access point and gateway, their ports, PoE and VLANs, the cables between them (LLDP), every client and the port it's on, and the site's networks: subnets, VLANs, DHCP ranges, reservations and port forwards. Each device's firmware, and newer firmware the controller offers. Each access point's radios and how well it hears each wireless client, for the floor plans' Wi-Fi coverage.",
		Guide: Guide{
			Needs: []string{
				"The address of your UniFi OS console (UDM, UCG, Cloud Key) or self-hosted Network application.",
				"An admin login to the console, to create a read-only account.",
			},
			Steps: []GuideStep{
				{Text: "In the UniFi console open Admins & Users → Add Admin."},
				{Text: "Tick \"Restrict to local access only\", set the username (e.g. rackward) and a strong password."},
				{Text: "Set the Network role to View Only. No other app needs access."},
				{Text: "Leave MFA off for this account: an API login can't answer a one-time code."},
				{Text: "In Rackward: Type is unifi-os for a console, controller for a self-hosted application (usually port 8443). Site is \"default\" unless you renamed it."},
				{Text: stepTest},
			},
			Check: "The account must not be a super admin: in Admins & Users its role shows View Only.",
			Tips: []string{
				"401 / \"login failed\": wrong password, or MFA is on for the account.",
				"Self-signed certificate (the default): tick \"Don't verify the TLS certificate\".",
				"No networks or port VLANs on the IP addresses page: the account can't read the network settings (rest/networkconf). View Only can; a custom role may not.",
			},
			Doc: "§3 UniFi Network",
		}},
	"mikrotik": {Category: "network",
		Adds: "A MikroTik router or switch on RouterOS 7: ports, bonds, the MAC table, LLDP neighbours (confirmed cables), IP addresses, LACP partners, bridge VLANs, and the RouterOS / RouterBOOT update its last check found.",
		Guide: Guide{
			Needs: []string{
				"RouterOS v7 with the REST API (it comes with www-ssl, the HTTPS service).",
				"A terminal (WinBox or SSH) on the device as an admin.",
				"The IP address of the Rackward host, to allow only it.",
			},
			Steps: []GuideStep{
				{Text: "Create a read-only group and user, allowed only from the Rackward host:",
					Code: "/user group add name=rackward-ro policy=read,api,rest-api\n/user add name=rackward group=rackward-ro password=<strong> address=<rackward-ip>/32"},
				{Text: "Turn on HTTPS for the REST API (a self-signed certificate is fine):",
					Code: "/certificate add name=rackward-ca common-name=rackward-ca key-usage=key-cert-sign,crl-sign\n/certificate sign rackward-ca\n/certificate add name=rest common-name=<router-ip> subject-alt-name=IP:<router-ip>\n/certificate sign rest ca=rackward-ca\n/ip service set www-ssl certificate=rest disabled=no address=<rackward-ip>/32"},
				{Text: "Turn on LLDP on every port, so cables are confirmed from both ends:",
					Code: "/ip neighbor discovery-settings set discover-interface-list=all protocol=cdp,lldp,mndp"},
				{Text: "In Rackward: the address is https://<router-ip>. Tick \"Don't verify the TLS certificate\" for the self-signed one."},
				{Text: stepTest},
			},
			Check: "The group has only read, api and rest-api: Rackward can't change anything with it.",
			Tips: []string{
				"A switch on SwitchOS (not RouterOS)? Use \"MikroTik SwitchOS\" instead.",
				"Connection refused: www-ssl is off, or its address list doesn't include the Rackward host.",
			},
			Doc: "§4 MikroTik RouterOS",
		}},
	"swos": {Category: "network",
		Adds: "A MikroTik switch on SwitchOS: ports and link speed, the MAC table (which device is on which port), LAGs and their LACP partners, SFP modules and each port's VLANs.",
		Guide: Guide{
			Needs: []string{
				"The switch's address and its admin password (SwitchOS has one account only).",
			},
			Steps: []GuideStep{
				{Text: "SwitchOS ships with a blank admin password. Open the switch's web page → System tab, and set a strong one."},
				{Text: "On the same tab, set Allow From to the Rackward host and your own computer only: SwitchOS is plain HTTP, so this is its main protection."},
				{Text: "In Rackward: the address is http://<switch-ip>, user admin, the password you set."},
				{Text: stepTest},
			},
			Check: "SwitchOS has no read-only accounts. Rackward only ever sends GET requests to it.",
			Tips: []string{
				"SwitchOS has no LLDP: cables are worked out from the MAC tables on both ends, so add the devices around it (router, servers) too.",
				"401: wrong password. Timeout: Allow From doesn't include the Rackward host.",
				"Its backup file (System → Backup) is read every cycle for the Configs page. It holds the admin password and the SNMP community: both are masked the moment it's read.",
			},
			Doc: "§5 MikroTik SwitchOS",
		}},
	"openwrt": {Category: "network",
		Adds: "An OpenWrt router: its ports, VLANs and networks, the WAN and its state, the ARP table (which hosts are on each network), DHCP leases, port forwards, UPnP mappings, WireGuard servers and peers. Alerts when a VPN tunnel drops or stops answering.",
		Guide: Guide{
			Needs: []string{
				"OpenWrt 21.02 or newer with LuCI (it provides the /ubus endpoint Rackward reads).",
				"SSH to the router as root, once, to create a read-only login.",
			},
			Steps: []GuideStep{
				{Text: "Create a read-only ACL that names exactly what Rackward reads:",
					Code: "cat > /usr/share/rpcd/acl.d/rackward.json <<'EOF'\n{\n  \"rackward-read\": {\n    \"description\": \"Rackward: read-only\",\n    \"read\": {\n      \"ubus\": {\n        \"system\": [\"board\"],\n        \"network.interface\": [\"dump\"],\n        \"network.device\": [\"status\"],\n        \"uci\": [\"get\"],\n        \"luci-rpc\": [\"getDHCPLeases\", \"getHostHints\"],\n        \"luci.wireguard\": [\"getWgInstances\"],\n        \"luci.upnp\": [\"get_status\"],\n        \"file\": [\"read\"]\n      },\n      \"uci\": [\"network\", \"firewall\", \"dhcp\", \"upnpd\", \"system\", \"wireless\", \"dropbear\", \"uhttpd\"],\n      \"file\": { \"/proc/net/arp\": [\"read\"] }\n    }\n  }\n}\nEOF"},
				{Text: "Add a login that has only that ACL, for reading (no write list). uhttpd -m turns the password into a hash:",
					Code: "uci add rpcd login\nuci set rpcd.@login[-1].username='rackward'\nuci set rpcd.@login[-1].password=\"$(uhttpd -m 'a-long-password')\"\nuci add_list rpcd.@login[-1].read='rackward-read'\nuci commit rpcd\n/etc/init.d/rpcd restart"},
				{Text: "If Rackward reaches the router from its WAN side (a router VM, or Rackward on the upstream network), allow only the Rackward host to its web port:",
					Code: "uci add firewall rule\nuci set firewall.@rule[-1].name='rackward-read'\nuci set firewall.@rule[-1].src='wan'\nuci set firewall.@rule[-1].src_ip='<rackward-ip>'\nuci set firewall.@rule[-1].proto='tcp'\nuci set firewall.@rule[-1].dest_port='80 443'\nuci set firewall.@rule[-1].target='ACCEPT'\nuci commit firewall\nservice firewall restart"},
				{Text: "In Rackward: the address is http://<router-ip> (https:// with luci-ssl; tick \"Don't verify the TLS certificate\" for its self-signed one), user rackward and the password."},
				{Text: stepTest},
			},
			Check: "The login has a read list and no write list: rpcd refuses every call that changes something. Rackward also sends only the calls in the ACL above, and warns if the login can write.",
			Tips: []string{
				"\"login refused\": the login isn't in /etc/config/rpcd, or rpcd wasn't restarted after adding it.",
				"\"permission denied\" on one part: that call is missing from the ACL file (restart rpcd after editing it). Rackward reads the rest.",
				"Connection refused or a timeout from the WAN side: the firewall rule above. 404 on /ubus: LuCI isn't installed (opkg install luci, or apk add luci).",
				"WireGuard peers show without their live state unless luci-proto-wireguard is installed.",
				"UPnP mappings need luci-app-upnp (its ubus object luci.upnp). Without miniupnpd installed, UPnP simply isn't listed.",
				"The network config holds WireGuard private keys and PPPoE passwords: Rackward masks them as soon as the answer arrives (the config history keeps settings, never secrets), so they are never stored or logged.",
				"system, wireless, dropbear and uhttpd in the ACL are for the config history (Configs page). rpcd is left out on purpose: it holds this login's password hash.",
			},
			Doc: "§5a OpenWrt",
		}},
	"opnsense": {Category: "network",
		Adds: "An OPNsense firewall: interfaces and VLANs, each gateway's state (alerts when the WAN is down), the ARP table, DHCP leases, port forwards, WireGuard and OpenVPN peers.",
		Guide: Guide{
			Needs: []string{
				"OPNsense 24.1 or newer (port forwards need 26.1: older versions have no API for them).",
				"An admin login to the web GUI.",
			},
			Steps: []GuideStep{
				{Text: "System → Access → Groups → Add: name rackward. Under Assigned Privileges tick only: Dashboard (all), Status: Interfaces, Status: Gateways, Interfaces: Other Types: VLAN, Diagnostics: ARP Table, Status: DHCP leases (or Services: Dnsmasq DNS/DHCP / Kea DHCP: Leases, whichever serves DHCP), Firewall: NAT: Port Forward, VPN: WireGuard, Status: OpenVPN."},
				{Text: "System → Access → Users → Add: name rackward, a long random password, member of the rackward group only. Save."},
				{Text: "Edit the user → API keys → + : a file with the key and secret downloads. It's shown only once."},
				{Text: "In Rackward: the address is https://<firewall-ip>, the key and the secret. Tick \"Don't verify the TLS certificate\" for the default self-signed one."},
				{Text: stepTest},
			},
			Check: "Rackward sends GET requests only (OPNsense changes go through POST), and the user can open only the pages above. A part the user can't read is listed on the source, the rest still works.",
			Tips: []string{
				"\"not allowed\" on one part: add the privilege named next to it to the rackward group.",
				"\"forwards: not on this router\": OPNsense before 26.1 has no API for port forwards.",
				"Config history (optional): config.xml needs Diagnostics: Configuration History. That page can also revert the configuration, so it's not in the steps: add it only if you want OPNsense's config versions on the Configs page. Secrets are masked before anything is kept.",
			},
			Doc: "§5b OPNsense",
		}},
	"pfsense": {Category: "network",
		Adds: "A pfSense firewall: interfaces and VLANs, each gateway's state (alerts when the WAN is down), the ARP table, DHCP leases, port forwards, WireGuard and OpenVPN peers.",
		Guide: Guide{
			Needs: []string{
				"pfSense CE 2.7+ or Plus with the REST API package v2 (pfSense has no API of its own). Install it from the package's GitHub releases with pkg-static add.",
				"An admin login to the web GUI.",
			},
			Steps: []GuideStep{
				{Text: "System → REST API → Settings: enable it, authentication methods include API Key."},
				{Text: "System → User Manager → Add: name rackward, a long random password. Effective privileges: only the REST API read privileges api-v2-system-version-get, api-v2-system-hostname-get, api-v2-status-interfaces-get, api-v2-interface-vlans-get, api-v2-status-gateways-get, api-v2-diagnostics-arp_table-get, api-v2-status-dhcp_server-leases-get, api-v2-firewall-nat-port_forwards-get, api-v2-vpn-wireguard-peers-get, api-v2-status-openvpn-servers-get. No WebCfg pages."},
				{Text: "System → REST API → Keys → Add, logged in as (or for) rackward. Copy the key: it's shown only once."},
				{Text: "In Rackward: the address is https://<firewall-ip> and the key. Tick \"Don't verify the TLS certificate\" for the default self-signed one."},
				{Text: stepTest},
			},
			Check: "Each privilege above is a -get one: the key can read those endpoints and nothing else. Rackward also sends GET requests only.",
			Tips: []string{
				"\"not allowed\" on one part: add the privilege named next to it.",
				"WireGuard peers are listed as configured; the REST API doesn't say which are connected.",
				"No config history: the REST API can't read config.xml. Use pfSense's AutoConfigBackup for that.",
			},
			Doc: "§5c pfSense",
		}},
	"pihole": {Category: "network",
		Adds: "Your Pi-hole: local DNS records and DHCP names give your devices real names; upstreams, blocking on or off (a notice when it's turned off), the DHCP pool, leases and reservations. Its DNS port is checked, so a stopped Pi-hole is one alert.",
		Guide: Guide{
			Needs: []string{
				"Pi-hole v6 (its REST API). Pi-hole 5 isn't supported: update first (pihole -up).",
				"Its web password, to create an app password.",
			},
			Steps: []GuideStep{
				{Text: "Pi-hole web UI → Settings → Web interface / API (expert mode on) → Configure app password → Enable new app password. Copy it: it's shown only once."},
				{Text: "In Rackward: the address is http://<pihole-ip> (or https://), and the app password. A Pi-hole without a password needs none."},
				{Text: stepTest},
			},
			Check: "Pi-hole has no read-only login: an app password can change settings. Rackward sends GET requests only, plus the one login request (POST /api/auth), and keeps its session instead of logging in every time.",
			Tips: []string{
				"\"login refused\": the app password was regenerated or mistyped.",
				"\"has a password\": the Pi-hole has one; add the app password to the source.",
				"Several names for one address (a reverse proxy's services) don't rename the proxy: only an address with one name names its device.",
			},
			Doc: "§5d DNS and DHCP servers",
		}},
	"adguard": {Category: "network",
		Adds: "Your AdGuard Home: DNS rewrites, its named clients and DHCP names give devices real names; upstreams, protection on or off, DHCP pool, leases and static leases. Its DNS port is checked.",
		Guide: Guide{
			Needs: []string{
				"AdGuard Home 0.107 or newer and its admin login (AdGuard Home has a single user).",
			},
			Steps: []GuideStep{
				{Text: "Use the AdGuard Home username and password. AdGuard Home has no read-only user; to keep a separate login, add a second user under users: in AdGuardHome.yaml (a bcrypt password: htpasswd -B -n -b rackward '<password>') and restart it."},
				{Text: "In Rackward: the address is http://<adguard-ip>:3000 (or the port you chose), the username and password."},
				{Text: stepTest},
			},
			Check: "Rackward sends GET requests only: every change in AdGuard Home's API is a POST, refused inside Rackward before it's sent.",
			Tips: []string{
				"\"check the username and password\": a typo, or a user removed from AdGuardHome.yaml.",
				"Clients you named in AdGuard (Settings → Client settings) by IP or MAC name those devices in Rackward.",
			},
			Doc: "§5d DNS and DHCP servers",
		}},
	"technitium": {Category: "network",
		Adds: "Your Technitium DNS Server: records of your zones and DHCP names give devices real names; forwarders, blocking on or off, DHCP scopes, leases and reservations. Its DNS port is checked.",
		Guide: Guide{
			Needs: []string{
				"Technitium DNS Server 10 or newer (users and groups) and an admin login.",
			},
			Steps: []GuideStep{
				{Text: "Administration → Groups → Add: rackward. Permissions: View only, on Dashboard, Zones, Settings and DHCP Server."},
				{Text: "Administration → Users → Add: rackward, a long random password, member of the rackward group only."},
				{Text: "Administration → Sessions → Create Token: user rackward, token name rackward. Copy the token: it's shown only once."},
				{Text: "In Rackward: the address is http://<server-ip>:5380 (or https:// on 53443), and the token."},
				{Text: stepTest},
			},
			Check: "The token belongs to a user whose group can only view: Technitium refuses every change. Rackward also sends GET requests only.",
			Tips: []string{
				"\"token refused\": the token was deleted or the user disabled.",
				"\"Access was denied\" on one part: give the group View on that section (Zones, DHCP Server).",
				"Only primary zones you made are read (not reverse zones or built-in ones), up to 20.",
			},
			Doc: "§5d DNS and DHCP servers",
		}},
	"kea": {Category: "network",
		Adds: "Your Kea DHCPv4 server: subnets, pools, reservations and leases; reservation and lease names name your devices. If the DHCP server stops answering, that's one alert.",
		Guide: Guide{
			Needs: []string{
				"Kea 2.x with the Control Agent (kea-ctrl-agent) running, and the lease_cmds hook loaded in kea-dhcp4 for leases.",
			},
			Steps: []GuideStep{
				{Text: "Make the Control Agent listen on an address Rackward can reach (http-host in kea-ctrl-agent.conf; it listens on 127.0.0.1 only by default), and allow only the Rackward host to its port (8000) in your firewall."},
				{Text: "Turn on basic auth in kea-ctrl-agent.conf (\"authentication\": {\"type\": \"basic\", \"clients\": [{\"user\": \"rackward\", \"password\": \"…\"}]}) and restart it."},
				{Text: "For leases: add the lease_cmds hook to kea-dhcp4.conf and restart kea-dhcp4:",
					Code: "\"hooks-libraries\": [ { \"library\": \"/usr/lib/x86_64-linux-gnu/kea/hooks/libdhcp_lease_cmds.so\" } ]"},
				{Text: "In Rackward: the address is http://<kea-host>:8000, and the username and password if you turned basic auth on."},
				{Text: stepTest},
			},
			Check: "Kea's free Control Agent has no read-only users. Rackward sends only two commands, config-get and lease4-get-all, and refuses any other before it's sent.",
			Tips: []string{
				"\"lease_cmds hook\": leases need it; pools and reservations are read without it.",
				"\"doesn't answer its control agent\": the agent runs, kea-dhcp4 doesn't (or its control socket isn't configured).",
			},
			Doc: "§5d DNS and DHCP servers",
		}},
	"snmp": {Category: "network",
		Adds: "Any switch or router that answers SNMP: ports, link and speed, the MAC table, VLANs, LLDP neighbours when it has them, model and serial. Also a UPS or rack PDU with a network card (APC, Eaton, CyberPower, Tripp Lite…): battery, runtime, load, watts and outlets.",
		Guide: Guide{
			Needs: []string{
				"SNMP turned on in the device's settings (usually under System or Management).",
				"v3: a user with an authentication and a privacy password (8+ characters each). v1/v2c: the community string.",
			},
			Steps: []GuideStep{
				{Text: "On the device, turn on SNMP. Prefer v3 with authentication and privacy (authPriv); use v2c only if the device offers nothing else, and keep it on a management network."},
				{Text: "Allow requests only from the Rackward host if the device has that setting."},
				{Text: "Optional, from the Rackward host: check that it answers.",
					Code: "snmpget -v2c -c <community> <device-ip> 1.3.6.1.2.1.1.5.0"},
				{Text: "In Rackward: Address is the device's IP (add :port if it isn't 161), pick the version, fill in the community (v1/v2c) or the v3 user and passwords."},
				{Text: stepTest},
			},
			Check: "Rackward sends GET requests only, never SET. Use a read-only community or a v3 user with read access only.",
			Tips: []string{
				"Timeout: SNMP is off, the community/user is wrong (devices don't answer a wrong one at all), or a firewall blocks UDP 161.",
				"Read each device with one source: a UniFi or MikroTik device already read by its own source doesn't need SNMP too.",
				"A UPS or PDU card (APC Network Management Card, Eaton Network-M2, CyberPower RMCARD): add it as an SNMP device like a switch; Rackward reads its UPS or PDU MIB (setup guide §14g). APC cards ship with v1 community public: set your own, read-only.",
			},
			Doc: "§9 Generic SNMP devices",
		}},
	"proxmox": {Category: "servers",
		Adds: "Your Proxmox nodes, every VM and LXC with their addresses, bridges and bonds, plus disks, SMART, ZFS pools, storage, backup jobs, each guest's last backup, and the updates waiting (Proxmox VE's newer version, pending packages).",
		Guide: Guide{
			Needs: []string{
				"A shell on any Proxmox node as root (Shell in the web UI works).",
				"The address of one node (https://<node-ip>:8006). One source covers the whole cluster.",
			},
			Steps: []GuideStep{
				{Text: "Create a user with the read-only PVEAuditor role and an API token for it:",
					Code: "pveum user add rackward@pve --comment \"Rackward read-only\"\npveum acl modify / --users rackward@pve --roles PVEAuditor\npveum user token add rackward@pve rackward --privsep 1\npveum acl modify / --tokens 'rackward@pve!rackward' --roles PVEAuditor"},
				{Text: "Copy the token secret it prints (a UUID). It's shown only once."},
				{Text: "Optional: for VM addresses, install the QEMU guest agent inside each VM and turn on Options → QEMU Guest Agent. Containers report their addresses without it."},
				{Text: "In Rackward: Token ID is rackward@pve!rackward, Token secret is the UUID. Tick \"Don't verify the TLS certificate\" for Proxmox's default self-signed one."},
				{Text: stepTest},
			},
			Check: "PVEAuditor holds only *.Audit privileges: Rackward can see, never start, stop or change anything.",
			Tips: []string{
				"401: the token ID or secret is wrong (the ID includes \"!rackward\").",
				"403 on some parts: the token's ACL is missing; run the last pveum line again.",
			},
			Doc: "§2 Proxmox VE",
		}},
	"truenas": {Category: "storage",
		Adds: "Your TrueNAS system, NICs and bonds, installed apps (whether they run, their ports and updates), pools (with scrub and resilver), dataset sizes (for the Media page's storage), disks, temperatures, TrueNAS's own SMART alerts, and which datasets replication, cloud sync or rsync copy off the box, and the TrueNAS update the NAS has found.",
		Guide: Guide{
			Needs: []string{
				"TrueNAS 25.04 or newer (older versions only have the REST API, which isn't supported).",
				"An admin login to the TrueNAS web UI.",
			},
			Steps: []GuideStep{
				{Text: "Credentials → Users → Add: username rackward, role Read-only Administrator, no shell."},
				{Text: "Credentials → API Keys → Add, bound to the rackward user. Copy the key: it's shown only once."},
				{Text: "In Rackward: the address is https://<truenas-ip>, paste the key. Tick \"Don't verify the TLS certificate\" for a self-signed one."},
				{Text: stepTest},
			},
			Check: "The key's user has the Read-only Administrator role; Rackward warns on the source if it can do more.",
			Doc:   "§6 TrueNAS",
		}},
	"docker": {Category: "servers",
		Adds: "A Docker (or Podman) host: every container under the host it runs on, with its image and digest, the ports it publishes (checked and on the start page), its own LAN address on macvlan/ipvlan networks, and its health check.",
		Guide: Guide{
			Needs: []string{
				"SSH to the Docker host, and Docker Compose on it (or docker run).",
				"Never expose the Docker socket itself over TCP: it gives full control of the host. A socket proxy passes only the read calls you allow.",
			},
			Steps: []GuideStep{
				{Text: "On the Docker host, run a read-only socket proxy bound to its LAN address only (replace 10.0.0.30). POST=0 refuses every change:",
					Code: "mkdir -p ~/rackward-proxy && cd ~/rackward-proxy\ncat > compose.yaml <<'EOF'\nservices:\n  docker-proxy:\n    image: tecnativa/docker-socket-proxy\n    environment: { CONTAINERS: 1, IMAGES: 1, NETWORKS: 1, INFO: 1, POST: 0 }\n    volumes: [\"/var/run/docker.sock:/var/run/docker.sock:ro\"]\n    ports: [\"10.0.0.30:2375:2375\"]\n    restart: unless-stopped\nEOF\ndocker compose up -d"},
				{Text: "Allow only the Rackward host to port 2375 (ufw shown; use your firewall):",
					Code: "sudo ufw allow from <rackward-ip> to any port 2375 proto tcp"},
				{Text: "Check from the Rackward host: the first command lists containers, the second is refused (403).",
					Code: "curl -s http://10.0.0.30:2375/containers/json | head -c 200; echo\ncurl -s -o /dev/null -w '%{http_code}\\n' -X POST http://10.0.0.30:2375/containers/x/stop"},
				{Text: "In Rackward: the address is tcp://10.0.0.30:2375."},
				{Text: stepTest},
			},
			Check: "The proxy answers 403 to every POST and to every section you didn't turn on. Rackward also sends GET requests only.",
			Tips: []string{
				"\"containers: not allowed (CONTAINERS=1)\": turn that section on in the proxy's environment and run docker compose up -d again. IMAGES=1 gives image digests, NETWORKS=1 macvlan/ipvlan addresses.",
				"A host that is a Proxmox VM or LXC: its containers appear under that guest (matched by address), not as a second machine.",
				"Containers on the default bridge share the host's address: they're checked there, at the ports they publish only.",
				"Podman: run its Docker-compatible API (podman system service) and put the same socket proxy in front.",
			},
			Doc: "§8 Docker hosts",
		}},
	"portainer": {Category: "servers",
		Adds: "Every Docker environment a Portainer server manages (local, agents, edge agents that are up): each host's containers, images, published ports, networks and health checks.",
		Guide: Guide{
			Needs: []string{
				"Portainer 2.x (Community or Business Edition) and a login to it.",
			},
			Steps: []GuideStep{
				{Text: "Business Edition: Administration → User-related → Users → Add user: rackward. Give it the Read-only user role on every environment (Environments → each one → Manage access, or a team)."},
				{Text: "Community Edition has no read-only role. Use an administrator's token: other users may not see the containers made outside Portainer."},
				{Text: "Logged in as that user: click the user menu → My account → Access tokens → Add access token, description rackward. Copy the token: it's shown only once."},
				{Text: "In Rackward: the address is https://<portainer-ip>:9443 and the token. Tick \"Don't verify the TLS certificate\" for Portainer's self-signed one."},
				{Text: stepTest},
			},
			Check: "Rackward sends GET requests only (every change in Portainer is a POST, PUT or DELETE, refused inside Rackward before it's sent). With Business Edition, the Read-only user role enforces it on Portainer's side too.",
			Tips: []string{
				"\"environment …: down in Portainer\": Portainer can't reach that environment; its containers keep their last state until it's back.",
				"Kubernetes environments are skipped (not Docker).",
				"Don't add the same host as a Docker host too: it would be read twice (it still shows once).",
			},
			Doc: "§8a Portainer",
		}},
	"unraid": {Category: "storage",
		Adds: "Your Unraid server, its Docker containers and VMs, the array, disks, cache pools, shares (the Media page finds your media on them; Unraid gives sizes for the array and pools only) and parity checks.",
		Guide: Guide{
			Needs: []string{
				"Unraid 7.2 or newer (the API is built in). On 6.12–7.1, install the Unraid Connect plugin first.",
			},
			Steps: []GuideStep{
				{Text: "Settings → Management Access → API Keys → Create: name rackward, role Viewer, no extra permissions."},
				{Text: "Copy the key."},
				{Text: "In Rackward: the address is https://<unraid-ip> (or http:// on your LAN), paste the key. Tick \"Don't verify the TLS certificate\" for the self-signed one."},
				{Text: stepTest},
			},
			Check: "The Viewer role is read-only. Rackward checks the key's role once and warns if it's anything else.",
			Doc:   "§6a Unraid",
		}},
	"synology": {Category: "storage",
		Adds: "Your Synology NAS: NICs, installed packages, Container Manager containers, VMs, disks, storage pools, volumes and shared folders (with their sizes, for the Media page's storage) and Hyper Backup tasks.",
		Guide: Guide{
			Needs: []string{
				"DSM 7 and an admin login.",
			},
			Steps: []GuideStep{
				{Text: "Control Panel → User & Group → Create: name rackward, a long random password."},
				{Text: "Add it to the administrators group. DSM has no read-only admin, and disks and volumes only answer admins."},
				{Text: "Shared folder permissions: No access on every folder. Application permissions: Deny every application."},
				{Text: "If 2-step verification is enforced (Control Panel → Security → Account), exempt this user."},
				{Text: "In Rackward: the address is https://<nas-ip>:5001, the username and password."},
				{Text: stepTest},
			},
			Check: "Rackward sends only a fixed list of read calls; any other API is refused inside Rackward before it's sent.",
			Tips: []string{
				"Without the administrators group Rackward still reads the system, NICs and packages, and lists the rest as \"not read\".",
			},
			Doc: "§6b Synology",
		}},
	"caddy": {Category: "proxies",
		Adds: "Every site Caddy serves, where it sends it, and each name's certificate (expiry alerts).",
		Guide: Guide{
			Needs: []string{
				"Access to your Caddyfile. Caddy's admin API has no login and can rewrite your config, so it's never opened directly.",
			},
			Steps: []GuideStep{
				{Text: "Make a password hash for Rackward:", Code: "caddy hash-password --plaintext 'a-password'"},
				{Text: "Add a read-only window to your Caddyfile: a site on another port that passes only GET /config to the admin API, behind that password:",
					Code: ":2020 {\n\tbasicauth {\n\t\trackward <the hash>\n\t}\n\t@read {\n\t\tmethod GET\n\t\tpath /config /config/*\n\t}\n\thandle @read {\n\t\treverse_proxy localhost:2019 {\n\t\t\theader_up Host localhost:2019\n\t\t}\n\t}\n\trespond 403\n}"},
				{Text: "Reload Caddy:", Code: "systemctl reload caddy"},
				{Text: "In Rackward: the address is http://<caddy-ip>:2020, user rackward and the password."},
				{Text: stepTest},
			},
			Check: "The window answers only GET /config; anything else gets 403.",
			Doc:   "§11b Reverse proxies (Caddy)",
		}},
	"npm": {Category: "proxies",
		Adds: "Every proxy host in Nginx Proxy Manager, where it sends it, and each name's certificate (expiry alerts).",
		Guide: Guide{
			Needs: []string{
				"An admin login to Nginx Proxy Manager (its admin page, usually port 81).",
			},
			Steps: []GuideStep{
				{Text: "Users → Add User: e.g. rackward@example.com, not an administrator. Set a password for it."},
				{Text: "Its Permissions: Item Visibility All Items, Proxy Hosts View Only, Certificates View Only, everything else Hidden."},
				{Text: "In Rackward: the address is http://<npm-ip>:81, the user's email and password."},
				{Text: stepTest},
			},
			Check: "With View Only permissions the user can't change any host or certificate.",
			Doc:   "§11b Reverse proxies (Nginx Proxy Manager)",
		}},
	"traefik": {Category: "proxies",
		Adds: "Every router Traefik serves, where it sends it, and each name's certificate (expiry alerts).",
		Guide: Guide{
			Needs: []string{
				"Traefik's API turned on (it's read-only by design).",
			},
			Steps: []GuideStep{
				{Text: "Turn on the API: api: {} with a router to api@internal (ideally behind basic auth), or api.insecure: true on port 8080 on a trusted network."},
				{Text: "Optional, from the Rackward host: check it answers.", Code: "curl -s http://<traefik-ip>:8080/api/http/routers"},
				{Text: "In Rackward: the API address, plus the basic auth user and password if you set one."},
				{Text: stepTest},
			},
			Check: "Traefik's API has no write calls.",
			Doc:   "§11b Reverse proxies (Traefik)",
		}},
	"cloudflare": {Category: "proxies",
		Adds: "The public hostnames of your Cloudflare Tunnels and the service each one sends to.",
		Guide: Guide{
			Needs: []string{
				"A Cloudflare account with tunnels managed in the dashboard.",
			},
			Steps: []GuideStep{
				{Text: "Cloudflare dashboard → My Profile → API Tokens → Create Token → Custom token."},
				{Text: "Permissions: Account › Cloudflare Tunnel › Read. Account Resources: your account. Nothing else."},
				{Text: "Copy the token, and your Account ID (account home page, right column)."},
				{Text: "In Rackward: paste the token and the Account ID."},
				{Text: stepTest},
			},
			Check: "The token can only read tunnels.",
			Tips: []string{
				"A tunnel run from a local config.yml (not managed in the dashboard) is listed with a note: its hostnames aren't in the API.",
			},
			Doc: "§11b Reverse proxies (Cloudflare Tunnel)",
		}},
}
