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
	// More: further setup under its own heading, for what the source shows only
	// after steps on other machines (decision 0049).
	More []GuideSection `json:"more,omitempty"`
	// Check: how to tell the access is read-only.
	Check string `json:"check,omitempty"`
	// Tips: common problems and what they mean.
	Tips []string `json:"tips,omitempty"`
	// Doc: the setup guide section with the full version.
	Doc string `json:"doc"`
}

// GuideSection is a titled list of further steps.
type GuideSection struct {
	Title string      `json:"title"`
	Intro string      `json:"intro,omitempty"`
	Steps []GuideStep `json:"steps"`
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

// kindInfo is a kind's category and what it adds: in a few words for the picker, and in full beside its form.
type kindInfo struct {
	Category string
	Short    string
	Adds     string
	Guide    Guide
}

const (
	stepTest = "In Rackward: fill in the form and press Test: it reads the source once, shows what it found and any warnings about what it couldn't read. Then Save: the next scan starts right away."
)

// kubernetesRole is applied, not made with "kubectl create clusterrole": that refuses a list the cluster doesn't have, and
// many have no Gateway API or Knative (decision 0192).
const kubernetesRole = `apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: rackward-read
rules:
  - apiGroups: [""]
    resources: [nodes, pods, services]
    verbs: [get, list]
  - apiGroups: [apps]
    resources: [deployments, statefulsets, daemonsets]
    verbs: [get, list]
  - apiGroups: [networking.k8s.io]
    resources: [ingresses]
    verbs: [get, list]
  - apiGroups: [gateway.networking.k8s.io]
    resources: [gateways, listenersets, httproutes]
    verbs: [get, list]
  - apiGroups: [serving.knative.dev]
    resources: [domainmappings]
    verbs: [get, list]
`

var guides = map[string]kindInfo{
	"cups": {Category: "servers",
		Short: "USB printers on the map, toner and ink",
		Adds:  "The USB printers of a CUPS print server, each a device on the map with a dashed \"USB\" line to its machine, with its state and warnings such as low toner. A network printer Rackward knows and has no name for gets its name from CUPS.",
		Guide: Guide{
			Needs: []string{
				"A CUPS server, and the LAN address of the machine it runs on.",
				"The Rackward host must reach TCP 631 on it.",
				"A user name and password only if CUPS asks for them.",
			},
			Steps: []GuideStep{
				{Text: "On the CUPS server, keep a copy of its settings (-n keeps the first copy if you do this again):", Code: "sudo cp -n /etc/cups/cupsd.conf /etc/cups/cupsd.conf.before-rackward"},
				{Text: "Let CUPS listen on the network. In /etc/cups/cupsd.conf, change the line Listen localhost:631 into Port 631, or keep it and add this line:", Code: "Listen <cups-address>:631"},
				{Text: "In the <Location /> part of the same file, add this line for Rackward's address only. Don't remove the Allow lines already there: other computers that print on this server need them.", Code: "Allow from <rackward-address>"},
				{Text: "Check the file and restart CUPS:", Code: "sudo cupsd -t && sudo systemctl restart cups"},
				{Text: "Check from the Rackward host that it lists the printers (lpstat is in the package cups-client):", Code: "lpstat -h <cups-address>:631 -v"},
				{Text: "In Rackward: the address is http://<cups-address>:631, not localhost."},
				{Text: stepTest},
			},
			More: []GuideSection{{Title: "Undo", Steps: []GuideStep{
				{Text: "Put the copy back and restart CUPS:", Code: "sudo cp /etc/cups/cupsd.conf.before-rackward /etc/cups/cupsd.conf\nsudo systemctl restart cups"},
			}}},
			Check: "CUPS has no list-only access by address: an address that may list printers may usually print too. Rackward itself refuses to send anything but the question for the list.",
			Tips: []string{
				"CUPS in a container: publish port 631, and use the address of the Docker host.",
				"Rackward in Docker on the CUPS machine itself: CUPS sees a Docker address, not the LAN address, so that is the one to allow. To see it, add the line AccessLogLevel all to cupsd.conf, restart CUPS and press Test: the last line of /var/log/cups/access_log starts with the address. Take the line out again after that. In Rackward, always use the machine's LAN address, not 172.17.0.1 or host.docker.internal.",
				"HTTP 400: CUPS doesn't know itself by this address. Add a ServerAlias line with it to cupsd.conf and restart CUPS.",
				"HTTP 426: CUPS wants encryption. Start the address with https://. With a login on http://, the password goes over the network unencrypted.",
				"Status \"unknown\" is normal: CUPS doesn't notice that an idle printer is off. When it does say that a printer is offline, you get a printer warning.",
				"No USB line? The machine must be known from another source, with this address.",
				"Moved a printer to another CUPS server? Delete its queue on the old one, or Rackward can't tell which machine it is on.",
				"Two printers of one model without a serial number show as one.",
				"A printer on both USB and Wi-Fi can show twice.",
			},
			Doc: "§7b CUPS printers",
		}},
	"nut": {Category: "power",
		Short: "Every UPS it watches: battery, runtime, load",
		Adds:  "Every UPS a Network UPS Tools server watches (a UPS on USB to your NAS, Proxmox host or a Pi): on battery or mains, charge, runtime, load and watts, and the machines set to shut down on its signal. A power cut is noticed within seconds.",
		Guide: Guide{
			Needs: []string{
				"NUT's server (upsd) running on the machine the UPS is plugged into, listening on the network (port 3493). TrueNAS, Synology, Unraid and OPNsense have it built in (their UPS service); on Debian or Proxmox: apt install nut.",
				"The address of that machine.",
				"The Rackward host must reach TCP 3493.",
			},
			Steps: []GuideStep{
				{Text: "Debian, Ubuntu or Proxmox only: install NUT and describe a USB UPS in /etc/nut/ups.conf, if it isn't there yet (usbhid-ups covers most):", Code: "apt install nut\ncat >> /etc/nut/ups.conf <<'EOF'\n[ups]\n  driver = usbhid-ups\n  port = auto\nEOF"},
				{Text: "Same systems: in /etc/nut/nut.conf set this line (replacing MODE=none), or the server doesn't start:", Code: "MODE=netserver"},
				{Text: "Let upsd answer on the network, not only on localhost (TrueNAS, Synology: enable \"network UPS server\" / \"Enable network UPS server\" and allow the Rackward host). On Debian, in /etc/nut/upsd.conf:",
					Code: "LISTEN 0.0.0.0 3493"},
				{Text: "Restart it, then check from the Rackward host that it lists the UPS (upsc is in the nut-client package):",
					Code: "systemctl restart nut-server\nupsc -l <nut-host>"},
				{Text: "In Rackward: Address is the NUT host (add :port if it isn't 3493). No account is needed: reading is open in NUT."},
				{Text: stepTest},
			},
			Check: "Rackward sends only LIST UPS, LIST VAR, LIST CLIENT and GET VAR. It never logs in, so it can't run a UPS command (shutdown, beeper, test) or change a setting: those need a NUT user with \"actions\" or \"instcmds\", which Rackward doesn't have.",
			Tips: []string{
				"\"DRIVER-NOT-CONNECTED\": upsd runs but the UPS driver doesn't. Check ups.conf and the USB cable, then run upsdrvctl start (or reboot).",
				"Connection refused: upsd listens on 127.0.0.1 only (LISTEN in upsd.conf), or a firewall blocks TCP 3493.",
				"\"clients … ACCESS-DENIED\": an older NUT answers LIST CLIENT only after a login; everything else still works, only the shutdown list on the Power page stays empty.",
				"The same UPS read here and over its network card (SNMP) shows once when both report its serial.",
			},
			Doc: "§14g Power and UPS",
		}},
	"smartplug": {Category: "power",
		Short: "What one plug draws, and its energy counter",
		Adds:  "One smart plug with a power meter (Shelly or Tasmota): what the thing plugged into it draws, its energy counter and whether the relay is on.",
		Guide: Guide{
			Needs: []string{
				"A Shelly (Gen1, Plus/Pro Gen2, Gen3) or a plug running Tasmota, on your network, with a fixed address (a DHCP reservation).",
				"Its password, if you set one in its web page.",
				"The Rackward host must reach TCP 80 on the plug.",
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
				"\"not a Tasmota answer (and not a Shelly)\": the address is another device, or choose the Type by hand.",
				"401: a password is set on the plug; fill it in (Shelly Gen2+ uses digest auth with user admin).",
				"\"the plug has no power meter\": a plug without metering (Shelly Plug without PM, a Sonoff Basic): only on/off is shown.",
				"Plugs answer over plain HTTP only: keep them on a trusted network or VLAN.",
			},
			Doc: "§14g Power and UPS",
		}},
	"redfish": {Category: "power",
		Short: "Power draw, temperatures, fans, power supplies",
		Adds:  "A server's management controller (Dell iDRAC, HPE iLO, Lenovo XClarity, Supermicro, ASRock Rack…) over Redfish: what the server draws, its temperatures, fans and power supplies (with health alerts), and whether it's on, even when its OS is down.",
		Guide: Guide{
			Needs: []string{
				"The controller's address (https://<idrac-ip>) and an administrator login to its web page, to create a read-only account.",
				"Redfish on the controller: iDRAC 7/8 with firmware 2.40 or later, iDRAC 9, iLO 4 (2.30+) / 5 / 6, Supermicro X10 and later, most others since 2016.",
				"The Rackward host must reach TCP 443 on the controller (its own network address, not the server's).",
			},
			Steps: []GuideStep{
				{Text: "Create a read-only account. iDRAC: iDRAC Settings → Users → Local Users → Add, role Read Only (or the privilege Login only). iLO: Administration → User Administration → New, tick only \"Login\". Supermicro: Users → Add, privilege User. Or with Dell's racadm, replacing <n> with a free slot (racadm get iDRAC.Users.3.UserName shows an empty name when slot 3 is free):",
					Code: "racadm set iDRAC.Users.<n>.UserName rackward\nracadm set iDRAC.Users.<n>.Password '<password>'\nracadm set iDRAC.Users.<n>.Privilege 0x1\nracadm set iDRAC.Users.<n>.Enable 1"},
				{Text: "Check from the Rackward host that the account reads (curl asks for the password):",
					Code: "curl -skL -u rackward https://<controller-ip>/redfish/v1/Systems"},
				{Text: "In Rackward: Address is https://<controller-ip>, with that account. Rackward remembers the controller's self-signed certificate and accepts no other."},
				{Text: stepTest},
			},
			Check: "A Read Only / Login-only account can't power the server on or off, change BIOS settings or mount media; the controller refuses it. Rackward also sends only GET requests with basic auth (it opens no session).",
			Tips: []string{
				"\"protocol version not supported\": the controller's firmware only speaks old TLS. Update it.",
				"\"HTTP 404\" on /redfish/v1: Redfish is turned off (iDRAC: iDRAC Settings → Services → Redfish) or the firmware is too old.",
				"\"the account was refused (401)\": the user or password is wrong, or Redfish is off for it (iDRAC: the user needs the Redfish interface allowed on older firmware).",
				"Slow answers: controllers take a second or two per page; one read is about fifteen pages.",
				"The server shows once: Rackward merges it with what the OS's own source reports by its network cards' addresses.",
			},
			Doc: "§14g Power and UPS",
		}},
	"ilo": {Category: "power",
		Short: "An HP G7 server: power, temperatures, fans, drives",
		Adds:  "An HP ProLiant G7 server through its iLO 3: whether it's on, what it draws, its temperatures, fans, power supplies, processors, memory and drives (with health alerts), even when its OS is down.",
		Guide: Guide{
			Needs: []string{
				"The iLO's own address and an administrator login to its web page, to create an account for Rackward. Forgot the login? Restart the server and press F8 when it mentions iLO: you can add a user there.",
				"The newest iLO 3 firmware HP offers for it, if you can: old versions leave out parts of the health data.",
				"The Rackward host must reach TCP 443 on the iLO.",
			},
			Steps: []GuideStep{
				{Text: "Your browser refuses the iLO's page? It only allows newer encryption than an old iLO speaks. The F8 menu while the server starts can do the next step too."},
				{Text: "In the iLO: Administration → User Administration → New. User name and login name rackward, a long password, and no privilege ticked. Without any it can log in and look, nothing more."},
				{Text: "In Rackward: Address is https://<ilo-ip>, with that login name. Rackward remembers the iLO's self-signed certificate and accepts no other."},
				{Text: stepTest},
			},
			Check: "The iLO refuses to power the server on or off, mount media or change settings for an account without privileges. Rackward sends only two fixed questions, both in the iLO's read mode, and refuses anything else before it leaves.",
			Tips: []string{
				"\"protocol version not supported\" or \"handshake failure\": the iLO's firmware only speaks SSL 3.0. Update the iLO firmware.",
				"\"the account was refused\": use the login name, which can differ from the user name shown in the list.",
				"\"no XML interface at this address\": it's the server's own address, or a newer iLO: add that as Server controller (Redfish).",
				"Encryption this old is weak. Give Rackward an account and password used nowhere else, and keep the iLO on a network you trust.",
				"Every read shows up in the iLO's event log as an XML login.",
				"The health is slow: an iLO 3 can take half a minute for it. Rackward asks for it less often than for the rest.",
				"The server shows once: Rackward merges it with what its OS's own source reports by its network cards' addresses.",
			},
			Doc: "§14g Power and UPS",
		}},
	"msa": {Category: "storage",
		Short: "Disks, vdisks, controllers, power supplies, fans",
		Adds:  "Your HP P2000 / MSA disk array: every disk and vdisk with its RAID state, both controllers and their network ports, power supplies, fans, temperatures and host ports, with health alerts, and its volumes.",
		Guide: Guide{
			Needs: []string{
				"The address of one of the array's management ports (the network port on a controller) and a login of the level manage.",
				"The Rackward host must reach TCP 443 (or 80) on it.",
			},
			Steps: []GuideStep{
				{Text: "Create a user that can only look. In the array's web page: right-click the system → Configuration → Users → Add New User. User name rackward, level Monitor, and only the WBI (web) interface. Or in its command line over SSH or Telnet, which then asks for the password:",
					Code: "create user interfaces wbi level monitor rackward"},
				{Text: "In Rackward: Address is https://<management-port>, or http:// if its HTTPS is off, with that user. Rackward remembers a self-signed certificate and accepts no other."},
				{Text: stepTest},
			},
			Check: "The array refuses changes from a user of the level monitor. Rackward lets nothing out but its login, its list of \"show\" commands and the logout.",
			Tips: []string{
				"\"the account was refused\": wrong user or password, or the user may not use the WBI interface.",
				"\"no XML API at this address\": use a management port's address, not a server's.",
				"SAS, FC or iSCSI to your servers makes no difference: all of this comes over the management port.",
				"A vdisk given out completely to volumes is normal, so it isn't shown as full. How full a volume is only the server using it knows.",
				"One source per array is enough: each controller reports both.",
			},
			Doc: "§6e HP P2000 / MSA",
		}},
	"storwize": {Category: "storage",
		Short: "Drives, arrays, pools, canisters, power supplies",
		Adds:  "Your IBM Storwize: every enclosure, canister, power supply, battery and drive, its arrays and pools with their RAID state, what it draws and how warm it is (with health alerts), and its volumes and network ports.",
		Guide: Guide{
			Needs: []string{
				"The system's management address and a login that may create users (superuser works).",
				"The Rackward host must reach TCP 22 on it.",
			},
			Steps: []GuideStep{
				{Text: "Create a user that can only look. In its web page: Access → Users → Create User, name rackward, user group Monitor, with a password. Or in its command line:",
					Code: "ssh superuser@<system-ip>\nmkuser -name rackward -usergrp Monitor -password '<password>'"},
				{Text: "In Rackward: enter the management address, the user and the password, leave \"SSH key fingerprint\" empty and press Test. The message shows the fingerprint of the system's SSH key."},
				{Text: "Copy that fingerprint (SHA256:…) into the field. From then on Rackward notices if something else answers at this address. To be sure of it the first time, compare it with what a computer you trust sees:",
					Code: "ssh-keyscan <system-ip> 2>/dev/null | ssh-keygen -lf -"},
				{Text: stepTest},
			},
			Check: "The Monitor group can only look: the system refuses changes from it. Rackward sends only a fixed list of ls… commands.",
			Tips: []string{
				"\"the system shows another SSH key\": it was reinstalled or replaced, or something else has its address now. The password wasn't sent.",
				"\"the account was refused\": wrong user or password, or the user only has an SSH key.",
				"\"not read: lsenclosurestats\": this system doesn't measure power and temperature. The rest works.",
				"A pool given out completely to volumes is normal. It only counts as filling up when its volumes were promised more than there is.",
				"Linux or Proxmox on the controllers instead of IBM's software? Then add it as a Linux host or as Proxmox, not with this source.",
			},
			Doc: "§6f IBM Storwize",
		}},
	"pbs": {Category: "backups",
		Short: "Every backup, its jobs, and how full it is",
		Adds:  "Your Proxmox Backup Server: datastores, how full they are and when they will be, the newest backup of every guest and host (it counts for the Proxmox guest it came from), verify, prune, sync and garbage-collection jobs, and failed backups.",
		Guide: Guide{
			Needs: []string{
				"A shell on the backup server as root (Administration → Shell in its web UI works).",
				"Its address: https://<pbs-ip>:8007.",
				"The Rackward host must reach TCP 8007.",
			},
			Steps: []GuideStep{
				{Text: "Create a user and an API token, both with the read-only Audit role:",
					Code: "proxmox-backup-manager user create rackward@pbs --comment \"Rackward read-only\"\nproxmox-backup-manager acl update / Audit --auth-id rackward@pbs\nproxmox-backup-manager user generate-token rackward@pbs rackward\nproxmox-backup-manager acl update / Audit --auth-id 'rackward@pbs!rackward'"},
				{Text: "Copy the token's value (a UUID) from the output. It's shown only once."},
				{Text: "If you have sync jobs with a remote: let both see the remotes. Without it the server leaves those jobs out of its list, with no error:",
					Code: "proxmox-backup-manager acl update /remote RemoteAudit --auth-id rackward@pbs\nproxmox-backup-manager acl update /remote RemoteAudit --auth-id 'rackward@pbs!rackward'"},
				{Text: "In Rackward: Token ID is rackward@pbs!rackward, Token secret is the UUID. Rackward remembers the server's default self-signed certificate and accepts no other."},
				{Text: stepTest},
			},
			Check: "Audit holds only Datastore.Audit and Sys.Audit, and RemoteAudit only Remote.Audit: the token can list backups and jobs, never read their contents, start a job or delete anything. Rackward also sends GET requests only.",
			Tips: []string{
				"Lost the token's value: delete the token (Configuration → Access Control → API Token) and run the last two lines of the first step again.",
				"401: the token ID or secret is wrong (the ID includes \"!rackward\"; the separator before the secret is a colon).",
				"403 or an empty list: the token's ACL is missing (tokens don't inherit the user's): run the last line of the first step again.",
				"A sync job is missing from Backups: the user or the token lacks RemoteAudit on /remote.",
				"A guest's PBS backups count for the Proxmox guest when the backup's comment is the guest's name, which is Proxmox's default notes template ({{guestname}}).",
			},
			Doc: "§14d Backups",
		}},
	"backup_status": {Category: "backups",
		Short: "The newest copy of each host, from your own script",
		Adds:  "Backups made by a script (restic, Borg, anything else): the newest copy of each host, and failed runs when the script reports them.",
		Guide: Guide{
			Needs: []string{
				"A backup script you can add one line to, and somewhere Rackward can read its output: a web server, or a path on the Rackward host.",
			},
			Steps: []GuideStep{
				{Text: "restic: after each backup, write the snapshot list where Rackward can read it:",
					Code: "restic snapshots --json > /var/www/html/restic-status.tmp && mv /var/www/html/restic-status.tmp /var/www/html/restic-status.json"},
				{Text: "Borg: the same with borg info. Borg writes times without a time zone: if this machine's differs from the Rackward host's, put Rackward's in front of borg, for example TZ=Europe/Berlin or TZ=UTC.",
					Code: "borg info --json --last 10 \"$BORG_REPO\" > /var/www/html/borg-status.tmp && mv /var/www/html/borg-status.tmp /var/www/html/borg-status.json"},
				{Text: "To report failures too, write Rackward's own format instead (one job per backup; status ok, warning or failed):",
					Code: "{\"rackward_backup_status\": 1, \"jobs\": [{\"name\": \"nightly\", \"host\": \"web-01\", \"tool\": \"restic\",\n  \"last_run\": \"2026-11-26T02:00:00Z\", \"status\": \"failed\", \"error\": \"repository locked\",\n  \"last_success\": \"2026-11-25T02:00:00Z\"}]}"},
				{Text: "In Rackward: the file's address (http://<host>/restic-status.json) or file:///path on the Rackward host."},
				{Text: stepTest},
			},
			Check: "Rackward only reads the file. It never talks to the repository, and needs no repository password.",
			Tips: []string{
				"A file:// path under /home or /tmp isn't found: the installed service can't see those. Put the file elsewhere, such as /var/lib/backup/.",
				"It fails only sometimes: Rackward read a half-written file. Write to a temporary name, then mv it into place, as above.",
				"Test shows backup copies or jobs, not devices: that's expected for this source.",
				"\"not a restic, Borg or Rackward status file\": the file is empty or something else; open it in a browser.",
				"A file:// path must be readable by the rackward user (the systemd unit runs as it).",
				"restic and Borg list only backups that worked: a run that fails shows as the copy getting old, not as a failure. Use Rackward's format to report failures.",
			},
			Doc: "§14d Backups",
		}},
	"unifi": {Category: "network",
		Short: "Switches, access points, ports, clients, networks",
		Adds:  "Every UniFi switch, access point and gateway, their ports, PoE and VLANs, the cables between them (LLDP), every client and the port it's on, and the site's networks: subnets, VLANs, DHCP ranges, reservations and port forwards. Each device's firmware, and newer firmware the controller offers; updates of the console's apps, like UniFi Network. Each access point's radios and how well it hears each wireless client, for the floor plans' Wi-Fi coverage.",
		Guide: Guide{
			Needs: []string{
				"The address of your UniFi OS console (UDM, UCG, Cloud Key), UniFi OS Server, or self-hosted Network application.",
				"An admin login to the console, to create a read-only account.",
				"The Rackward host must reach it: TCP 443 (a console) or 8443 (a self-hosted application).",
			},
			Steps: []GuideStep{
				{Text: "In the UniFi console open Admins & Users → Add Admin."},
				{Text: "Tick \"Restrict to local access only\", set the username (e.g. rackward) and a strong password."},
				{Text: "Set the Network role to View Only. No other app needs access."},
				{Text: "Optional: to see updates of Protect, Access or Talk too, set their role to View Only as well. That role also opens Protect's live video and recordings, Access's visitors or Talk's call log to this account. Rackward doesn't read them."},
				{Text: "Leave MFA off for this account: an API login can't answer a one-time code."},
				{Text: "In Rackward: the address is https://<console-ip> (UniFi OS Server: https://<host>:11443; self-hosted Network application: https://<host>:8443). Type is unifi-os for a console and UniFi OS Server, controller for a self-hosted Network application. Fill in the username and password and leave API key empty."},
				{Text: "Site stays \"default\" for the first site. For another one, open it in the browser and copy the code after /network/ or /site/ in the address bar (not the name you gave the site)."},
				{Text: stepTest},
			},
			Check: "The account must not be a super admin: in Admins & Users its role shows View Only.",
			Tips: []string{
				"\"HTTP 404\" on login: the Type is wrong for this address (unifi-os / controller).",
				"\"HTTP 429\": the console limits sign-ins after failed ones. Wait a few minutes, then Test again.",
				"The login works but stat/device fails: the Site code is wrong, or the account has no role in Network.",
				"A ui.com cloud account doesn't work: create the local one above.",
				"\"is_super=true\" in the Test result: the account is a super admin. Set its Network role to View Only.",
				"The API key field is an alternative to the password that hasn't been tried on a real console: use the account.",
				"401 / \"login failed\": wrong password, or MFA is on for the account.",
				"Protect, Access or Talk isn't on Updates: the account has no role in it. The console only names the apps an account may open.",
				"Self-signed certificate (the default): Rackward remembers it once you've typed the address, and accepts no other.",
				"No networks or port VLANs on the IP addresses page: the account can't read the network settings (rest/networkconf). View Only can; a custom role may not.",
			},
			Doc: "§3 UniFi Network",
		}},
	"omada": {Category: "network",
		Short: "Switches, access points, gateway, clients, networks",
		Adds:  "Every switch, access point and gateway of an Omada site: model, serial, firmware, ports with their VLANs, speed, PoE and LAGs, the cables between them, every client with the port or access point it's on, and the site's networks: subnets, VLANs, DHCP ranges, leases, reservations, port forwards and VPN servers. Each access point's radios and how well it hears each wireless client, for the floor plans' Wi-Fi coverage.",
		Guide: Guide{
			Needs: []string{
				"An Omada controller, version 6.4 or newer: an OC200, OC300 or OC400, or the software controller. Access points and switches without a controller can't be read this way; a switch can over SNMP.",
				"Its admin login, to create a read-only client.",
				"The Rackward host must reach it: TCP 8043 (the software controller) or 443 (an OC200, OC300 or OC400).",
			},
			Steps: []GuideStep{
				{Text: "In the controller choose the global view (all sites, at the top), then Settings → Platform Integration → Open API → Add New Credential (before 6.4: Add New App)."},
				{Text: "Name it rackward, set the mode to Client (before 6.4: Client Credentials) and the role to Viewer, give it the site to show, and set the validity period to Permanent."},
				{Text: "Apply, then copy the client ID and the client secret. The secret is shown only once."},
				{Text: "In Rackward: the address is the one you open the controller at, with its port, e.g. https://<controller>:8043. Fill in the client ID and secret."},
				{Text: "Site stays empty when there is only one. Otherwise type its name as the controller shows it; for a second site add a second source."},
				{Text: stepTest},
			},
			Check: "The credential's role in the Open API list is Viewer: with it the controller refuses changes.",
			Tips: []string{
				"\"sign-in refused\": the client ID or secret is wrong, the credential has run out (its validity period), or its mode isn't Client.",
				"\"doesn't answer as an Omada controller\": the port is missing, or the address is a switch's or access point's own page.",
				"\"the client sees no site\": edit the credential and give it the site.",
				"Self-signed certificate (the default): Rackward remembers it once you've typed the address, and accepts no other.",
				"\"not read: …\" in the Test result: this controller version or your gateway doesn't have that part. The rest is still read.",
				"Built from TP-Link's documentation and tried on an empty controller, not with real devices yet. If something is missing or wrong, please open an issue.",
			},
			Doc: "§3a TP-Link Omada",
		}},
	"mikrotik": {Category: "network",
		Short: "Ports, MAC table, neighbours, VLANs, updates",
		Adds:  "A MikroTik router or switch on RouterOS 7: ports, bonds, the MAC table, LLDP neighbours (confirmed cables), IP addresses, the devices in its ARP table as clients, LACP partners, bridge VLANs, and the RouterOS / RouterBOOT update its last check found.",
		Guide: Guide{
			Needs: []string{
				"RouterOS v7 with the REST API (it comes with www-ssl, the HTTPS service).",
				"A terminal (WinBox or SSH) on the device as an admin.",
				"The IP address of the Rackward host, to allow only it.",
				"The Rackward host must reach TCP 443 on the device.",
			},
			Steps: []GuideStep{
				{Text: "Create a read-only group and user, allowed only from the Rackward host (keep the quotes around the password):",
					Code: "/user group add name=rackward-ro policy=read,api,rest-api\n/user add name=rackward group=rackward-ro password=\"<strong>\" address=<rackward-ip>/32"},
				{Text: "Turn on HTTPS for the REST API (a self-signed certificate is fine). If you also use WebFig over HTTPS, add your computer: address=<rackward-ip>/32,<your-ip>/32",
					Code: "/certificate add name=rackward-ca common-name=rackward-ca key-usage=key-cert-sign,crl-sign\n/certificate sign rackward-ca\n/certificate add name=rest common-name=<router-ip> subject-alt-name=IP:<router-ip>\n/certificate sign rest ca=rackward-ca\n/ip service set www-ssl certificate=rest disabled=no address=<rackward-ip>/32"},
				{Text: "Turn on LLDP on every port, so cables are confirmed from both ends:",
					Code: "/ip neighbor discovery-settings set discover-interface-list=all protocol=cdp,lldp,mndp"},
				{Text: "Optional, for the Updates page: System → Packages → Check For Updates (Rackward reads the last result and never starts a check)."},
				{Text: "In Rackward: the address is https://<router-ip>. Rackward remembers the self-signed certificate and accepts no other."},
				{Text: stepTest},
			},
			Check: "The group has only read, api and rest-api: Rackward can't change anything with it.",
			Tips: []string{
				"401: wrong password, or the request doesn't come from the address allowed on the user (/user print detail).",
				"A timeout from the WAN side: the router's firewall drops it. Add an input rule that accepts TCP 443 from the Rackward host, above the drop rules.",
				"\"monitor-slaves … not read\": bonds to hosts without LLDP can't be linked to their ports.",
				"Your provider's gateway is listed as a client: add the interface it is on to the interface list WAN (Interfaces → Interface List).",
				"A switch on SwitchOS (not RouterOS)? Use \"MikroTik SwitchOS\" instead.",
				"Connection refused: www-ssl is off, or its address list doesn't include the Rackward host.",
			},
			Doc: "§4 MikroTik RouterOS",
		}},
	"swos": {Category: "network",
		Short: "Ports, MAC table, LAGs, SFP modules, VLANs",
		Adds:  "A MikroTik switch on SwitchOS: ports and link speed, the MAC table (which device is on which port), LAGs and their LACP partners, SFP modules and each port's VLANs.",
		Guide: Guide{
			Needs: []string{
				"The switch's address and its admin password (SwitchOS has one account only).",
				"The Rackward host must reach TCP 80 on the switch.",
			},
			Steps: []GuideStep{
				{Text: "SwitchOS ships with a blank admin password. Open the switch's web page → System tab, and set a strong one."},
				{Text: "On the same tab, set Allow From: SwitchOS is plain HTTP, so this is its main protection. It takes one address or one network (like 10.0.0.0/24). Make sure both the Rackward host and your own computer are inside it, or you lock yourself out."},
				{Text: "Optional, from the Rackward host: 401 means a password is set, 200 means it's still blank.", Code: "curl -s -o /dev/null -w '%{http_code}\\n' --digest -u 'admin:' http://<switch-ip>/link.b"},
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
	"tplink_easysmart": {Category: "network",
		Short: "Ports, link speed, LAGs, VLANs",
		Adds:  "A TP-Link TL-SG108E or TL-SG108PE: ports and link speed, LAGs, and each port's VLANs (802.1Q). It is put on the map when another switch sees it, with the devices behind it, but without their ports: these switches don't show which device is on which port.",
		Guide: Guide{
			Needs: []string{
				"The switch's address and its admin password (it has one account only).",
				"The Rackward host must reach TCP 80 on the switch.",
				"A switch or router next to it that shows its MAC table (UniFi, MikroTik, SNMP), to find its place on the map.",
			},
			Steps: []GuideStep{
				{Text: "Open the switch's web page and sign in. If it still has the password admin, set a strong one: System → User Account."},
				{Text: "In Rackward: the address is http://<switch-ip>, user admin, the password you set."},
				{Text: stepTest},
				{Text: "Optional: add the cables of the devices behind it by hand, to give each its port."},
			},
			Check: "The switch has no read-only accounts. Rackward asks for a fixed list of four pages, and signs out after every scan.",
			Tips: []string{
				"Its web page is plain HTTP: keep it on a network you trust.",
				"The switch probably knows who is signed in by address. If you open its page from the Rackward host itself, a scan can sign you out.",
				"\"too many people are signed in\": close other sign-ins, or wait for the next scan.",
				"Not on the map? Another switch, an access point or a device Rackward doesn't know behind the same port makes its place unclear. Add its cable by hand.",
				"The TL-SG108PE (V3) doesn't tell how much power its PoE ports give.",
			},
			Doc: "§5h TP-Link Easy Smart",
		}},
	"openwrt": {Category: "network",
		Short: "Ports, VLANs, WAN, DHCP leases, WireGuard",
		Adds:  "An OpenWrt router: its ports, VLANs and networks, the WAN and its state, the ARP table (which hosts are on each network), DHCP leases, port forwards, UPnP mappings, WireGuard servers and peers. Alerts when a VPN tunnel drops or stops answering.",
		Guide: Guide{
			Needs: []string{
				"OpenWrt 21.02 or newer with LuCI (it provides the /ubus endpoint Rackward reads).",
				"SSH to the router as root, once, to create a read-only login.",
				"The Rackward host must reach the router's web port (TCP 80 or 443). Its IP address is the <rackward-ip> in the commands.",
			},
			Steps: []GuideStep{
				{Text: "Create a read-only ACL that names exactly what Rackward reads:",
					Code: "cat > /usr/share/rpcd/acl.d/rackward.json <<'EOF'\n{\n  \"rackward-read\": {\n    \"description\": \"Rackward: read-only\",\n    \"read\": {\n      \"ubus\": {\n        \"system\": [\"board\"],\n        \"network.interface\": [\"dump\"],\n        \"network.device\": [\"status\"],\n        \"uci\": [\"get\"],\n        \"luci-rpc\": [\"getDHCPLeases\", \"getHostHints\"],\n        \"luci.wireguard\": [\"getWgInstances\"],\n        \"luci.upnp\": [\"get_status\"],\n        \"file\": [\"read\"]\n      },\n      \"uci\": [\"network\", \"firewall\", \"dhcp\", \"upnpd\", \"system\", \"wireless\", \"dropbear\", \"uhttpd\"],\n      \"file\": { \"/proc/net/arp\": [\"read\"] }\n    }\n  }\n}\nEOF"},
				{Text: "Add a login that has only that ACL, for reading (no write list). uhttpd -m turns the password into a hash. Run this once (again adds a second login), and use a password without a single quote:",
					Code: "uci add rpcd login\nuci set rpcd.@login[-1].username='rackward'\nuci set rpcd.@login[-1].password=\"$(uhttpd -m 'a-long-password')\"\nuci add_list rpcd.@login[-1].read='rackward-read'\nuci commit rpcd\n/etc/init.d/rpcd restart"},
				{Text: "If Rackward reaches the router from its WAN side (a router VM, or Rackward on the upstream network), allow only the Rackward host to its web port:",
					Code: "uci add firewall rule\nuci set firewall.@rule[-1].name='rackward-read'\nuci set firewall.@rule[-1].src='wan'\nuci set firewall.@rule[-1].src_ip='<rackward-ip>'\nuci set firewall.@rule[-1].proto='tcp'\nuci set firewall.@rule[-1].dest_port='80 443'\nuci set firewall.@rule[-1].target='ACCEPT'\nuci commit firewall\nservice firewall restart"},
				{Text: "In Rackward: the address is http://<router-ip> (https:// with luci-ssl; Rackward remembers its self-signed certificate and accepts no other), user rackward and the password."},
				{Text: stepTest},
			},
			More: []GuideSection{{
				Title: "Optional: devices behind this router",
				Intro: "If Rackward sits on the router's WAN side, it sees the LAN's hosts through the router but can't check their services until it can reach them.",
				Steps: []GuideStep{
					{Text: "On the router, let only the Rackward host open connections into the LAN:", Code: "uci add firewall rule\nuci set firewall.@rule[-1].name='rackward-monitor'\nuci set firewall.@rule[-1].src='wan'\nuci set firewall.@rule[-1].dest='lan'\nuci set firewall.@rule[-1].src_ip='<rackward-ip>'\nuci set firewall.@rule[-1].proto='tcp'\nuci set firewall.@rule[-1].target='ACCEPT'\nuci commit firewall\nservice firewall reload"},
					{Text: "On the Rackward host (or your main router), add a route to that LAN through the router's WAN address. This command lasts until a reboot: also save it in your network settings.", Code: "ip route add <lan-subnet> via <router-wan-ip>"},
					{Text: "If the router forwards ports from its WAN, limit each forward to the WAN address (src_dip). Otherwise they answer for the LAN's addresses too, and Rackward lists services that aren't there."},
				},
			}},
			Check: "The login has a read list and no write list: rpcd refuses every call that changes something. Rackward also sends only the calls in the ACL above, and writes a warning to its log if the login can write.",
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
		Short: "Interfaces, gateways, DHCP, port forwards, VPNs",
		Adds:  "An OPNsense firewall: interfaces and VLANs, each gateway's state (alerts when the WAN is down), the ARP table, DHCP leases, port forwards, WireGuard and OpenVPN peers.",
		Guide: Guide{
			Needs: []string{
				"OPNsense 24.1 or newer (port forwards need 26.1: older versions have no API for them).",
				"An admin login to the web GUI.",
				"The Rackward host must reach the web GUI (TCP 443, or your port).",
			},
			Steps: []GuideStep{
				{Text: "System → Access → Groups → Add: name rackward. Under Assigned Privileges tick only: Dashboard (all), Status: Interfaces, Status: Gateways, Interfaces: Other Types: VLAN, Diagnostics: ARP Table, Status: DHCP leases (or Services: Dnsmasq DNS/DHCP / Kea DHCP: Leases, whichever serves DHCP), Firewall: NAT: Port Forward, VPN: WireGuard, Status: OpenVPN."},
				{Text: "System → Access → Users → Add: name rackward, a long random password, member of the rackward group only. Save."},
				{Text: "Edit the user → API keys → + : a file downloads with two lines, key=… and secret=…. It's the only copy: paste each into its own field."},
				{Text: "In Rackward: the address is https://<firewall-ip>, the key and the secret. Rackward remembers the default self-signed certificate and accepts no other."},
				{Text: stepTest},
			},
			Check: "Rackward sends GET requests only (OPNsense changes go through POST), and the user can open only the pages above. A part the user can't read is listed under the Test result; the rest still works.",
			Tips: []string{
				"401: wrong key or secret, or the user is disabled.",
				"A timeout and Rackward is on the WAN side: add a WAN rule that lets only the Rackward host reach the web GUI port. On a private WAN, also untick Block private networks on the WAN interface.",
				"\"not allowed\" on one part: add the privilege named next to it to the rackward group.",
				"\"forwards: not on this router\": OPNsense before 26.1 has no API for port forwards.",
				"Config history (optional): config.xml needs Diagnostics: Configuration History. That page can also revert the configuration, so it's not in the steps: add it only if you want OPNsense's config versions on the Configs page. Secrets are masked before anything is kept.",
			},
			Doc: "§5b OPNsense",
		}},
	"fritzbox": {Category: "network",
		Short: "Every device it knows, DHCP, internet connection",
		Adds:  "A FRITZ!Box: every device it knows (name, address, Wi-Fi or cable, online or not) for the map, DHCP leases, firmware updates on the Updates page, and the internet connection's state (alerts when it's down).",
		Guide: Guide{
			Needs: []string{
				"A FRITZ!Box with FRITZ!OS 7.x or 8.x, and its admin login (to make the user below).",
				"The Rackward host must reach the box on TCP 49000 (or 49443 for https).",
			},
			Steps: []GuideStep{
				{Text: "Home Network → Network → Network Settings: tick Allow access for applications (that's TR-064), and for the internet connection's state also Transmit status information over UPnP. Apply."},
				{Text: "System → FRITZ!Box Users → Add User: name rackward, a long random password. Under rights, untick everything: no internet access, no FRITZ!Box settings, no voice messages or call list, no Smart Home, no NAS. Apply (the box may ask you to confirm on a phone or with a button)."},
				{Text: "In Rackward: the address is http://<box-ip> (Rackward talks to TR-064 on port 49000 by itself), user rackward and the password. For https://<box-ip> Rackward uses port 49443 and remembers the box's self-signed certificate."},
				{Text: stepTest},
			},
			Check: "The user has no rights, so the box refuses it every setting. Rackward sends only the reads the box allows a user with no rights (the device list and the firmware state) and the UPnP status, never an action that changes something; anything else is refused before it leaves Rackward.",
			Tips: []string{
				"\"refused the login\": wrong username or password. After a few wrong tries the box answers 503 for a while: wait a minute.",
				"\"TR-064 isn't answering\" or connection refused on port 49000: Allow access for applications is off.",
				"\"wan: turn on … Transmit status information over UPnP\": the internet connection's state is read only with that ticked. The rest works without it.",
				"Port forwards, DHCP ranges and Wi-Fi settings aren't read: the box shows them only to users with the FRITZ!Box settings right, which can also change them.",
				"Devices the box hasn't seen for a while are listed by the box but not added to the map; DHCP leases are kept for all.",
				"A FRITZ!Repeater or a second FRITZ!Box in mesh mode is a device of its own: add it as a source too to read the devices on it.",
			},
			Doc: "§5e FRITZ!Box",
		}},
	"velop": {Category: "network",
		Short: "Mesh nodes, which device is on which, DHCP",
		Adds:  "A Linksys Velop mesh: every node, which node each device is on (Wi-Fi with its band and signal), how the nodes reach each other, DHCP leases, firmware updates, and the internet connection's state (alerts when it's down). Works in bridge mode too, without the router parts.",
		Guide: Guide{
			Needs: []string{
				"A Velop mesh with its main (parent) node set up. Newest models that only work with the Linksys app may not answer; tell us if yours doesn't.",
				"The admin password of the Velop itself (the one its web page asks for).",
				"The Rackward host must reach the main node on TCP 80 (or 443 for https).",
			},
			Steps: []GuideStep{
				{Text: "Find the main node's address. If the Velop is your router, it's your gateway (the address your devices use as router). In bridge mode, look it up in your router's device list."},
				{Text: "Open that address in a browser and sign in with the admin password, to be sure it's the right one. A Velop locks its admin account after some wrong passwords."},
				{Text: "In Rackward: that address and the admin password. For https://, Rackward remembers the Velop's self-signed certificate and accepts no other."},
				{Text: stepTest},
			},
			Check: "This access is not read-only on the Velop's side: Linksys has no login that can only read, and the admin password can change everything. Rackward sends a fixed list of eight reads and refuses anything else before it leaves. The password is stored encrypted. Over http:// it crosses your network readable, as it does when you sign in to the Velop's own page. If you'd rather not store it, add the nodes by hand (Map → Add → Device) and put devices on them with Map → Add → Wi-Fi.",
			Tips: []string{
				"\"refused the admin password\": Rackward then waits an hour before it tries again, so it doesn't lock the admin account. Save the source with the right password to try at once.",
				"\"this is one of the other nodes\": use the main node's address.",
				"\"isn't a Velop mesh\": it's another Linksys router, which isn't supported.",
				"No signal beside some devices: the nodes measure only now and then, and Rackward doesn't make them. A reading older than an hour isn't shown.",
				"Devices on a cable are listed, but not which port: the Velop doesn't say. Add the cable by hand if you want it on the map.",
			},
			Doc: "§5f Linksys Velop",
		}},
	"edgeos": {Category: "network",
		Short: "Ports, VLANs, DHCP, port forwards, internet connection",
		Adds:  "A Ubiquiti EdgeRouter: its ports, networks and VLANs, DHCP pools, leases and reservations, port forwards, and the internet connection's state (alerts when it's down).",
		Guide: Guide{
			Needs: []string{
				"An EdgeRouter with EdgeOS 2 or 3, and its admin login (to make the user below). UniFi gateways are another source: UniFi.",
				"The Rackward host must reach the router's web page (TCP 443, or your port).",
			},
			Steps: []GuideStep{
				{Text: "EdgeOS web page → Users → Add User: name rackward, a long random password, level Operator."},
				{Text: "In Rackward: the address is https://<router-ip>, user rackward and the password. Rackward remembers the router's own self-signed certificate and accepts no other."},
				{Text: "Optional, to find the devices behind the router: turn on its SNMP agent (System → SNMP Agent) with a long random community, and fill in the same community in Rackward."},
				{Text: stepTest},
			},
			Check: "An Operator can look but not change: EdgeOS turns its changes down. Rackward also sends GET requests only, plus the login and one subscription to the port state; anything else is refused before it leaves. Over SNMP it only reads.",
			Tips: []string{
				"\"refused the login\": wrong username or password. Try them on the router's own web page.",
				"No devices behind it on the map: fill in the SNMP community (step 3). If that is done, the Rackward host must reach the router on UDP 161. An agent that only answers SNMP v3 or on another port: leave the community empty and add the router as an SNMP device too.",
				"The internet connection counts as down when the port has no link, no address or no default route. A provider that is down behind a modem that is up isn't noticed.",
				"VPN peers and config history aren't read.",
			},
			Doc: "§5g Ubiquiti EdgeRouter",
		}},
	"genieacs": {Category: "network",
		Short: "Any router with TR-069 management, through GenieACS",
		Adds:  "A router you manage over TR-069: model, serial and firmware, ports, networks and DHCP, the internet connection's state (alerts when it's down), connected devices, port forwards, Wi-Fi radios and who is on them. Its settings are on the device page, with which Wi-Fi settings the router lets TR-069 change; passwords are masked. Rackward changes nothing.",
		Guide: Guide{
			Needs: []string{
				"A GenieACS server (1.2 or newer) the router can reach on TCP 7547.",
				"The router's admin page, with its TR-069 settings (often under Management or System). If your provider manages the router over TR-069, changing the ACS address ends that.",
				"The Rackward host must reach GenieACS's API on TCP 7557. That API has no login and can change routers: let only the Rackward host reach it.",
			},
			Steps: []GuideStep{
				{Text: "On the router, turn TR069 management on. ACS server address: http://<genieacs-ip>:7547. Inform interval: 300 (seconds)."},
				{Text: "ACS username and password: what your GenieACS asks routers for. A new GenieACS asks for nothing, so any value works. Connection request username and password: choose your own. Rackward needs none of these."},
				{Text: "Save, and wait until the router is listed on GenieACS's own page (port 3000) under Devices. Its ID there is the device ID."},
				{Text: "GenieACS keeps few values up to date by itself. On its page: Admin → Provisions → New, name rackward, and paste this script. It only reads from the router.", Code: genieProvision},
				{Text: "Then Admin → Presets → New: name rackward, provision rackward, the rest as it is. The values arrive with the router's next inform."},
				{Text: "In Rackward: the address is http://<genieacs-ip>:7557. Fill in the device ID if GenieACS has more than one device."},
				{Text: stepTest},
			},
			Check: "Rackward sends only GET requests to GenieACS's device list; anything else is refused before it leaves. GenieACS's API itself has no read-only login, so limit who can reach port 7557.",
			Tips: []string{
				"\"no router has reported to GenieACS yet\": check the ACS address on the router, and that it reaches GenieACS on TCP 7547.",
				"\"GenieACS has no such parameters stored\": the script above isn't active yet, the router hasn't reported since, or the router doesn't offer that part.",
				"\"didn't answer like GenieACS's API\": the port is probably that of the web page (3000) or of the routers (7547). Use 7557.",
				"What you see is as old as the router's last inform. After three missed ones the router's state is unknown.",
				"Routers usually report an empty Wi-Fi password over TR-069. An empty one here doesn't mean the network is open.",
			},
			Doc: "§5h TR-069 routers (GenieACS)",
		}},
	"pfsense": {Category: "network",
		Short: "Interfaces, gateways, DHCP, port forwards, VPNs",
		Adds:  "A pfSense firewall: interfaces and VLANs, each gateway's state (alerts when the WAN is down), the ARP table, DHCP leases, port forwards, WireGuard and OpenVPN peers.",
		Guide: Guide{
			Needs: []string{
				"pfSense CE or Plus. pfSense has no API of its own: the first step installs the REST API package v2.",
				"An admin login to the web GUI.",
				"The Rackward host must reach the web GUI (TCP 443, or your port).",
			},
			Steps: []GuideStep{
				{Text: "Install the package: Diagnostics → Command Prompt (or SSH). The file name carries your pfSense version: change 2.8.1 to yours (github.com/pfrest/pfSense-pkg-RESTAPI/releases lists them). pfSense Plus uses pkg-static -C /dev/null add.", Code: "pkg-static add https://github.com/pfrest/pfSense-pkg-RESTAPI/releases/latest/download/pfSense-2.8.1-pkg-RESTAPI.pkg"},
				{Text: "System → REST API → Settings: enable it, authentication methods include API Key."},
				{Text: "System → User Manager → Add: name rackward, a long random password. Effective privileges: only the REST API read privileges api-v2-system-version-get, api-v2-system-hostname-get, api-v2-status-interfaces-get, api-v2-interface-vlans-get, api-v2-status-gateways-get, api-v2-diagnostics-arp_table-get, api-v2-status-dhcp_server-leases-get, api-v2-firewall-nat-port_forwards-get, api-v2-vpn-wireguard-peers-get, api-v2-status-openvpn-servers-get. No WebCfg pages."},
				{Text: "System → REST API → Keys → Add, logged in as (or for) rackward. Copy the key: it's shown only once."},
				{Text: "In Rackward: the address is https://<firewall-ip> and the key. Rackward remembers the default self-signed certificate and accepts no other."},
				{Text: stepTest},
			},
			Check: "Each privilege above is a -get one: the key can read those endpoints and nothing else. Rackward also sends GET requests only.",
			Tips: []string{
				"It stopped working after a pfSense upgrade: upgrades remove the package. Install it again for the new version.",
				"\"HTTP 404\": the package isn't installed or is turned off. 401: wrong key, or API Key isn't an allowed authentication method.",
				"A timeout and Rackward is on the WAN side: add a WAN rule that lets only the Rackward host reach the web GUI port. On a private WAN, also untick Block private networks on the WAN interface.",
				"\"not allowed\" on one part: add the privilege named next to it.",
				"WireGuard peers are listed as configured; the REST API doesn't say which are connected.",
				"No config history: the REST API can't read config.xml. Use pfSense's AutoConfigBackup for that.",
			},
			Doc: "§5c pfSense",
		}},
	"pihole": {Category: "network",
		Short: "Names for your devices, DHCP, blocking on or off",
		Adds:  "Your Pi-hole: local DNS records and DHCP names give your devices real names; upstreams, blocking on or off (a notice when it's turned off), the DHCP pool, leases and reservations. Its DNS port is checked, so a stopped Pi-hole is one alert.",
		Guide: Guide{
			Needs: []string{
				"Pi-hole v6 (its REST API). Pi-hole 5 isn't supported: update first (pihole -up).",
				"Its web password, to create an app password.",
				"The Rackward host must reach its web port (TCP 80 or 443, or yours). Port 53 (TCP) too, for the DNS check.",
			},
			Steps: []GuideStep{
				{Text: "Pi-hole web UI → Settings → Web interface / API → switch Basic at the top right to Expert → Configure app password → Enable new app password. Copy it: it's shown only once."},
				{Text: "In Rackward: the address is http://<pihole-ip> (or https://), and the app password. Add :port if the web UI uses another one, and leave out /admin. A Pi-hole without a password needs none."},
				{Text: stepTest},
			},
			Check: "Pi-hole has no read-only login: an app password can change settings. Rackward sends GET requests only, plus the one login request (POST /api/auth), and keeps its session instead of logging in every time.",
			Tips: []string{
				"\"HTTP 429\" after many tests: Pi-hole limits open sessions. Wait for old ones to expire, delete them under Settings → Web interface / API, or raise webserver.api.max_sessions.",
				"\"login refused\": the app password was regenerated or mistyped.",
				"\"has a password\": the Pi-hole has one; add the app password to the source.",
				"Several names for one address (a reverse proxy's services) don't rename the proxy: only an address with one name names its device.",
			},
			Doc: "§5d DNS and DHCP servers",
		}},
	"adguard": {Category: "network",
		Short: "Names for your devices, DHCP, protection on or off",
		Adds:  "Your AdGuard Home: DNS rewrites, its named clients and DHCP names give devices real names; upstreams, protection on or off, DHCP pool, leases and static leases. Its DNS port is checked.",
		Guide: Guide{
			Needs: []string{
				"AdGuard Home 0.107 or newer and its admin login.",
				"The Rackward host must reach its web port, and port 53 (TCP) for the DNS check.",
			},
			Steps: []GuideStep{
				{Text: "Use the AdGuard Home username and password. AdGuard Home has no read-only user. To keep a separate login, stop AdGuard Home first (it overwrites the file while running), add a second user under users: in AdGuardHome.yaml, then start it. Make the bcrypt password with (package apache2-utils):", Code: "htpasswd -B -n -b rackward '<password>'"},
				{Text: "In Rackward: the address is the one you open its dashboard on: http://<adguard-ip> with its port (often 80, or 3000 if you kept the setup port). Then the username and password."},
				{Text: stepTest},
			},
			Check: "Rackward sends GET requests only: every change in AdGuard Home's API is a POST, refused inside Rackward before it's sent.",
			Tips: []string{
				"Refused even with the right password: AdGuard Home blocks an address for a while after too many wrong ones. Wait, or restart AdGuard Home.",
				"\"check the username and password\": a typo, or a user removed from AdGuardHome.yaml.",
				"Clients you named in AdGuard (Settings → Client settings) by IP or MAC name those devices in Rackward.",
			},
			Doc: "§5d DNS and DHCP servers",
		}},
	"technitium": {Category: "network",
		Short: "Names for your devices, zones, DHCP scopes",
		Adds:  "Your Technitium DNS Server: records of your zones and DHCP names give devices real names; forwarders, blocking on or off, DHCP scopes, leases and reservations. Its DNS port is checked.",
		Guide: Guide{
			Needs: []string{
				"Technitium DNS Server 10 or newer (users and groups) and an admin login.",
				"The Rackward host must reach TCP 5380 (or 53443 for HTTPS), and port 53 (TCP) for the DNS check.",
			},
			Steps: []GuideStep{
				{Text: "Administration → Groups → Add: rackward."},
				{Text: "Administration → Permissions: edit Dashboard, Zones, Settings and DHCP Server, and give the group rackward View only on each. Then Zones → open each of your zones → Permissions: View for rackward there too, or its records stay out."},
				{Text: "Administration → Users → Add: rackward, a long random password, member of the rackward group only."},
				{Text: "Administration → Sessions → Create Token: user rackward, token name rackward. Copy the token: it's shown only once."},
				{Text: "In Rackward: the address is http://<server-ip>:5380 (or https:// on 53443), and the token."},
				{Text: stepTest},
			},
			Check: "The token belongs to a user whose group can only view: Technitium refuses every change. Rackward also sends GET requests only.",
			Tips: []string{
				"A zone's records are missing: each zone has its own permissions, a new one too. Give the group View there.",
				"\"token refused\": the token was deleted or the user disabled.",
				"\"Access was denied\" on one part: give the group View on that section (Zones, DHCP Server).",
				"Only primary zones you made are read (not reverse zones or built-in ones), up to 20.",
			},
			Doc: "§5d DNS and DHCP servers",
		}},
	"telltaledns": {Category: "network",
		Short: "Names for your devices, local names, blocking on or off",
		Adds:  "Your TelltaleDNS: its local names, the devices you named in it, and the names it has from your router or mDNS give devices real names; upstreams, and blocking on or off. Its DNS port is checked.",
		Guide: Guide{
			Needs: []string{
				"TelltaleDNS 0.14 or newer and a login for its web UI.",
				"The Rackward host must reach TCP 8053, and port 53 (TCP) for the DNS check.",
			},
			Steps: []GuideStep{
				{Text: "In TelltaleDNS: Settings → API tokens. Make a token named rackward, of the kind \"a role\", with the scope read. Copy it: it's shown only once."},
				{Text: "In Rackward: the address is http://<telltale-ip>:8053 (https:// if you turned on TLS), and the token."},
				{Text: stepTest},
			},
			Check: "A token with the scope read can only view: TelltaleDNS refuses every change. Rackward also sends GET requests only.",
			Tips: []string{
				"\"check credentials\": the token was revoked, or copied incompletely (it starts with tt_).",
				"TelltaleDNS runs no DHCP server: the leases it lists are your router's. They name devices here; add the router as a source for its DHCP pools.",
				"In a cluster, add one node. Blocking is shown for that node. Add the others as sources too to have each one checked.",
				"Blocking paused for one group only still counts as on.",
			},
			Doc: "§5d DNS and DHCP servers",
		}},
	"kea": {Category: "network",
		Short: "Subnets, pools, reservations and leases",
		Adds:  "Your Kea DHCPv4 server: subnets, pools, reservations and leases; reservation and lease names name your devices. If the DHCP server stops answering, that's one alert.",
		Guide: Guide{
			Needs: []string{
				"Kea 3 (or 2.x with its Control Agent), and the lease_cmds hook loaded in kea-dhcp4 for leases.",
				"The Rackward host must reach the port you choose below (Kea 2.x: the Control Agent's, TCP 8000).",
			},
			Steps: []GuideStep{
				{Text: "Kea 3: let the DHCP server answer by itself. In kea-dhcp4.conf, add an http entry to \"control-sockets\" inside \"Dhcp4\", with the server's own address. If the file still has \"control-socket\" (one, without the s), move that entry into the list. Then restart kea-dhcp4.",
					Code: "\"control-sockets\": [\n  {\n    \"socket-type\": \"http\",\n    \"socket-address\": \"<kea-host>\",\n    \"socket-port\": 8004,\n    \"authentication\": {\n      \"type\": \"basic\",\n      \"clients\": [ { \"user\": \"rackward\", \"password\": \"…\" } ]\n    }\n  }\n]"},
				{Text: "Kea 2.x instead: use the Control Agent, which Kea 3.2 removed. In kea-ctrl-agent.conf set http-host to an address Rackward can reach (127.0.0.1 by default), add the same \"authentication\" block, and restart it. Its port is 8000."},
				{Text: "In your firewall, allow only the Rackward host to that port: whoever reaches it can change your DHCP server."},
				{Text: "For leases: add the lease_cmds hook to kea-dhcp4.conf and restart kea-dhcp4. The library's folder differs by system (find / -name libdhcp_lease_cmds.so):",
					Code: "\"hooks-libraries\": [ { \"library\": \"/usr/lib/x86_64-linux-gnu/kea/hooks/libdhcp_lease_cmds.so\" } ]"},
				{Text: "Optional, from the Rackward host: check that it answers (curl asks for the password).", Code: "curl -s -u rackward -H 'Content-Type: application/json' -d '{\"command\":\"config-get\",\"service\":[\"dhcp4\"]}' http://<kea-host>:8004/"},
				{Text: "In Rackward: the address is http://<kea-host>:8004 (Kea 2.x: port 8000), and the username and password from above."},
				{Text: stepTest},
			},
			Check: "Kea has no read-only users. Rackward sends only two commands, config-get and lease4-get-all, and refuses any other before it's sent.",
			Tips: []string{
				"401: wrong username or password. Connection refused from Rackward but not on the server: Kea still listens on 127.0.0.1.",
				"It stopped after an update to Kea 3.2: the Control Agent is gone. Do the first step and change the port in Rackward.",
				"\"lease_cmds hook\": leases need it; pools and reservations are read without it.",
				"\"doesn't answer its control agent\": the agent runs, kea-dhcp4 doesn't (or its control socket isn't configured).",
			},
			Doc: "§5d DNS and DHCP servers",
		}},
	"snmp": {Category: "network",
		Short: "Any switch, router, UPS or PDU that answers SNMP",
		Adds:  "Any switch or router that answers SNMP: ports, link and speed, the MAC table, VLANs, LLDP neighbours when it has them, model and serial, and the devices on a router's networks. Also a UPS or rack PDU with a network card (APC, Eaton, CyberPower, Tripp Lite…): battery, runtime, load, watts and outlets. And a VMware ESXi host: its VMs with their network cards' MACs, the hardware and the datastores.",
		Guide: Guide{
			Needs: []string{
				"SNMP turned on in the device's settings (usually under System or Management).",
				"v3: a user with an authentication and a privacy password (8+ characters each). v1/v2c: the community string.",
				"The Rackward host must reach UDP 161 on the device.",
			},
			Steps: []GuideStep{
				{Text: "On the device, turn on SNMP. Prefer v3 with authentication and privacy (authPriv); use v2c only if the device offers nothing else, and keep it on a management network."},
				{Text: "Allow requests only from the Rackward host if the device has that setting."},
				{Text: "Optional, from the Rackward host (Debian / Ubuntu: apt install snmp): check that it answers. For v2c:", Code: "snmpget -v2c -c <community> <device-ip> 1.3.6.1.2.1.1.5.0"}, {Text: "For v3 (use the protocols you set on the device):", Code: "snmpget -v3 -l authPriv -u <user> -a SHA-256 -A '<auth-password>' -x AES -X '<privacy-password>' <device-ip> 1.3.6.1.2.1.1.5.0"},
				{Text: "In Rackward: Address is the device's IP (add :port if it isn't 161), pick the version, fill in the community (v1/v2c), or for v3 the user, both protocols and both passwords exactly as set on the device. MikroTik SwitchOS: v1 or v2c, community on its SNMP tab."},
				{Text: stepTest},
			},
			Check: "Rackward sends GET requests only, never SET. Use a read-only community or a v3 user with read access only.",
			Tips: []string{
				"\"answered without sysDescr\", or ports but no MAC table or neighbours: the user's or community's view is limited. Allow it to read the whole tree (OID 1).",
				"v3 fails: the authentication or privacy protocol differs from the device's, or a password is under 8 characters.",
				"Timeout: SNMP is off, the community/user is wrong (devices don't answer a wrong one at all), or a firewall blocks UDP 161.",
				"Read each device with one source: a UniFi or MikroTik device already read by its own source doesn't need SNMP too. An EdgeRouter does: only SNMP says which devices are on its networks.",
				"A UPS or PDU card (APC Network Management Card, Eaton Network-M2, CyberPower RMCARD): add it as an SNMP device like a switch; Rackward reads its UPS or PDU MIB (setup guide §14g). APC cards ship with v1 community public: set your own, read-only.",
				"A VMware ESXi host: add it under Servers → VMware ESXi, which has its own step-by-step guide (it is read over SNMP all the same).",
				"A Cisco switch, wireless controller or access point: choose Cisco, which has the commands for it. One already added here is read the same way.",
			},
			Doc: "§9 Generic SNMP devices",
		}},
	"cisco": {Category: "network",
		Short: "Switches, wireless controllers, access points",
		Adds:  "A Cisco switch (Catalyst, Nexus, or the small business SG, CBS and C1200/C1300 series): its ports with speed, PoE and VLANs, port channels, which device is on which port in every VLAN, and the cables to its neighbours over CDP and LLDP. Access points, desk phones and other Cisco switches it hears over CDP are put on the map too, also without a source of their own. A wireless controller (Catalyst 9800, the older AireOS ones, or the one inside a Cisco Business or Mobility Express access point) adds every access point with its radios, and who is on its Wi-Fi.",
		Guide: Guide{
			Needs: []string{
				"A login to the switch or controller that may change its configuration, once, to turn SNMP on.",
				"The IP address of the Rackward host, to allow only it.",
				"The Rackward host must reach UDP 161 on the device.",
			},
			Steps: []GuideStep{
				{Text: "Catalyst (IOS, IOS XE), with SNMP v2c: in a terminal on the switch, make a read-only community that only the Rackward host may use. Pick a long random one: it travels in clear text.",
					Code: "configure terminal\nip access-list standard RACKWARD\n permit host <rackward-ip>\nexit\nsnmp-server community <community> RO RACKWARD\nend"},
				{Text: "Or with SNMP v3, which is encrypted. The second line lets the user read the MAC table of each VLAN: without it only devices in VLAN 1 get a cable.",
					Code: "configure terminal\nsnmp-server group RACKWARD v3 priv\nsnmp-server group RACKWARD v3 priv context vlan- match prefix\nsnmp-server user rackward RACKWARD v3 auth sha <auth-password> priv aes 128 <privacy-password>\nend"},
				{Text: "CDP is on unless someone turned it off. Turn LLDP on as well, so devices of other makers are recognised too, then save the configuration:",
					Code: "configure terminal\ncdp run\nlldp run\nend\nwrite memory"},
				{Text: "A small business switch (SG, CBS, C1200, C1300) is set up on its web page, in the advanced view: turn the SNMP service on under Security → TCP/UDP Services, then add a read-only community, or a v3 user in a read-only group, under SNMP."},
				{Text: "Access points: if they have a controller, add the controller as a source of its own. On a Catalyst 9800 use the same commands as above; an AireOS controller has it under Management → SNMP → Communities. Access points under a controller answer no SNMP themselves. Without a controller, add each access point the same way as a switch."},
				{Text: "In Rackward: Address is the device's IP. With v2c, fill in the community. With v3, the user is rackward, Authentication is SHA, Privacy is AES, and the two passwords are the ones from the command."},
				{Text: stepTest},
			},
			Check: "RO in the community line, and a v3 group without a write view, can't change anything. Rackward sends GET requests only, never SET.",
			Tips: []string{
				"\"the MAC tables of its VLANs: the switch gave none\": with v3, the line with context vlan- is missing. An older IOS that refuses \"match prefix\" takes one line per VLAN: snmp-server group RACKWARD v3 priv context vlan-20.",
				"Timeout: the access list doesn't allow the Rackward host, the community is wrong (the switch doesn't answer a wrong one at all), or a firewall blocks UDP 161.",
				"v3 fails though the passwords are right: they need 8 characters or more, and the protocols must match the command (auth sha is SHA, priv aes 128 is AES).",
				"An access point or phone is missing: Rackward learns of it over CDP. show cdp neighbors on the switch lists what it hears.",
				"Several switches: add each one. A stack is one switch with one address. Between two that are both added, a cable is confirmed from both ends.",
				"Meraki access points and switches are managed in Meraki's cloud: a Catalyst they are plugged into still shows them, but they can't be read themselves.",
				"Something missing or wrong? Tell us the model and what the Test showed: this was built from Cisco's documentation and recordings of real switches, without one of our own.",
				"Saved here, it is an SNMP source: in config.yaml it goes under collectors: snmp:.",
			},
			Doc: "§9c Cisco",
		}},
	"esxi": {Category: "servers",
		Short: "Every VM, the host's hardware, datastores",
		Adds:  "A standalone VMware ESXi host: every VM with its network cards' MACs (which place it on the map behind its switch port), guest OS and power state, the host's vendor, model, serial and ESXi version, and its VMFS and NFS datastores with size and use.",
		Guide: Guide{
			Needs: []string{
				"ESXi 6.7 or later (verified on 6.7 U3 and 8.0 U3), standalone or managed by vCenter: Rackward reads the host itself.",
				"Root access to the host's shell over SSH, once, to turn the SNMP agent on (it is off by default).",
				"Two passwords of 8+ characters for the SNMPv3 user: one for authentication, one for privacy.",
				"The Rackward host must reach UDP 161 on the ESXi host.",
			},
			Steps: []GuideStep{
				{Text: "In the ESXi host client, turn on SSH: Manage → Services → TSM-SSH → Start. Log in as root."},
				{Text: "Put each password in a file of its own, so neither ends up in the shell history:",
					Code: "printf '%s' '<auth-password>' > /tmp/snmp-auth\nprintf '%s' '<privacy-password>' > /tmp/snmp-priv\nchmod 600 /tmp/snmp-auth /tmp/snmp-priv"},
				{Text: "Set the protocols (SHA1 and AES128 are the only ones ESXi 6.7 and 8.0 offer) and turn the agent on. Turning it on generates the engine ID the hashes depend on, so do it before hashing:",
					Code: "esxcli system snmp set --authentication SHA1 --privacy AES128\nesxcli system snmp set --enable true"},
				{Text: "Hash the two passwords. It prints an Authhash and a Privhash:",
					Code: "esxcli system snmp hash --auth-hash /tmp/snmp-auth --priv-hash /tmp/snmp-priv"},
				{Text: "Create the user rackward from the two hashes, delete the files, and check: it should say Enable: true and list rackward/…/priv:",
					Code: "esxcli system snmp set --users rackward/<authhash>/<privhash>/priv\nrm /tmp/snmp-auth /tmp/snmp-priv\nesxcli system snmp get"},
				{Text: "Optional: ESXi opens its snmp firewall rule to any address when the agent starts. To allow only the Rackward host:",
					Code: "esxcli network firewall ruleset set -r snmp --allowed-all false\nesxcli network firewall ruleset allowedip add -r snmp -i <rackward-ip>"},
				{Text: "You can turn SSH off again (TSM-SSH → Stop): the agent keeps running."},
				{Text: "Optional, from the Rackward host (Debian / Ubuntu: apt install snmp): check that it answers with its version and lists the VM names:",
					Code: "snmpget -v3 -l authPriv -u rackward -a SHA -A '<auth-password>' -x AES -X '<privacy-password>' <esxi-ip> 1.3.6.1.2.1.1.1.0\nsnmpwalk -v3 -l authPriv -u rackward -a SHA -A '<auth-password>' -x AES -X '<privacy-password>' <esxi-ip> 1.3.6.1.4.1.6876.2.1.1.2"},
				{Text: "Optional, from the Rackward host: prove the agent can't change anything. The SET to sysContact gets no answer (Timeout), and the value reads back unchanged:",
					Code: "snmpset -v3 -l authPriv -u rackward -a SHA -A '<auth-password>' -x AES -X '<privacy-password>' -r 0 <esxi-ip> 1.3.6.1.2.1.1.4.0 s test\nsnmpget -v3 -l authPriv -u rackward -a SHA -A '<auth-password>' -x AES -X '<privacy-password>' <esxi-ip> 1.3.6.1.2.1.1.4.0"},
				{Text: "In Rackward: Address is the host's IP, User is rackward, and the two passwords are the ones you put in the files. Version, authentication (SHA) and privacy (AES) are already set to what ESXi uses."},
				{Text: stepTest},
			},
			Check: "ESXi's SNMP agent has no SET support at all: a SET gets no answer and changes nothing, whatever the user's rights. Rackward sends GET requests only. The optional step above shows it.",
			Tips: []string{
				"Timeout: the agent is off (esxcli system snmp get shows Enable: false), the firewall rule doesn't allow the Rackward host, or a password or protocol doesn't match.",
				"It worked, then stopped after the engine ID changed (esxcli system snmp set --engineid): the hashes depend on it. Run the hash and --users steps again.",
				"Datastores show by their UUID (612bb77e-…), not their name: ESXi's agent gives no datastore names. esxcli storage filesystem list maps UUIDs to names. ESXi 7 and later also list the OSDATA system volume as a disk.",
				"VMs have no IP addresses: the agent doesn't serve them. A VM's address comes from another source (your router's DHCP leases or ARP table).",
				"A VM shows no OS: ESXi reports one only when VMware Tools runs in it.",
				"A VM that has never been powered on has no MAC yet, so it isn't placed on the map until it runs.",
				"A VM deleted on the host stays in the inventory as gone, like other guests.",
				"Saved here, it is an SNMP source: in config.yaml the same host goes under collectors: snmp: with version v3, auth_protocol SHA and priv_protocol AES.",
			},
			Doc: "§9b VMware ESXi (over SNMP)",
		}},
	"proxmox": {Category: "servers",
		Short: "Nodes, VMs, containers, disks, backups, updates",
		Adds:  "Your Proxmox nodes, every VM and LXC with their addresses, bridges and bonds, plus disks, SMART, ZFS pools, storage and when it will be full, backup jobs, each guest's last backup, and the updates waiting (Proxmox VE's newer version, pending packages).",
		Guide: Guide{
			Needs: []string{
				"A shell on any Proxmox node as root (Shell in the web UI works).",
				"The address of one node (https://<node-ip>:8006). One source covers the whole cluster.",
				"The Rackward host must reach TCP 8006 on that node.",
			},
			Steps: []GuideStep{
				{Text: "Create a user with the read-only PVEAuditor role and an API token for it:",
					Code: "pveum user add rackward@pve --comment \"Rackward read-only\"\npveum acl modify / --users rackward@pve --roles PVEAuditor\npveum user token add rackward@pve rackward --privsep 1\npveum acl modify / --tokens 'rackward@pve!rackward' --roles PVEAuditor"},
				{Text: "Copy the token secret it prints (a UUID). It's shown only once."},
				{Text: "In Rackward: Token ID is rackward@pve!rackward, Token secret is the UUID. Rackward remembers Proxmox's default self-signed certificate and accepts no other."},
				{Text: stepTest},
				{Text: "Then give your VMs an address in Rackward: see \"So every VM and container shows up fully\" below."},
			},
			More: []GuideSection{{
				Title: "So every VM and container shows up fully",
				Intro: "Every VM and container is listed right away. Its address, and so its web apps and checks (Services, Home), needs the guest to be running and its address known. Containers report theirs by themselves: nothing to install. VMs need the QEMU guest agent.",
				Steps: []GuideStep{
					{Text: "Install the agent inside each VM. Debian / Ubuntu:", Code: "apt update && apt install -y qemu-guest-agent"},
					{Text: "Fedora / Rocky / Alma:", Code: "dnf install -y qemu-guest-agent"},
					{Text: "Alpine:", Code: "apk add qemu-guest-agent\nrc-update add qemu-guest-agent\nrc-service qemu-guest-agent start"},
					{Text: "OpenWrt (it has no apt; this works with both of its package managers):", Code: "if command -v apk >/dev/null; then apk update && apk add qemu-ga; else opkg update && opkg install qemu-ga; fi"},
					{Text: "Windows: run virtio-win-guest-tools.exe from the VirtIO driver ISO. OPNsense: System → Firmware → Plugins → os-qemu-guest-agent. Home Assistant OS has the agent built in."},
					{Text: "In Proxmox, select the VM → Options → QEMU Guest Agent → turn on \"Use QEMU Guest Agent\". Or from the Proxmox shell (replace 100 with the VM's ID):", Code: "qm set 100 --agent enabled=1"},
					{Text: "Shut the VM down and start it again from Proxmox. A reboot from inside the VM isn't enough: the agent's device is added only at a fresh start."},
					{Text: "In the Proxmox shell, check which running VMs answer. Repeat the steps for those that don't:", Code: "for id in $(qm list | awk 'NR>1 && $3==\"running\" {print $1}'); do\n  if qm agent \"$id\" ping >/dev/null 2>&1; then echo \"VM $id: agent answers\"; else echo \"VM $id: no answer\"; fi\ndone"},
					{Text: "Proxmox 8 only: PVEAuditor can't ask the agent (the privilege that can, VM.Monitor, isn't read-only, so don't add it). A VM's address then comes from your router or UniFi source, matched by its MAC address. The same covers a VM that can't run the agent."},
					{Text: "The Rackward host must be able to reach the guests. For guests on a network behind a router VM, add a route to that network and let the Rackward host through the router's firewall."},
					{Text: "A web app on an unusual port: put its URL, with the port, in the guest's Notes in Proxmox (http://10.0.0.40:8096) and Rackward tries that port too."},
					{Text: "Optional, for SSH logins and failed services from inside guests: Logs → Where logs come from → Proxmox has one block for every container and one for every VM."},
					{Text: "Optional, for each node's own journal (SSH logins, sudo, link changes): one more read-only privilege, granted on / (on /nodes it would replace PVEAuditor there):", Code: "pveum role add RackwardLogs -privs \"Sys.Syslog\"\npveum acl modify / --users rackward@pve --roles RackwardLogs\npveum acl modify / --tokens 'rackward@pve!rackward' --roles RackwardLogs"},
					{Text: "Optional, so the map shows which switch port each Proxmox host is cabled to: install lldpd on the host (setup guide §7).", Code: "apt update && apt install -y lldpd\nprintf '%s\\n' 'configure lldp portidsubtype ifname' 'configure system interface pattern *,!fw*,!veth*,!tap*,!vmbr*' > /etc/lldpd.d/rackward.conf\nsystemctl enable --now lldpd && systemctl restart lldpd"},
				},
			}},
			Check: "PVEAuditor holds only *.Audit privileges: Rackward can see, never start, stop or change anything.",
			Tips: []string{
				"Test finds no VMs or containers: the token has no rights. Both acl lines are needed, for the user and for the token.",
				"Lost the secret, or \"token already exists\": remove the token (Datacenter → Permissions → API Tokens) and run the last two pveum lines again. \"user already exists\" is fine.",
				"Separate standalone nodes (not a cluster) need one source each.",
				"401: the token ID or secret is wrong (the ID includes \"!rackward\").",
				"403 on some parts: the token's ACL is missing; run the last pveum line again.",
				"A VM with no address or web apps: its guest agent isn't answering. See \"So every VM and container shows up fully\".",
			},
			Doc: "§2 Proxmox VE",
		}},
	"truenas": {Category: "storage",
		Short: "Pools, disks, datasets, apps, updates",
		Adds:  "Your TrueNAS system, NICs and bonds, installed apps (whether they run, their ports and updates), pools (with scrub and resilver), dataset sizes (for the Media page's storage), disks, temperatures, TrueNAS's own SMART alerts, and which datasets replication, cloud sync or rsync copy off the box, and the TrueNAS update the NAS has found.",
		Guide: Guide{
			Needs: []string{
				"TrueNAS 25.04 or newer (older versions only have the REST API, which isn't supported).",
				"An admin login to the TrueNAS web UI.",
				"The Rackward host must reach TCP 443.",
			},
			Steps: []GuideStep{
				{Text: "Credentials → Users → Add: username rackward, role Read-only Administrator, no shell."},
				{Text: "Credentials → API Keys → Add, bound to the rackward user. Copy the key: it's shown only once."},
				{Text: "In Rackward: the address is https://<truenas-ip>, paste the key. Rackward remembers a self-signed certificate and accepts no other."},
				{Text: stepTest},
			},
			Check: "The key's user has the Read-only Administrator role; Rackward writes a warning to its log if it can do more.",
			Tips: []string{
				"Always use https://. TrueNAS revokes an API key that is sent over http: create a new key if that happened.",
				"\"API key refused\": the key was revoked, reset or expired, or its user is disabled.",
				"The key must belong to the rackward user: a key of an admin or root can change things.",
			},
			Doc: "§6 TrueNAS",
		}},
	"docker": {Category: "servers",
		Short: "Every container, its ports, image and health",
		Adds:  "A Docker (or Podman) host: every container under the host it runs on, with its image and digest, the ports it publishes (checked and on the start page), its own LAN address on macvlan/ipvlan networks, its health check, and its Homepage labels as Home suggestions.",
		Guide: Guide{
			Needs: []string{
				"SSH to the Docker host, and Docker Compose on it (or docker run).",
				"Never expose the Docker socket itself over TCP: it gives full control of the host. A socket proxy passes only the read calls you allow.",
				"The Rackward host must reach TCP 2375 on the Docker host. Its IP address is the <rackward-ip> in the commands.",
			},
			Steps: []GuideStep{
				{Text: "On the Docker host, run a read-only socket proxy bound to its LAN address only (replace 10.0.0.30). POST=0 refuses every change:",
					Code: "mkdir -p ~/rackward-proxy && cd ~/rackward-proxy\ncat > compose.yaml <<'EOF'\nservices:\n  docker-proxy:\n    image: tecnativa/docker-socket-proxy\n    environment: { CONTAINERS: 1, IMAGES: 1, NETWORKS: 1, INFO: 1, POST: 0 }\n    volumes: [\"/var/run/docker.sock:/var/run/docker.sock:ro\"]\n    ports: [\"10.0.0.30:2375:2375\"]\n    restart: unless-stopped\nEOF\ndocker compose up -d"},
				{Text: "Allow only the Rackward host to that port. ufw can't do this: Docker's published ports bypass it. Add the rule to Docker's own chain, kept across reboots by a small service (on the Docker host, as root; replace <rackward-ip>):", Code: "cat > /etc/systemd/system/rackward-proxy-firewall.service <<'EOF'\n[Unit]\nDescription=Only Rackward may reach the Docker socket proxy\nAfter=docker.service\nRequires=docker.service\n[Service]\nType=oneshot\nExecStart=/usr/sbin/iptables -I DOCKER-USER -p tcp -m conntrack --ctorigdstport 2375 --ctdir ORIGINAL ! -s <rackward-ip> -j DROP\n[Install]\nWantedBy=multi-user.target\nEOF\nsystemctl daemon-reload && systemctl enable --now rackward-proxy-firewall"}, {Text: "Check from the Rackward host: the first command lists containers, the second is refused (403). From any other computer, the first should time out.",
					Code: "curl -s http://10.0.0.30:2375/containers/json | head -c 200; echo\ncurl -s -o /dev/null -w '%{http_code}\\n' -X POST http://10.0.0.30:2375/containers/x/stop"},
				{Text: "In Rackward: the address is tcp://10.0.0.30:2375."},
				{Text: stepTest},
			},
			Check: "The proxy answers 403 to every POST and to every section you didn't turn on. Rackward also sends GET requests only.",
			Tips: []string{
				"A timeout from the Rackward host: the firewall rule names the wrong address, or the proxy is bound to another IP (docker compose ps).",
				"Test finds no containers: CONTAINERS=1 is missing, or this is rootless Docker or Podman, whose socket is elsewhere: mount that one into the proxy.",
				"Docker on the Rackward host itself: use the same proxy on 127.0.0.1. The unix socket needs Rackward's user in the docker group, which is root on that machine.",
				"\"containers: not allowed (CONTAINERS=1)\": turn that section on in the proxy's environment and run docker compose up -d again. IMAGES=1 gives image digests and the ports of containers on the host's network, NETWORKS=1 macvlan/ipvlan addresses.",
				"A host that is a Proxmox VM or LXC: its containers appear under that guest (matched by address), not as a second machine.",
				"Containers on the default bridge share the host's address: they're checked there, at the ports they publish only.",
				"A container is missing on Services: the list at the bottom of that page says why. On the host's network, it's checked at the ports its image declares (needs IMAGES=1). No port found: Check a port… beside it.",
				"Podman: turn on its Docker-compatible API (systemctl --user enable --now podman.socket, and loginctl enable-linger so it runs without you signed in) and mount /run/user/<your user's number>/podman/podman.sock into the proxy instead. It doesn't say whether health checks pass. Its ports obey the machine's own firewall: use ufw there instead of the service above.",
				"Homepage labels (homepage.name, homepage.group, homepage.widget.*…) become suggestions on the container's Home card in edit mode. Labels whose name carries a credential word (key, password, token, username…) are never kept: type a widget's key in its editor.",
			},
			Doc: "§8 Docker hosts",
		}},
	"duplicati": {Category: "backups",
		Short: "Every Duplicati job: when it last worked, and why it failed",
		Adds:  "Duplicati's jobs with their schedule, last good run, size and the reason when one failed. A job without a new copy for too long is told like a guest's.",
		Guide: Guide{
			Needs: []string{
				"Duplicati 2.1 or newer (it says its version under About), on a machine that is always on.",
				"The password of its web page.",
				"The Rackward host must reach its port, 8200 unless you changed it.",
			},
			Steps: []GuideStep{
				{Text: "Duplicati answers only on its own machine until you allow others: in its Settings, turn on Allow remote access and restart Duplicati. The container image allows it already."},
				{Text: "If you open it by a name, add that name under Allowed hostnames on the same page."},
				{Text: "In Rackward: the address and that password. A new Duplicati made one up itself: set your own under Settings → Change password."},
				{Text: stepTest},
			},
			Check: "Duplicati has one password for everything, so this login could also change jobs. Rackward sends only the login and two reads (the job list and the notices): its HTTP client refuses everything else. The destination's address loses its login before anything is kept, and a job's settings are never kept.",
			Tips: []string{
				"404 at the login: Duplicati older than 2.1.",
				"401: a wrong password. After several, Duplicati makes you wait.",
				"400 or 403 with a name in the address: the name is missing under Allowed hostnames. An IP address always works.",
				"A backup you start by hand counts once it has run. If you no longer want it, Ignore it on the Backups page.",
			},
			Doc: "§14d Backups",
		}},
	"kopia": {Category: "backups",
		Short: "Every folder a Kopia server backs up",
		Adds:  "Each folder with its machine, schedule, last snapshot and files that couldn't be read. Also folders other machines send to the same repository.",
		Guide: Guide{
			Needs: []string{
				"Kopia running as a server with its web page (kopia server start), or its container.",
				"The username and password it was started with.",
				"The Rackward host must reach its port, 51515 unless you changed it.",
			},
			Steps: []GuideStep{
				{Text: "Kopia answers only on its own machine unless it was started with an address for the others:",
					Code: "kopia server start --address=0.0.0.0:51515 --server-username=<name> --server-password=<password> --tls-generate-cert"},
				{Text: "In Rackward: the address with https:// (http:// only if Kopia runs with --insecure), that username and password. Kopia's certificate is its own: Rackward remembers it and accepts no other."},
				{Text: stepTest},
			},
			Check: "Kopia's page has one login for everything. Rackward sends two GET requests, the web page (for the token Kopia wants with each question) and /api/v1/sources, and its HTTP client refuses anything that isn't a read.",
			Tips: []string{
				"401: a wrong username or password. It is the server's own, not the repository's password.",
				"No folders: the server is not connected to a repository, or belongs to another user than the one who makes the snapshots.",
				"A new folder is missing: Kopia's server looks for folders snapshotted elsewhere only every few hours, or when it is restarted.",
				"A run that fails altogether leaves nothing behind in Kopia: you are told when the last good snapshot gets too old.",
			},
			Doc: "§14d Backups",
		}},
	"backrest": {Category: "backups",
		Short: "Every Backrest plan with its last runs",
		Adds:  "Each plan of Backrest (the web page for restic): last good run, failed runs, the next one, size and number of snapshots.",
		Guide: Guide{
			Needs: []string{
				"Backrest's address, port 9898 unless you changed it.",
				"One of its users, if it asks for a login.",
			},
			Steps: []GuideStep{
				{Text: "Backrest answers only on its own machine unless BACKREST_PORT says otherwise. The container image is open already. On Linux, in its service file:", Code: "Environment=\"BACKREST_PORT=0.0.0.0:9898\""},
				{Text: "In Backrest: Settings → Authentication → Add user, one for Rackward, so you can remove it again on its own. If Disable Authentication is on, Backrest asks nobody for a login: turn it off, or skip this step."},
				{Text: "In Rackward: the address and that user. Without a login in Backrest, leave both empty."},
				{Text: stepTest},
			},
			Check: "A Backrest user may do everything. Rackward sends one call, GetSummaryDashboard with an empty body, which only reads; its HTTP client refuses every other.",
			Tips: []string{
				"401: a wrong user or password.",
				"404: Backrest older than 1.6, which has no summary.",
				"The summary doesn't say why a run failed: open the plan in Backrest.",
			},
			Doc: "§14d Backups",
		}},
	"urbackup": {Category: "backups",
		Short: "Every computer an UrBackup server backs up",
		Adds:  "Each computer with its last file backup and, where one was made, its last image. A computer without a new backup for too long is told.",
		Guide: Guide{
			Needs: []string{
				"The UrBackup server's address, port 55414 unless you changed it.",
				"An UrBackup administrator, to add a user.",
			},
			Steps: []GuideStep{
				{Text: "In UrBackup: Settings → Users → Create user. Name it rackward."},
				{Text: "Change its rights: in the one line there, write status instead of all under Domain, and leave Rights at all. Then Change."},
				{Text: "In Rackward: the address, for example http://10.0.0.21:55414, and that user."},
				{Text: stepTest},
			},
			Check: "The user can see the Status page and nothing else: sign in as rackward and look. Rackward sends the login and the status call, and its HTTP client refuses any other.",
			Tips: []string{
				"\"Doesn't know that user\": the name is wrong.",
				"\"May not see the status\": the right for status is missing.",
				"A computer you gave up shows as too old: remove it in UrBackup, or Ignore it on the Backups page.",
			},
			Doc: "§14d Backups",
		}},
	"node_exporter": {Category: "servers",
		Short: "Any Linux machine: disks, temperatures, waiting updates",
		Adds:  "A Linux machine Rackward otherwise sees only from the network: its system, how full its disks are, RAID arrays and ZFS pools, processor and disk temperatures, processor and memory in use, and since when it runs. On Debian and Ubuntu also each disk's SMART verdict, the updates that wait and whether it needs a restart. Works for VMs too: it then joins the VM that is already there.",
		Guide: Guide{
			Needs: []string{
				"A Linux machine you can log in to once, with sudo. One source for each machine.",
				"The Rackward host must reach TCP 9100 on it.",
			},
			Steps: []GuideStep{
				{Text: "Debian, Ubuntu, Proxmox, Raspberry Pi OS and openmediavault: install node_exporter, a small program that shows the machine's figures on a page of its own. The scripts for disk health, waiting updates and restarts come with it:",
					Code: "sudo apt update\nsudo apt install prometheus-node-exporter prometheus-node-exporter-collectors smartmontools nvme-cli"},
				{Text: "Other systems, one of these. They have everything but disk health, waiting updates and restarts:",
					Code: "sudo dnf install node-exporter && sudo systemctl enable --now prometheus-node-exporter   # Fedora\nsudo pacman -S prometheus-node-exporter && sudo systemctl enable --now prometheus-node-exporter   # Arch\nsudo apk add prometheus-node-exporter && sudo rc-update add node-exporter && sudo rc-service node-exporter start   # Alpine"},
				{Text: "Or in Docker. It needs the machine's own network and folders, or it describes its container:",
					Code: "docker run -d --name node-exporter --restart unless-stopped --net host --pid host -v /:/host:ro,rslave prom/node-exporter:latest --path.rootfs=/host"},
				{Text: "Anyone on your network can open the page, and it needs no login. It holds no passwords, but does say what the machine runs. If it has a firewall, let only Rackward in (ufw shown here):",
					Code: "sudo ufw allow from <rackward-ip> to any port 9100 proto tcp"},
				{Text: "Check from the Rackward host that it answers:", Code: "curl -s http://<host-ip>:9100/metrics | grep node_uname_info"},
				{Text: "In Rackward: Address is the machine's address (add :port if it isn't 9100). Username and password stay empty."},
				{Text: stepTest},
			},
			Check: "node_exporter can only show figures: it takes no commands and changes nothing. Rackward sends GET requests only.",
			Tips: []string{
				"Connection refused: it isn't running (systemctl status prometheus-node-exporter), or listens on 127.0.0.1 only (its --web.listen-address in /etc/default/prometheus-node-exporter).",
				"Waiting updates and disks appear a few minutes after installing: their scripts run every 15 minutes.",
				"A disk without a verdict is left out: virtual disks and some USB boxes have none.",
				"Memory in use leaves out what Linux only keeps as a cache, so it is lower than what Proxmox shows for the same VM.",
				"On a Proxmox host or NAS that has its own source, that source's disks, pools and updates count, and this adds what it doesn't say.",
				"In an LXC container only the container's own figures are used: temperatures, disks and arrays there are its host's.",
			},
			Doc: "§7a Linux hosts (node_exporter)",
		}},
	"portainer": {Category: "servers",
		Short: "The containers of every environment it manages",
		Adds:  "Every Docker environment a Portainer server manages (local, agents, edge agents that are up): each host's containers, images, published ports, networks and health checks.",
		Guide: Guide{
			Needs: []string{
				"Portainer 2.x (Community or Business Edition) and a login to it.",
				"The Rackward host must reach TCP 9443 (or your port).",
			},
			Steps: []GuideStep{
				{Text: "Business Edition: Administration → User-related → Users → Add user: rackward. Give it the Read-only user role on every environment (Environments → each one → Manage access, or a team)."},
				{Text: "Community Edition has no read-only role. Use an administrator's token: other users may not see the containers made outside Portainer."},
				{Text: "Logged in as that user: click the user menu → My account → Access tokens → Add access token, with your password and the description rackward. Copy the token: it's shown only once."},
				{Text: "In Rackward: the address is https://<portainer-ip>:9443 and the token. Rackward remembers Portainer's self-signed certificate and accepts no other."},
				{Text: stepTest},
			},
			Check: "Rackward sends GET requests only (every change in Portainer is a POST, PUT or DELETE, refused inside Rackward before it's sent). With Business Edition, the Read-only user role enforces it on Portainer's side too.",
			Tips: []string{
				"\"check the access token\": the token was removed or mistyped.",
				"\"This login may see none of them\", or no environments: the token belongs to a standard user. Those see only what they made themselves: use an administrator's token.",
				"\"environment …: down in Portainer\": Portainer can't reach that environment; its containers keep their last state until it's back.",
				"A deleted container stays as gone: the token can't see all containers of that host. Press I removed it on its page, or use a token that sees them all.",
				"Kubernetes environments are skipped (not Docker).",
				"A container is missing on Services: the list at the bottom of that page says why.",
				"Don't add the same host as a Docker host too: it would be read twice (it still shows once).",
			},
			Doc: "§8a Portainer",
		}},
	"komodo": {Category: "servers",
		Short: "The containers of every server it looks after",
		Adds:  "Every server in a Komodo Core that is up: its containers with their images, published ports and health checks.",
		Guide: Guide{
			Needs: []string{
				"Komodo 1.19 or newer, and an admin login to it.",
				"The Rackward host must reach Komodo's web page, port 9120 unless you changed it.",
			},
			Steps: []GuideStep{
				{Text: "In Komodo: Settings, choose Users in the list at the top, then New Service User: rackward. It isn't an admin and can't sign in to the web page."},
				{Text: "Open that user. Under Base Permissions on Resource Types switch on Show All, and set Server to Read, nothing else. None of the extra permissions (Logs, Inspect, Terminal…) are needed."},
				{Text: "On the same page: API Keys → New API Key. Set Expiry to Never (it says 90 days, and then Rackward stops reading). Copy the key and the secret: the secret is shown only once."},
				{Text: "In Rackward: Komodo's address, the key and the secret."},
				{Text: stepTest},
			},
			Check: "Read lets the user look and nothing more. On top of that, Rackward can only send the calls it needs (the lists of servers, containers and images, the system's name and Komodo's version): its HTTP client refuses everything else.",
			Tips: []string{
				"\"check the API key and secret\": one of them is wrong or has run out, or the user is switched off.",
				"\"no servers\": the user has no Read on Server yet.",
				"A server shows up twice, once from here and once from Proxmox or another source: Rackward found neither its address nor its host name there. In Komodo, open the server and enter its IP address as External Address.",
				"A container on the host's network has no check: Komodo shows its ports only with the Inspect permission, which would also show every container's passwords. Use Check a port… at the bottom of Services.",
				"Swarm services aren't read, only the containers they run on your servers.",
				"Don't add the same host as a Docker host too: it would be read twice (it still shows once).",
			},
			Doc: "§8c Komodo, Arcane, Dockhand",
		}},
	"arcane": {Category: "servers",
		Short: "The containers of every environment it looks after",
		Adds:  "Every environment in Arcane that is online: its containers with their images, published ports, own addresses and health checks.",
		Guide: Guide{
			Needs: []string{
				"Arcane 1.20 or newer, and an admin login to it.",
				"The Rackward host must reach Arcane's web page, port 3552 unless you changed it.",
			},
			Steps: []GuideStep{
				{Text: "In Arcane 3: System → API Keys → Create API Key, name rackward. Tick only these permissions, for all environments: environments:list, containers:list, images:list, images:read, networks:list and system:read."},
				{Text: "An older Arcane has no permissions for keys: its key can do what the user who made it can."},
				{Text: "Leave Expires empty, or Rackward stops reading that day. Copy the key: it is shown only once."},
				{Text: "In Rackward: Arcane's address and the key."},
				{Text: stepTest},
			},
			Check: "Rackward sends GET requests only: every change in Arcane is a POST, PUT, PATCH or DELETE, refused inside Rackward before it's sent. With the permissions above the key couldn't change anything either.",
			Tips: []string{
				"\"check the API key\": the key is wrong or has run out, or lacks environments:list.",
				"\"not allowed (Images: read)\": without it, containers on the host's network have no port to check.",
				"\"environment …: offline in Arcane\": Arcane can't reach that environment. Its containers keep their last state until it's back.",
				"Don't add the same host as a Docker host too: it would be read twice (it still shows once).",
			},
			Doc: "§8c Komodo, Arcane, Dockhand",
		}},
	"dockhand": {Category: "servers",
		Short: "The containers of every environment it looks after",
		Adds:  "Every environment in Dockhand it can reach: its containers with their images, published ports, own addresses and health checks.",
		Guide: Guide{
			Needs: []string{
				"A Dockhand that has API tokens (any recent one), and a login to it if you switched logins on.",
				"The Rackward host must reach Dockhand's web page, port 3000 unless you changed it.",
			},
			Steps: []GuideStep{
				{Text: "In Dockhand open your profile (your name at the bottom left) → API tokens → Generate token, name rackward, with your password and No expiration. Copy it: it is shown only once."},
				{Text: "With the paid edition, make it for a user of its own with the Viewer role."},
				{Text: "In Rackward: Dockhand's address and the token. Leave the token empty if your Dockhand has no login (Settings → Authentication is off, as it is at first)."},
				{Text: stepTest},
			},
			Check: "In the free edition a token can do everything its user can. Rackward sends GET requests only: every change in Dockhand is a POST, PUT or DELETE, refused inside Rackward before it's sent.",
			Tips: []string{
				"\"check the API token\": the token is wrong or has run out.",
				"\"Dockhand can't reach its Docker\": that environment is down in Dockhand too. Its containers keep their last state until it's back.",
				"A container is missing: Dockhand leaves out those with the label dockhand.hidden=true.",
				"A container on the host's network has no check: Dockhand doesn't say its ports. Use Check a port… at the bottom of Services.",
				"The machine Dockhand runs on is found by Dockhand's own address. If Dockhand is reached through a proxy, set DOCKHAND_HOST_IP in its container to that machine's address.",
				"Don't add the same host as a Docker host too: it would be read twice (it still shows once).",
			},
			Doc: "§8c Komodo, Arcane, Dockhand",
		}},
	"unraid": {Category: "storage",
		Short: "Array, disks, shares, containers and VMs",
		Adds:  "Your Unraid server, its Docker containers and VMs, the array, disks, cache pools, shares (the Media page finds your media on them; Unraid gives sizes for the array and pools only) and parity checks.",
		Guide: Guide{
			Needs: []string{
				"Unraid 7.2 or newer (the API is built in). On 6.12–7.1, install the Unraid Connect plugin first.",
				"The Rackward host must reach the web UI (TCP 443 or 80).",
			},
			Steps: []GuideStep{
				{Text: "Settings → Management Access → API Keys → Create: name rackward, role Viewer, no extra permissions."},
				{Text: "Copy the key."},
				{Text: "In Rackward: the address is https://<unraid-ip> (or http:// on your LAN), paste the key. Rackward remembers the self-signed certificate and accepts no other."},
				{Text: stepTest},
			},
			Check: "The Viewer role is read-only. Rackward checks the key's role once and writes a warning to its log if it's anything else.",
			Tips: []string{
				"\"check the API key, and that it has the Viewer role\": the key is wrong or has no role.",
				"\"HTTP 302\": Unraid redirects to its HTTPS or myunraid.net name. Use the address your browser ends up on.",
				"Containers or VMs missing: the Docker or VM service is off on Unraid.",
			},
			Doc: "§6a Unraid",
		}},
	"synology": {Category: "storage",
		Short: "Volumes, disks, shares, packages, containers",
		Adds:  "Your Synology NAS: NICs, installed packages, Container Manager containers, VMs, disks, storage pools, volumes and shared folders (with their sizes, for the Media page's storage) and Hyper Backup tasks.",
		Guide: Guide{
			Needs: []string{
				"DSM 7 and an admin login.",
				"The Rackward host must reach TCP 5001 (HTTPS) or 5000, and the DSM firewall must allow it.",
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
				"\"wrong username or password (DSM error 400)\": check both. If DSM asks the new user to change the password, sign in once as that user.",
				"DSM error 403, 404 or 406: 2-step verification applies to the user. Exempt it.",
				"DSM error 407: DSM blocked the Rackward host after failed sign-ins. Control Panel → Security → Protection → remove it from the block list.",
				"DSM error 402: the user may not sign in. Under its Application permissions, allow DSM.",
				"Without the administrators group Rackward still reads the system, NICs and packages, and lists the rest as \"not read\".",
			},
			Doc: "§6b Synology",
		}},
	"qnap": {Category: "storage",
		Short: "Volumes, pools, disks, shares, updates",
		Adds:  "Your QNAP NAS: its ports, processor and memory use, storage pools, volumes and shared folders (with their sizes, for the Media page's storage), every drive (SMART verdict, temperature) and the firmware update it offers. Apps, containers, VMs and backup jobs aren't read yet.",
		Guide: Guide{
			Needs: []string{
				"QTS or QuTS hero, and an admin login to make the user.",
				"The Rackward host must reach the NAS's web page (TCP 443, or 8080 without HTTPS).",
			},
			Steps: []GuideStep{
				{Text: "Control Panel → Users → Create: name rackward, a long random password, no shared folder access."},
				{Text: "Control Panel → Privilege → Delegated Administration: give it the System Monitoring role."},
				{Text: "Leave 2-step verification off for this user: Rackward can't answer a code."},
				{Text: "Sign in to the NAS once as rackward, to get the first-login questions out of the way."},
				{Text: "In Rackward: the address is https://<nas-ip>, the username and password."},
				{Text: stepTest},
			},
			Check: "Rackward sends a login, a fixed list of reads and a logout; anything else is refused inside Rackward before it's sent.",
			Tips: []string{
				"\"wrong username or password\": check both, and don't retry often: QNAP blocks an address after a few failed logins (Security → IP Access Protection).",
				"Parts listed as \"not read\": the role doesn't cover them on your version. An administrator reads everything.",
				"A self-signed certificate: Rackward remembers it once you've typed the address, and accepts no other.",
			},
			Doc: "§6d QNAP",
		}},
	"unifi_drive": {Category: "storage",
		Short: "Pools, disks, shared drives, updates",
		Adds:  "Your UniFi NAS: its ports, storage pools and RAID state, every disk and SSD cache (health, temperature), its shared drives with their sizes for the Media page's storage, and UniFi OS and UniFi Drive updates.",
		Guide: Guide{
			Needs: []string{
				"A UniFi NAS (UNAS) set up with UniFi Drive, and an admin login to it.",
				"The Rackward host must reach the NAS on TCP 443.",
			},
			Steps: []GuideStep{
				{Text: "Open the NAS's own page, https://<nas-ip>, not your gateway's. The NAS has its own accounts: one made on the gateway doesn't work here."},
				{Text: "Admins & Users → Create New → Admin. Tick \"Restrict to local access only\", set the username (e.g. rackward) and a long random password."},
				{Text: "Untick the predefined role and give it View Only for Drive, nothing else. If Test then says the shared drives can't be read, this version needs a higher role for them."},
				{Text: "Leave MFA off for this account: Rackward can't answer a one-time code."},
				{Text: "In Rackward: the address is https://<nas-ip>, the username and password. Rackward remembers the NAS's self-signed certificate and accepts no other."},
				{Text: stepTest},
			},
			Check: "Rackward sends GET requests only, plus the sign-in and sign-out. Anything else is refused inside Rackward before it's sent, whatever the account's role.",
			Tips: []string{
				"\"login refused\": the account is on the gateway instead of the NAS, it's a ui.com account, or MFA is on.",
				"\"the console answered with its web page\": this is the gateway's address, or the NAS is still starting after an update.",
				"\"HTTP 429\": the NAS limits sign-ins after failed ones. Wait a few minutes, then Test again.",
				"Movies, TV and downloads each get a size when they are separate shared drives. Folders inside one shared drive have none.",
				"UniFi publishes no API for its NAS, so an update can change what it answers. If something goes missing after one, please report it.",
			},
			Doc: "§6c UniFi NAS",
		}},
	"caddy": {Category: "proxies",
		Short: "Every site it serves and its certificate",
		Adds:  "Every name Caddy passes on to an app, where it sends it, and each name's certificate (expiry alerts).",
		Guide: Guide{
			Needs: []string{
				"Access to your Caddyfile. Caddy's admin API has no login and can rewrite your config, so it's never opened directly.",
				"The Rackward host must reach the window's port (2020 below).",
			},
			Steps: []GuideStep{
				{Text: "Make a password hash for Rackward:", Code: "caddy hash-password --plaintext 'a-password'"},
				{Text: "Add a read-only window to your Caddyfile: a site on another port that passes only GET /config/apps/http to the admin API, behind that password:",
					Code: ":2020 {\n\tbasic_auth {\n\t\trackward <the hash>\n\t}\n\t@read {\n\t\tmethod GET\n\t\tpath /config/apps/http\n\t}\n\thandle @read {\n\t\treverse_proxy localhost:2019 {\n\t\t\theader_up Host localhost:2019\n\t\t}\n\t}\n\trespond 403\n}"},
				{Text: "Reload Caddy:", Code: "systemctl reload caddy"},
				{Text: "Optional, from the Rackward host: it should print your sites as JSON (curl asks for the password).", Code: "curl -s -u rackward http://<caddy-ip>:2020/config/apps/http"},
				{Text: "In Rackward: the address is http://<caddy-ip>:2020, user rackward and the password (not the hash). HTTPS port is the one your sites are served on."},
				{Text: stepTest},
			},
			Check: "The window answers only GET /config/apps/http; anything else gets 403.",
			Tips: []string{
				"Made the window before v1.28.0? Change its path line from /config /config/* to /config/apps/http: the whole config holds your DNS provider's API key if Caddy uses a DNS challenge.",
				"\"unrecognized directive: basic_auth\": Caddy older than 2.8 (Debian's own package) calls it basicauth.",
				"A name is missing: sites that only serve files or redirect aren't listed, because no app stands behind them.",
				"401: the password doesn't match the hash. 502: the admin API is off (admin off) or listens somewhere else.",
			},
			Doc: "§11b Reverse proxies (Caddy)",
		}},
	"npm": {Category: "proxies",
		Short: "Every proxy host and its certificate",
		Adds:  "Every proxy host in Nginx Proxy Manager, where it sends it, and each name's certificate (expiry alerts).",
		Guide: Guide{
			Needs: []string{
				"An admin login to Nginx Proxy Manager or NPMplus (its admin page, usually port 81).",
				"The Rackward host must reach its admin port (TCP 81).",
			},
			Steps: []GuideStep{
				{Text: "Users → Add User: e.g. rackward@example.com, not an administrator. Set a password for it."},
				{Text: "Its Permissions: Item Visibility All Items, Proxy Hosts View Only, Certificates View Only, everything else Hidden."},
				{Text: "In Rackward: the address is http://<npm-ip>:81 (NPMplus: https://<npm-ip>:81), the user's email and password. HTTPS port is the one your sites are served on."},
				{Text: stepTest},
			},
			Check: "With View Only permissions the user can't change any host or certificate.",
			Tips: []string{
				"\"npm login\" with HTTP 400 or 401: wrong email or password. Sign in once in the browser as that user to check them.",
				"HTTP 403, or no hosts: the user's permissions. Item Visibility must be All Items.",
				"NPMplus with a certificate error: its admin page uses a certificate of its own. Press Check the certificate, then remember it.",
				"\"two-step sign-in\": turn it off for this user, or make one without it. Rackward can't enter a code.",
			},
			Doc: "§11b Reverse proxies (Nginx Proxy Manager)",
		}},
	"traefik": {Category: "proxies",
		Short: "Every router it serves and its certificate",
		Adds:  "Every router Traefik serves, where it sends it, and each name's certificate (expiry alerts).",
		Guide: Guide{
			Needs: []string{
				"Traefik's API turned on (it's read-only by design).",
				"The Rackward host must reach the API port (8080 below).",
			},
			Steps: []GuideStep{
				{Text: "Turn on the API. Simplest, on a trusted network only: add this to Traefik's static configuration and restart it. To put it behind basic auth instead, use api: {} with a router to api@internal.", Code: "api:\n  insecure: true"},
				{Text: "Optional, from the Rackward host: check it answers.", Code: "curl -s http://<traefik-ip>:8080/api/http/routers"},
				{Text: "In Rackward: the API address, plus the basic auth user and password if you set one. HTTPS port is the one your sites are served on."},
				{Text: stepTest},
			},
			Check: "Traefik's API has no write calls.",
			Tips: []string{
				"\"HTTP 404\": the API isn't enabled on that address or port.",
				"\"no router with a Host rule\": only routers with a Host(`name`) rule and a server are listed.",
			},
			Doc: "§11b Reverse proxies (Traefik)",
		}},
	"cloudflare": {Category: "proxies",
		Short: "Public names and the service behind each",
		Adds:  "The public hostnames of your Cloudflare Tunnels and the service each one sends to.",
		Guide: Guide{
			Needs: []string{
				"A Cloudflare account with tunnels managed in the dashboard.",
				"The Rackward host needs outbound HTTPS to api.cloudflare.com.",
			},
			Steps: []GuideStep{
				{Text: "Cloudflare dashboard → My Profile → API Tokens → Create Token → Custom token."},
				{Text: "Permissions: Account › Cloudflare Tunnel › Read. Account Resources: your account. Nothing else."},
				{Text: "Copy the token, and your Account ID (account home page, right column)."},
				{Text: "In Rackward: paste the token and the Account ID (needed: a read-only token can't look it up)."},
				{Text: stepTest},
			},
			Check: "The token can only read tunnels.",
			Tips: []string{
				"\"set account_id\": fill in the Account ID.",
				"\"Authentication error\" or \"Invalid access token\": the token is mistyped or expired, lacks Cloudflare Tunnel Read, or the Account ID is another account's.",
				"A tunnel run from a local config.yml (not managed in the dashboard) is listed with a note: its hostnames aren't in the API.",
			},
			Doc: "§11b Reverse proxies (Cloudflare Tunnel)",
		}},
	"headscale": {Category: "network",
		Short: "Your private network's machines, open routes, keys",
		Adds:  "Every machine in your Headscale network: whether it is connected, its addresses there, and which of your devices it is. What each one opens to the others (your home network, the internet) is on Exposure, with a message when something new is opened. And a warning two weeks before a machine's key runs out and it loses its connection.",
		Guide: Guide{
			Needs: []string{
				"Your own Headscale server, version 0.26 or newer. The Tailscale service itself isn't read by this.",
				"A shell on that server, to make an API key.",
				"The Rackward host must reach the address your machines sign in at.",
			},
			Steps: []GuideStep{
				{Text: "On the Headscale server, make an API key (in Docker, put docker exec headscale in front):",
					Code: "headscale apikeys create --expiration 365d"},
				{Text: "Copy the key: it is shown only once."},
				{Text: "In Rackward: the address is the server_url from Headscale's config.yaml. Paste the key."},
				{Text: stepTest},
			},
			Check: "Headscale has no read-only keys: this one could change everything, so keep it to Rackward. Rackward sends three GET requests per read, and its HTTP client refuses everything else. The key is stored encrypted.",
			Tips: []string{
				"\"refused the API key\": it is wrong or has run out. headscale apikeys list shows when each one ends. Rackward warns two weeks before its own does.",
				"\"doesn't answer as a Headscale server\": the address is a web page for Headscale (Headplane, headscale-ui) or its proxy's. Use the server_url.",
				"A machine isn't linked to its device: they are matched by the address there, or by host name when exactly one device has that name. Give the device the same name in Rackward, and it is matched at the next scan.",
				"\"routes\" under Not read: Headscale is older than 0.26.",
				"A machine whose key ran out more than 30 days ago isn't told any more. headscale nodes delete --identifier <ID> removes it.",
			},
			Doc: "§11c Headscale",
		}},
	"netbird": {Category: "network",
		Short: "Your private network's machines, open routes, sign-ins",
		Adds:  "Every machine in your NetBird network: whether it is connected, its addresses there, and which of your devices it is. The networks, hosts and exit nodes open through one of them are on Exposure, with a message when a new one is opened. And a warning two weeks before a machine's sign-in runs out, where sign-ins last a month or longer.",
		Guide: Guide{
			Needs: []string{
				"A NetBird account: the hosted service (netbird.io) or your own server.",
				"An owner or admin login there, to make a service user.",
				"The Rackward host must reach that address.",
			},
			Steps: []GuideStep{
				{Text: "In NetBird: Team → Service Users → Create Service User. Name it rackward, with the role Auditor, or User where Auditor isn't offered: a service user with either can look at everything and change nothing. Not Admin."},
				{Text: "Open that user → Create Access Token. Choose how long it lasts (365 days at most) and copy the token: it is shown only once."},
				{Text: "In Rackward: the address is https://api.netbird.io for the hosted service, or the address of your own server's dashboard. Paste the token."},
				{Text: stepTest},
			},
			Check: "A service user with the role Auditor or User can't change anything: NetBird answers \"permission denied\". Rackward sends only GET requests as well. The token is stored encrypted.",
			Tips: []string{
				"\"refused the token\": it is wrong or has expired. Rackward warns two weeks before it ends, when the service user has only this one token.",
				"Another error at /api/peers: the address is a web page. For the hosted service it is https://api.netbird.io, not app.netbird.io.",
				"A machine isn't linked to its device: they are matched by serial number or MAC, then by the address there, then by host name when exactly one device has that name. A NetBird client in a container reports the container's MAC, so give the device the same name.",
				"No warning about a sign-in: machines added with a setup key never have to sign in again, and where everyone signs in more often than every 30 days (NetBird's default is every day) Rackward doesn't warn.",
			},
			Doc: "§11d NetBird",
		}},
	"pangolin": {Category: "proxies",
		Short: "Public names, where they lead, and who must sign in",
		Adds:  "The public names and ports of your Pangolin, the target behind each, and what a visitor must get past first. Exposure uses it: a name without a sign-in in front stands out.",
		Guide: Guide{
			Needs: []string{
				"Your own Pangolin server with its integration API switched on, or Pangolin Cloud.",
				"The Rackward host must reach that API: api.<your domain>, or port 3003 of the server.",
			},
			Steps: []GuideStep{
				{Text: "On your own server, switch the integration API on in config/config.yml and restart Pangolin:",
					Code: "flags:\n  enable_integration_api: true"},
				{Text: "Give it an address: Pangolin's documentation (Self-host → Integration API) has the few lines for Traefik that serve it at https://api.<your domain>. Over a VPN to the server, http://<server>:3003 works too, once docker-compose.yml publishes that port for the pangolin container (ports: 3003:3003). Never open 3003 to the internet."},
				{Text: "In Pangolin: your organization → Management (in the menu, under Organization) → API Keys → Generate API Key, name rackward. Tick only List Resources."},
				{Text: "Copy the key: it is shown only once."},
				{Text: "In Rackward: the API's address, the key and your organization's ID. The ID is in the dashboard's address, right after the domain."},
				{Text: stepTest},
			},
			Check: "The key can only list. Rackward sends one GET request per read, and its HTTP client refuses everything else.",
			Tips: []string{
				"\"this isn't the integration API\": the address is the dashboard's. Use the API's own.",
				"\"check the address and the organization ID\": the ID is the short name in the dashboard's address, not the organization's title.",
				"\"needs the List Resources permission\": tick it on the key. Or the organization ID is wrong, or the key belongs to another organization.",
				"A rule in Pangolin that lets some paths or countries through without signing in isn't in the list: such a name still shows as asking for a login.",
				"Private resources, which only Pangolin's own clients reach, aren't public and aren't listed.",
			},
			Doc: "§11b Reverse proxies (Pangolin)",
		}},
	"kubernetes": {Category: "servers",
		Short: "Nodes, apps, the names they answer at, updates",
		Adds:  "The nodes of a Kubernetes or K3s cluster, its apps with their state and image updates, an uptime check and a Home card for each name and port they answer at, their certificates, and the Cluster page: what uses what.",
		Guide: Guide{
			Needs: []string{
				"kubectl with admin rights on the cluster, once.",
				"The Rackward host reaches the Kubernetes API (usually port 6443 of a control plane node).",
				"To check your apps by name, the Rackward host resolves those names like your own computer does, and reaches port 443 of the cluster.",
			},
			Steps: []GuideStep{
				{Text: "Create an account that can only read, and only these lists. It can't read Secrets:",
					Code: "kubectl create namespace rackward\n" +
						"kubectl create serviceaccount rackward -n rackward\n" +
						"kubectl apply -f - <<'EOF'\n" + kubernetesRole + "EOF\n" +
						"kubectl create clusterrolebinding rackward-read --clusterrole=rackward-read --serviceaccount=rackward:rackward"},
				{Text: "Create its token, one that doesn't run out:",
					Code: "kubectl apply -f - <<'EOF'\napiVersion: v1\nkind: Secret\nmetadata:\n  name: rackward-token\n  namespace: rackward\n  annotations:\n    kubernetes.io/service-account.name: rackward\ntype: kubernetes.io/service-account-token\nEOF"},
				{Text: "Show the token and copy it:",
					Code: "kubectl get secret rackward-token -n rackward -o jsonpath='{.data.token}' | base64 -d; echo"},
				{Text: "In Rackward: enter https://<control plane node>:6443 and the token. A cluster signs its own certificate: Rackward remembers that node's and accepts no other. K3s and most clusters replace it about once a year; to avoid remembering it again, or when several nodes answer on one address, give the cluster's CA as ca_file in config.yaml instead."},
				{Text: stepTest},
			},
			Check: "kubectl auth can-i --list --as=system:serviceaccount:rackward:rackward shows only get and list on what is above. Rackward sends GET requests only. Of environment variables it keeps just the names of services in the cluster, so a password in one never gets further than the reader.",
			Tips: []string{
				"\"HTTP 401\": the token is wrong, or it was made with kubectl create token and has run out.",
				"\"HTTP 403\": the account can't list that. Nodes and pods are needed; without the others something is missing on the page, and the source says what.",
				"Gateway API or Knative names missing? A role made with an earlier version can't read them. Run the kubectl apply command of the first step again: it updates the role, and the token stays the same. A warning about a missing annotation is normal the first time.",
				"To take it away: kubectl delete clusterrolebinding,clusterrole rackward-read; kubectl delete namespace rackward",
			},
			Doc: "§8b Kubernetes / K3s",
		}},
}
