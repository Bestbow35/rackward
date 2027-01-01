package alert

import (
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// Device classes a topic can be limited to.
const (
	classNetwork = "network" // routers, switches, access points
	classServer  = "server"  // servers and NASes
	classGuest   = "guest"   // VMs and containers
	classOther   = "other"   // everything else
)

// Topic levels.
const (
	LevelEssential   = "essential"   // something is down, or data or safety is at risk
	LevelRecommended = "recommended" // worth a message for most people
	LevelOptional    = "optional"    // news, or often
)

// Topic is one thing to be told about, as chosen on the Alerts page (decision
// 0122): which events it covers and how it is said in plain words.
type Topic struct {
	ID       string
	Category string
	Label    string
	Help     string
	Level    string
	Kinds    []model.EventKind
	Health   []model.HealthKind // only these health items (empty = any event of Kinds)
	Class    []string           // only devices of these classes (empty = any)
	EarlyOf  string             // the topic this is the early warning of
	Needs    string             // what has to report for it to ever happen: "a UPS"
	Often    bool               // happens many times a day in a normal lab
	Own      bool               // not an event: Rackward's own release notice (decision 0047)
}

// Category groups topics.
type Category struct {
	ID    string
	Label string
	Help  string
}

// TopicRelease is Rackward's own release notice: its switch lives with the
// release check (feeds.Settings), not in the choices.
const TopicRelease = "rackward_release"

// Categories lists the groups in the order they're shown.
var Categories = []Category{
	{"services", "Apps and services", "What people use: pages, apps, remote access"},
	{"guests", "VMs and containers", "What runs on your servers"},
	{"devices", "Devices", "Routers, switches, servers and everything else on the network"},
	{"network", "Internet and network", "Your connection, cables, ports and addresses"},
	{"storage", "Disks and storage", "Failing disks, broken pools, full storage"},
	{"backups", "Backups", "Backup jobs and what has no copy"},
	{"power", "Power and hardware", "UPSes, fans, temperatures and power supplies"},
	{"security", "Security", "Logins, open doors and known holes"},
	{"media", "Media", "Requests, downloads and your media apps"},
	{"upkeep", "Updates and upkeep", "New versions, changes, and Rackward itself"},
}

var (
	kindsDown     = []model.EventKind{model.EventDeviceDown, model.EventDeviceGone}
	kindsDegraded = []model.EventKind{model.EventHealthDegraded}
	kindsWarning  = []model.EventKind{model.EventHealthWarning}
	healthSpace   = []model.HealthKind{model.HealthStorage, model.HealthFilesystem}
	healthUPS     = []model.HealthKind{model.HealthUPS, model.HealthBattery}
	healthGear    = []model.HealthKind{model.HealthSensor, model.HealthPSU}
)

func kinds(ks ...model.EventKind) []model.EventKind   { return ks }
func items(hs ...model.HealthKind) []model.HealthKind { return hs }

// Topics is everything Rackward can tell you about. TestEveryKindIsATopic
// keeps it complete: a new event or health kind needs a place here.
var Topics = []Topic{
	{ID: "service", Category: "services", Level: LevelEssential, Label: "An app or website stops answering",
		Help: "Anything on the Services page: Plex, Home Assistant, SSH… Noticed in under 2 minutes.", Kinds: kinds(model.EventServiceDown)},
	{ID: "app_unhealthy", Category: "services", Level: LevelEssential, Label: "A container or NAS app is not healthy",
		Help: "It runs, but its own health check fails or one of its parts crashed.", Kinds: kinds(model.EventHealthDegraded, model.EventHealthWarning),
		Health: items(model.HealthContainer), Needs: "a Docker, Kubernetes or TrueNAS source"},
	{ID: "cert", Category: "services", Level: LevelEssential, Label: "A certificate has expired or is about to",
		Help: "Browsers will refuse the site.", Kinds: kindsDegraded, Health: items(model.HealthCert), Needs: "a reverse proxy or Kubernetes source"},
	{ID: "cert.early", Category: "services", Level: LevelRecommended, EarlyOf: "cert", Label: "Also early: two weeks before, or when the name is wrong",
		Help: "Usually means that automatic renewal stopped working.", Kinds: kindsWarning, Health: items(model.HealthCert), Needs: "a reverse proxy or Kubernetes source"},

	{ID: "guest_stopped", Category: "guests", Level: LevelEssential, Label: "A VM or container stops",
		Help: "If its whole server went down, you get one message about the server instead.", Kinds: kinds(model.EventGuestStopped), Needs: "a server source"},
	{ID: "guest_gone", Category: "guests", Level: LevelRecommended, Label: "A VM or container disappears",
		Help: "It was deleted, or its server no longer lists it.", Kinds: kindsDown, Class: []string{classGuest}, Needs: "a server source"},
	{ID: "guest_new", Category: "guests", Level: LevelOptional, Label: "A new VM or container appears",
		Kinds: kinds(model.EventDeviceNew), Class: []string{classGuest}, Needs: "a server source"},

	{ID: "net_down", Category: "devices", Level: LevelEssential, Label: "A router, switch or Wi-Fi access point goes offline",
		Kinds: kindsDown, Class: []string{classNetwork}},
	{ID: "server_down", Category: "devices", Level: LevelEssential, Label: "A server or NAS goes offline",
		Help: "One message, not one for every VM and app on it.", Kinds: kindsDown, Class: []string{classServer}},
	{ID: "other_down", Category: "devices", Level: LevelRecommended, Label: "Another device goes offline",
		Help: "Computers, printers, cameras… Phones and laptops that come and go don't count.", Kinds: kindsDown, Class: []string{classOther}},
	{ID: "device_new", Category: "devices", Level: LevelOptional, Label: "A new device joins your network",
		Help: "On a cable or on Wi-Fi. Handy to notice something you didn't connect. Visitors' phones count too.", Kinds: kinds(model.EventDeviceNew),
		Class: []string{classNetwork, classServer, classOther}},
	{ID: "wifi_roamed", Category: "devices", Level: LevelOptional, Label: "A device moves to another Wi-Fi access point",
		Help: "Phones do this all day long.", Kinds: kinds(model.EventWiFiRoamed), Often: true, Needs: "a Wi-Fi source"},

	{ID: "wan", Category: "network", Level: LevelEssential, Label: "Your internet connection goes down",
		Help: "A message that can't leave without internet is sent as soon as the connection is back.", Kinds: kindsDegraded,
		Health: items(model.HealthGateway), Needs: "a router source that reports its connection"},
	{ID: "wan.early", Category: "network", Level: LevelOptional, EarlyOf: "wan", Label: "Also when it is slow or loses packets",
		Kinds: kindsWarning, Health: items(model.HealthGateway), Needs: "a router source that reports its connection"},
	{ID: "vpn", Category: "network", Level: LevelEssential, Label: "A VPN tunnel goes down", Kinds: kindsDegraded,
		Health: items(model.HealthVPN), Needs: "a router source with a VPN"},
	{ID: "vpn.early", Category: "network", Level: LevelOptional, EarlyOf: "vpn", Label: "Also when it is up but struggling",
		Kinds: kindsWarning, Health: items(model.HealthVPN), Needs: "a router source with a VPN"},
	{ID: "vpn_key", Category: "network", Level: LevelEssential, Label: "A key of your private network has run out or is about to",
		Help: "Headscale, NetBird. The machine loses its connection until someone signs in on it again.", Kinds: kindsDegraded,
		Health: items(model.HealthVPNKey), Needs: "a Headscale or NetBird source"},
	{ID: "vpn_key.early", Category: "network", Level: LevelRecommended, EarlyOf: "vpn_key", Label: "Also early: two weeks before",
		Kinds: kindsWarning, Health: items(model.HealthVPNKey), Needs: "a Headscale or NetBird source"},
	{ID: "dns", Category: "network", Level: LevelEssential, Label: "Your DNS or DHCP server stops working",
		Help: "Pi-hole, AdGuard Home, Technitium, TelltaleDNS, Kea. Without it, nothing seems to load.", Kinds: kindsDegraded,
		Health: items(model.HealthDNS), Needs: "a DNS source"},
	{ID: "dns.early", Category: "network", Level: LevelRecommended, EarlyOf: "dns", Label: "Also when ad blocking is switched off",
		Kinds: kindsWarning, Health: items(model.HealthDNS), Needs: "a DNS source"},
	{ID: "printer", Category: "devices", Level: LevelRecommended, Label: "A printer needs attention",
		Help: "Low toner or ink, a paper jam, a stopped queue, or a printer that is offline.",
		// Warning first: a printer's problems are warnings, so an old rule about problems alone doesn't switch this on.
		Kinds:  kinds(model.EventHealthWarning, model.EventHealthDegraded),
		Health: items(model.HealthPrinter), Needs: "a CUPS source"},
	{ID: "link_down", Category: "network", Level: LevelEssential, Label: "A cable or link on the map goes down",
		Help: "An uplink, a server's cable, one half of a bond.", Kinds: kinds(model.EventLinkDown)},
	{ID: "port_flapping", Category: "network", Level: LevelRecommended, Label: "A port keeps going up and down",
		Help: "6 changes within 30 minutes: nearly always a bad cable or plug.", Kinds: kinds(model.EventPortFlapping)},
	{ID: "ip_conflict", Category: "network", Level: LevelEssential, Label: "Two devices use the same IP address",
		Help: "And once more when it is solved.", Kinds: kinds(model.EventIPConflict, model.EventIPConflictCleared)},
	{ID: "port_speed", Category: "network", Level: LevelOptional, Label: "A port changes speed",
		Help: "Shows a cable that fell back from 1 Gbit to 100 Mbit. Sleeping computers do it too.", Kinds: kinds(model.EventPortSpeed), Often: true},
	{ID: "port_change", Category: "network", Level: LevelOptional, Label: "Any switch port goes up or down",
		Help: "Every computer that is switched on or off.", Kinds: kinds(model.EventPortDown, model.EventPortUp), Often: true},
	{ID: "link_moved", Category: "network", Level: LevelOptional, Label: "A device moves to another port", Kinds: kinds(model.EventLinkMoved)},
	{ID: "ip_changed", Category: "network", Level: LevelOptional, Label: "A device gets another IP address", Kinds: kinds(model.EventIPChanged)},

	{ID: "disk", Category: "storage", Level: LevelEssential, Label: "A disk is failing", Kinds: kindsDegraded, Health: items(model.HealthDisk),
		Needs: "a server or NAS source"},
	{ID: "disk.early", Category: "storage", Level: LevelRecommended, EarlyOf: "disk", Label: "Also early: worn out, too hot, or first errors",
		Kinds: kindsWarning, Health: items(model.HealthDisk), Needs: "a server or NAS source"},
	{ID: "pool", Category: "storage", Level: LevelEssential, Label: "A pool or RAID is degraded",
		Help: "One more broken disk can mean lost data.", Kinds: kindsDegraded, Health: items(model.HealthPool), Needs: "a server or NAS source"},
	{ID: "pool.early", Category: "storage", Level: LevelRecommended, EarlyOf: "pool", Label: "Also early: filling up, or not checked for a long time",
		Kinds: kindsWarning, Health: items(model.HealthPool), Needs: "a server or NAS source"},
	{ID: "space", Category: "storage", Level: LevelEssential, Label: "Storage, or a VM's or container's disk, is full",
		Help: "Apps stop saving when this happens.", Kinds: kindsDegraded, Health: healthSpace, Needs: "a server or NAS source"},
	{ID: "space.early", Category: "storage", Level: LevelRecommended, EarlyOf: "space", Label: "Also early: when it is filling up",
		Kinds: kindsWarning, Health: healthSpace, Needs: "a server or NAS source"},

	{ID: "backup_failed", Category: "backups", Level: LevelEssential, Label: "A backup job fails",
		Help: "Backups, replication, sync and verify jobs. One message per failed run.", Kinds: kinds(model.EventBackupFailed),
		Needs: "a source with backup jobs, or a check-in link (Backups page)"},
	{ID: "backup_missing", Category: "backups", Level: LevelEssential, Label: "Something has no recent backup",
		Help: "A VM, container or dataset without a good copy for too long, or a script that didn't call its check-in link.", Kinds: kinds(model.EventBackupMissing),
		Needs: "a source with backup jobs, or a check-in link (Backups page)"},
	{ID: "restore_test", Category: "backups", Level: LevelRecommended, Label: "Time to try a restore",
		Help: "Half a year after the last one you wrote down on the Backups page. You can change how long there.", Kinds: kinds(model.EventRestoreTestDue),
		Needs: "a source with backup jobs, or a check-in link (Backups page)"},

	{ID: "ups_on_battery", Category: "power", Level: LevelEssential, Label: "A power cut: a UPS runs on its battery",
		Help: "With the minutes left, and again when the power is back.", Kinds: kinds(model.EventUPSOnBattery), Needs: "a UPS source"},
	{ID: "ups_low_battery", Category: "power", Level: LevelEssential, Label: "A UPS battery is nearly empty",
		Help: "Everything on it will switch off soon.", Kinds: kinds(model.EventUPSLowBattery), Needs: "a UPS source"},
	{ID: "ups_health", Category: "power", Level: LevelEssential, Label: "A UPS has a fault", Kinds: kindsDegraded, Health: healthUPS, Needs: "a UPS source"},
	{ID: "ups_health.early", Category: "power", Level: LevelRecommended, EarlyOf: "ups_health", Label: "Also early: battery needs replacing, self-test failed",
		Kinds: kindsWarning, Health: healthUPS, Needs: "a UPS source"},
	{ID: "hardware", Category: "power", Level: LevelEssential, Label: "A fan, temperature or power supply is in trouble",
		Kinds: kindsDegraded, Health: healthGear, Needs: "a server's management port (Redfish: iDRAC, iLO…)"},
	{ID: "hardware.early", Category: "power", Level: LevelRecommended, EarlyOf: "hardware", Label: "Also early: warmer than it should be",
		Kinds: kindsWarning, Health: healthGear, Needs: "a server's management port (Redfish: iDRAC, iLO…)"},

	{ID: "login_failures", Category: "security", Level: LevelEssential, Label: "Someone keeps failing to log in",
		Help:  "5 failed logins from one address in 10 minutes, on any machine whose logs Rackward gets. At most one message an hour per address.",
		Kinds: kinds(model.EventLoginFailures)},
	{ID: "own_blocked", Category: "security", Level: LevelEssential, Label: "CrowdSec blocks one of your own devices",
		Help: "Or your own internet address. And once more when it is let in again.", Kinds: kinds(model.EventOwnBlocked, model.EventOwnUnblocked),
		Needs: "a CrowdSec source"},
	{ID: "exposure_new", Category: "security", Level: LevelEssential, Label: "Something new is reachable from the internet",
		Help: "A port forward, a name on a tunnel or proxy, a port a device opened by itself (UPnP). Also a network newly opened to your private network (Headscale, NetBird).", Kinds: kinds(model.EventExposureNew)},
	{ID: "security_issue", Category: "security", Level: LevelRecommended, Label: "A serious security hole is known in something you run",
		Help: "High and critical ones, for the versions on the Updates page.", Kinds: kinds(model.EventSecurityIssue), Needs: "online version checks (Updates page)"},
	{ID: "exposure_gone", Category: "security", Level: LevelOptional, Label: "Something is no longer reachable from the internet",
		Kinds: kinds(model.EventExposureGone)},

	{ID: "media_app", Category: "media", Level: LevelRecommended, Label: "A media app stops working",
		Help: "Sonarr, Radarr, your download client, Plex… One message, also if it is on the Services page.", Kinds: kinds(model.EventMediaStageDown), Needs: "the Media page to be set up"},
	{ID: "media_stuck", Category: "media", Level: LevelOptional, Label: "A request gets stuck",
		Help: "Not found, not downloading, or not imported.", Kinds: kinds(model.EventMediaRequestStuck), Needs: "Seerr, HolyArrs, or Tofa with requests on, on the Media page"},
	{ID: "media_ready", Category: "media", Level: LevelOptional, Label: "A requested movie or show is ready to watch",
		Kinds: kinds(model.EventMediaRequestAvailable), Needs: "Seerr, HolyArrs, or Tofa with requests on, on the Media page"},

	{ID: "source_failing", Category: "upkeep", Level: LevelEssential, Label: "Rackward can't read one of your sources",
		Help:  "After 3 scans in a row: a changed password, an expired key. Until it is fixed, Rackward can't warn you about what is on it.",
		Kinds: kinds(model.EventSourceFailing, model.EventSourceAnswers)},
	{ID: "update_available", Category: "upkeep", Level: LevelOptional, Label: "An update is available",
		Help: "For your systems, apps and container images. One message per new version.", Kinds: kinds(model.EventUpdateAvailable)},
	{ID: TopicRelease, Category: "upkeep", Level: LevelOptional, Own: true, Label: "A new version of Rackward is out",
		Help: "Asks GitHub once an hour. Goes to every place you added."},
	{ID: "restart_needed", Category: "upkeep", Level: LevelOptional, Label: "A system needs a restart to finish its updates",
		Help: "Until then it still runs the old versions, with the holes the update closed.", Kinds: kinds(model.EventHealthWarning, model.EventHealthDegraded),
		Health: items(model.HealthRestart), Needs: "a Linux host source (node_exporter)"},
	{ID: "version_changed", Category: "upkeep", Level: LevelOptional, Label: "Something was updated",
		Help: "Its version changed: also when it updated itself at night.", Kinds: kinds(model.EventVersionChanged)},
	{ID: "config_changed", Category: "upkeep", Level: LevelOptional, Label: "A device's settings changed",
		Help: "Somebody changed a setting on a router, switch or server. Configs shows the exact lines.", Kinds: kinds(model.EventConfigChanged)},
	{ID: "warranty_ending", Category: "upkeep", Level: LevelOptional, Label: "A warranty is about to end",
		Help: "For what you wrote down under Assets.", Kinds: kinds(model.EventWarrantyEnding)},
}

// TopicByID finds a topic.
func TopicByID(id string) (*Topic, bool) {
	for i := range Topics {
		if Topics[i].ID == id {
			return &Topics[i], true
		}
	}
	return nil, false
}

// ClassOf sorts a device into the classes topics use.
func ClassOf(kind model.DeviceKind, guest bool) string {
	switch {
	case guest:
		return classGuest
	case kind == model.KindRouter, kind == model.KindSwitch, kind == model.KindAP, kind == model.KindUnmanaged:
		return classNetwork
	case kind == model.KindServer, kind == model.KindNAS:
		return classServer
	}
	return classOther
}

// healthKindOf reads the kind out of "health:<device>/<kind>/<name>".
func healthKindOf(subject string) model.HealthKind {
	if !isHealth(subject) {
		return ""
	}
	p := strings.SplitN(strings.TrimPrefix(subject, keyHealth), "/", 3)
	if len(p) < 2 {
		return ""
	}
	return model.HealthKind(p[1])
}

// Covers reports whether the topic is about an event: its kind, its subject
// and the class of its device.
func (t *Topic) Covers(kind model.EventKind, subject, class string) bool {
	return slices.Contains(t.Kinds, kind) &&
		(len(t.Health) == 0 || slices.Contains(t.Health, healthKindOf(subject))) &&
		(len(t.Class) == 0 || slices.Contains(t.Class, class))
}
