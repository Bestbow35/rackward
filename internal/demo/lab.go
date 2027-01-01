// Package demo is the built-in fake lab behind `rackward serve --demo` (M9).
//
// It is shaped like a real homelab (decision 0063): a UniFi gateway and three
// UniFi switches with three access points, a 10G aggregation switch with a
// bonded Proxmox host, a bonded NAS and a 10G workstation, a media stack and
// the usual self-hosted apps, cameras and a houseful of clients. Every name,
// address, MAC and serial is invented. Its collectors return snapshots the way the real ones do (each source
// reports only what it would see), so everything after them — correlation,
// diffing, the store, checks, alerts, the UI — is the real pipeline.
//
// A 15-minute script repeats from the start so there is always something to
// watch: two clients share an address for a while, a web app fails and
// recovers, a VM starts and stops, a NAS disk drops out of its pool and comes
// back, and the desk switch loses power for a while.
//
// No real identifiers: addresses are 10.0.0.0/8, MACs are locally administered
// (02:00:00:…), names are invented. Never import anything from lab/ here.
package demo

import (
	"context"
	"fmt"
	"hash/fnv"
	"net"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Kind is the collector kind every demo collector reports.
const Kind = "demo"

// Period is how long the script runs before it starts again.
const Period = 15 * time.Minute

// Phase is one scripted problem.
type Phase struct {
	Name     string
	From, To time.Duration // offset into each period
}

// Script is what happens in each period (offsets from the period's start).
var Script = struct {
	IPClash, AppDown, VMRunning, DiskOffline, Resilver, DeskDown, BackupFail, PhoneRoams, PhoneBlocked Phase
}{
	IPClash:     Phase{"tv-lounge takes printer-01's address (ip_conflict)", 9*time.Minute + 15*time.Second, 10 * time.Minute},
	AppDown:     Phase{"wiki-01 answers HTTP 502", 3 * time.Minute, 5 * time.Minute},
	VMRunning:   Phase{"build-01 VM running", 6 * time.Minute, 9 * time.Minute},
	DiskOffline: Phase{"nas-01 disk sdc offline (tank DEGRADED)", 10 * time.Minute, 12 * time.Minute},
	Resilver:    Phase{"nas-01 tank resilvering", 12 * time.Minute, 13 * time.Minute},
	DeskDown:    Phase{"sw-desk-01 loses power", 13*time.Minute + 30*time.Second, 14*time.Minute + 30*time.Second},
	// A backup run fails for media-01 (backup_failed); a retry at the end works.
	BackupFail: Phase{"backup-nightly fails for media-01 (backup_failed)", 5 * time.Minute, 6 * time.Minute},
	// phone-01 walks from ap-hall-01 to ap-office-01 and back: two wifi_roamed (decision 0053).
	PhoneRoams: Phase{"phone-01 roams to ap-office-01 (wifi_roamed)", 2 * time.Minute, 8 * time.Minute},
	// Its mail app has an old password (own_blocked, decision 0211).
	PhoneBlocked: Phase{"CrowdSec blocks phone-01 (own_blocked)", 4 * time.Minute, 14 * time.Minute},
}

// APUpgrade is when ap-hall-01 takes the firmware the controller offered
// (version_changed, M19): once, not every period.
const APUpgrade = 7 * time.Minute

// PortRenamed is when sw-agg-01's port 5 gets a new comment (config_changed,
// M20): once, like APUpgrade.
const PortRenamed = 4 * time.Minute

// Lab is one running fake lab. Safe for concurrent use.
type Lab struct {
	now   func() time.Time
	start time.Time
}

// New starts a lab whose script begins now. A nil now means time.Now.
func New(now func() time.Time) *Lab {
	if now == nil {
		now = time.Now
	}
	return &Lab{now: now, start: now()}
}

// state is the lab at one moment.
type state struct {
	at          time.Time
	appDown     bool // wiki-01's web app answers 502
	vmRunning   bool // build-01 is running
	diskOffline bool // nas-01 sdc offline
	resilver    bool // tank resilvering after sdc came back
	deskDown    bool // sw-desk-01 has no power
	ipClash     bool // tv-lounge uses printer-01's address (M16)
	// backupRun is this period's extra backup run (M18): the failed one from
	// BackupFail's start, the retry from its end; zero before it.
	backupRun    time.Time
	backupFailed bool
	apUpgraded   bool // ap-hall-01 runs its new firmware (M19)
	portRenamed  bool // sw-agg-01 port 5 has its new comment (M20)
	phoneBlocked bool // CrowdSec blocks phone-01
	phoneRoamed  bool // phone-01 is on ap-office-01, not ap-hall-01
}

func (l *Lab) state() state {
	now := l.now()
	off := now.Sub(l.start) % Period
	if off < 0 {
		off += Period
	}
	in := func(p Phase) bool { return off >= p.From && off < p.To }
	st := state{
		at:           now,
		appDown:      in(Script.AppDown),
		vmRunning:    in(Script.VMRunning),
		diskOffline:  in(Script.DiskOffline),
		resilver:     in(Script.Resilver),
		deskDown:     in(Script.DeskDown),
		phoneRoamed:  in(Script.PhoneRoams),
		phoneBlocked: in(Script.PhoneBlocked),
		ipClash:      in(Script.IPClash),
		apUpgraded:   now.Sub(l.start) >= APUpgrade,
		portRenamed:  now.Sub(l.start) >= PortRenamed,
	}
	start := now.Add(-off)
	switch {
	case off >= Script.BackupFail.To:
		st.backupRun = start.Add(Script.BackupFail.To)
	case off >= Script.BackupFail.From:
		st.backupRun, st.backupFailed = start.Add(Script.BackupFail.From), true
	}
	return st
}

// Collectors are the lab's sources: a UniFi-like controller, a RouterOS-like
// switch, a Proxmox-like host and a TrueNAS-like NAS.
func (l *Lab) Collectors() []collector.Collector {
	return []collector.Collector{
		&source{lab: l, name: "demo-unifi", build: buildUniFi},
		&source{lab: l, name: "demo-mikrotik", build: buildMikroTik},
		&source{lab: l, name: "demo-proxmox", build: buildProxmox},
		&source{lab: l, name: "demo-truenas", build: buildTrueNAS},
		&source{lab: l, name: "demo-proxy", build: buildProxy},
		&source{lab: l, name: "demo-router", build: buildRouter},
		&source{lab: l, name: "demo-docker", build: buildDocker},
		&source{lab: l, name: "demo-dns", build: buildDNS},
		&source{lab: l, name: "demo-power", build: buildPower(l)},
		&source{lab: l, name: "demo-linux", build: linuxHost},
		&source{lab: l, name: "demo-headscale", build: buildPrivateNet},
		&source{lab: l, name: "demo-crowdsec", build: buildBlocked},
		&source{lab: l, name: "demo-cups", build: buildCUPS},
	}
}

type source struct {
	lab   *Lab
	name  string
	build func(s *collector.Snapshot, st state, health bool)
}

func (c *source) Name() string { return c.name }
func (c *source) Kind() string { return Kind }

func (c *source) Collect(ctx context.Context) (*collector.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	st := c.lab.state()
	s := collector.NewSnapshot(c.name, Kind)
	s.CollectedAt = st.at.UTC()
	c.build(s, st, collector.HealthDue(ctx, c.name))
	for i := range s.Devices {
		s.Devices[i].Source = Kind
	}
	for i := range s.Guests {
		s.Guests[i].Source = Kind
	}
	for i := range s.Interfaces {
		s.Interfaces[i].Source = Kind
	}
	for i := range s.Neighbors {
		s.Neighbors[i].Source = Kind
	}
	for i := range s.FDB {
		s.FDB[i].Source = Kind
	}
	for i := range s.Addresses {
		s.Addresses[i].Source = Kind
	}
	for i := range s.Services {
		s.Services[i].Source = Kind
	}
	for i := range s.Health {
		s.Health[i].Source = Kind
	}
	s.Sort()
	return s, nil
}

// --- identifiers -------------------------------------------------------------

// devMAC is device n's base MAC; portMAC its port p's MAC.
func devMAC(n int) string     { return fmt.Sprintf("02:00:00:00:%02x:00", n) }
func portMAC(n, p int) string { return fmt.Sprintf("02:00:00:00:%02x:%02x", n, p) }
func guestMAC(vmid int) string {
	return fmt.Sprintf("02:00:00:01:%02x:%02x", vmid/256, vmid%256)
}
func clientMAC(n int) string { return fmt.Sprintf("02:00:00:02:00:%02x", n) }

// Device numbers (MAC byte 5).
const (
	nGateway = 1 + iota
	nCore
	nAgg
	nAP
	nDesk
	nPVE
	nNAS
	nAP2
	nAccess
	nAP3
)

// --- the network (UniFi-like controller) -------------------------------------

type client struct {
	n          int
	name, ip   string
	vendor     string
	sw, port   string // switch key + port name ("" = the controller doesn't know the port)
	switchPort int
	vlan       int
}

var clients = []client{
	{1, "printer-01", "10.10.20.31", "Brother", "core", "Port 12", 12, 20},
	{2, "cam-door-01", "10.10.30.21", "Ubiquiti", "core", "Port 1", 1, 30},
	{3, "desktop-01", "10.10.20.41", "ASUSTek", "desk", "Port 3", 3, 20},
	// Two clients behind one port with no LLDP: Rackward suggests an unmanaged switch there.
	{4, "tv-lounge", "10.10.20.51", "LG Electronics", "core", "Port 7", 7, 20},
	{5, "console-01", "10.10.20.52", "Sony", "core", "Port 7", 7, 20},
	{6, "cam-drive-01", "10.10.30.22", "Ubiquiti", "core", "Port 2", 2, 30},
	{7, "cam-garden-01", "10.10.30.23", "Ubiquiti", "core", "Port 3", 3, 30},
	{8, "cam-back-01", "10.10.30.24", "Ubiquiti", "core", "Port 5", 5, 30},
	{9, "door-hub-01", "10.10.30.25", "Ubiquiti", "core", "Port 4", 4, 30},
	{30, "htpc-01", "10.10.20.42", "Intel", "access", "Port 5", 5, 20},
	{31, "speaker-living", "10.10.20.43", "Sonos", "access", "Port 6", 6, 20},
	// The 10G workstation sits on the aggregation switch, which isn't a UniFi
	// device: the controller lists it without a port; sw-agg-01's MAC table has it.
	{32, "ws-01", "10.10.20.40", "Aquantia", "", "", 0, 20},
}

// wifiClient is a wireless client (M23): which AP, band and channel, and how
// well the AP hears it (dBm; it wobbles a little from minute to minute).
type wifiClient struct {
	n            int
	name, ip     string
	vendor       string
	ap, band     string
	channel, dBm int
}

var wifiClients = []wifiClient{
	{10, "thermostat-01", "10.10.20.61", "ecobee", "ap", model.Band24, 6, -46},
	{11, "speaker-kitchen", "10.10.20.62", "Sonos", "ap", model.Band5, 36, -63},
	{12, "tv-bedroom", "10.10.20.63", "Samsung", "ap", model.Band5, 36, -60},
	{13, "phone-01", "10.10.20.71", "Apple", "ap", model.Band5, 36, -58},
	{14, "phone-02", "10.10.20.72", "Google", "ap2", model.Band24, 1, -63},
	{15, "tablet-01", "10.10.20.73", "Apple", "ap2", model.Band5, 100, -49},
	{16, "laptop-01", "10.10.20.74", "Intel", "ap2", model.Band5, 100, -47},
	{17, "laptop-02", "10.10.20.75", "Apple", "ap3", model.Band6, 37, -46},
	{18, "phone-03", "10.10.20.76", "Samsung", "ap3", model.Band5, 149, -56},
	{19, "vacuum-01", "10.10.20.77", "Roborock", "ap3", model.Band24, 11, -67},
	{20, "watch-01", "10.10.20.78", "Apple", "ap", model.Band5, 36, -64},
	{21, "plug-tv", "10.10.20.79", "Shelly", "ap3", model.Band24, 11, -59},
	{22, "cam-bell-01", "10.10.30.26", "Ubiquiti", "ap2", model.Band24, 1, -62},
}

// wobble is a client's signal change this minute (−2 … +2 dB).
func wobble(n int, at time.Time) int {
	h := fnv.New32a()
	_, _ = fmt.Fprintf(h, "%d/%d", n, at.Unix()/60)
	return int(h.Sum32()%5) - 2
}

func buildUniFi(s *collector.Snapshot, st state, _ bool) {
	up := model.StatusUp
	gw := model.Device{Key: "gw", Kind: model.KindRouter, Name: "gw-01", Vendor: "Ubiquiti", Model: "UDM-SE",
		Serial: "DEMO00000001", OS: "UniFi OS", OSVersion: "4.3.6", MgmtIP: "10.10.0.1",
		ChassisID: devMAC(nGateway), MACs: []string{devMAC(nGateway)}, Status: up}
	core := model.Device{Key: "core", Kind: model.KindSwitch, Name: "sw-core-01", Vendor: "Ubiquiti",
		Model: "USW-Pro-Max-24-PoE", Serial: "DEMO00000002", OS: "UniFi", OSVersion: "7.2.123",
		MgmtIP: "10.10.0.2", ChassisID: devMAC(nCore), MACs: []string{devMAC(nCore)}, Status: up}
	access := model.Device{Key: "access", Kind: model.KindSwitch, Name: "sw-access-01", Vendor: "Ubiquiti",
		Model: "USW-Lite-16-PoE", Serial: "DEMO00000009", OS: "UniFi", OSVersion: "7.2.123",
		MgmtIP: "10.10.0.6", ChassisID: devMAC(nAccess), MACs: []string{devMAC(nAccess)}, Status: up}
	ap := model.Device{Key: "ap", Kind: model.KindAP, Name: "ap-hall-01", Vendor: "Ubiquiti", Model: "U7-Lite",
		Serial: "DEMO00000004", OS: "UniFi", OSVersion: "8.0.21", MgmtIP: "10.10.0.4",
		ChassisID: devMAC(nAP), MACs: []string{devMAC(nAP)}, Status: up}
	desk := model.Device{Key: "desk", Kind: model.KindSwitch, Name: "sw-desk-01", Vendor: "Ubiquiti",
		Model: "USW-Flex-Mini", Serial: "DEMO00000005", OS: "UniFi", OSVersion: "2.1.6", MgmtIP: "10.10.0.5",
		ChassisID: devMAC(nDesk), MACs: []string{devMAC(nDesk)}, Status: up}
	if st.deskDown {
		desk.Status = model.StatusDown
	}
	if st.apUpgraded {
		ap.OSVersion = "8.0.24"
	}
	ap2 := model.Device{Key: "ap2", Kind: model.KindAP, Name: "ap-office-01", Vendor: "Ubiquiti", Model: "U7-Lite",
		Serial: "DEMO00000008", OS: "UniFi", OSVersion: "8.0.24", MgmtIP: "10.10.0.8",
		ChassisID: devMAC(nAP2), MACs: []string{devMAC(nAP2)}, Status: up}
	ap3 := model.Device{Key: "ap3", Kind: model.KindAP, Name: "ap-lounge-01", Vendor: "Ubiquiti", Model: "U6-Enterprise",
		Serial: "DEMO00000010", OS: "UniFi", OSVersion: "6.7.35", MgmtIP: "10.10.0.7",
		ChassisID: devMAC(nAP3), MACs: []string{devMAC(nAP3)}, Status: up}
	s.Devices = append(s.Devices, gw, core, access, ap, desk, ap2, ap3)
	// The controller's firmware list (M19): the switches have newer firmware
	// waiting; ap-hall-01 had until it took it.
	for _, d := range []model.Device{gw, core, access, ap, desk, ap2, ap3} {
		u := model.UpdateInfo{DeviceKey: d.Key, Source: s.Collector, Product: "UniFi firmware", Current: d.OSVersion}
		switch d.Key {
		case "core", "access":
			u.Latest = "7.2.130"
		case "ap":
			if !st.apUpgraded {
				u.Latest = "8.0.24"
			}
		}
		if d.Key == "gw" {
			u.Product = "UniFi OS"
		}
		s.Updates = append(s.Updates, u)
	}
	// The applications on the gateway's console (decision 0210).
	s.Updates = append(s.Updates,
		model.UpdateInfo{DeviceKey: "gw", Source: s.Collector, Product: "UniFi Network", App: true, Current: "10.0.156", Latest: "10.0.162"},
		model.UpdateInfo{DeviceKey: "gw", Source: s.Collector, Product: "UniFi Protect", App: true, Current: "6.1.79"})

	// Gateway: 8 LAN, WAN, SFP+ WAN 2, SFP+ LAN.
	for p := 1; p <= 11; p++ {
		k, speed := model.IfRJ45, 1000
		switch p {
		case 9:
			speed = 2500
		case 10, 11:
			k, speed = model.IfSFPPlus, 10000
		}
		s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: "gw", Name: "Port " + strconv.Itoa(p),
			PortIndex: p, Kind: k, SpeedMbps: speed, MAC: portMAC(nGateway, p), OperUp: p == 9 || p == 11})
	}
	label(s, "gw", "Port 9", "WAN")
	addr(s, "gw", "10.10.0.1")

	// Core switch: 24 RJ45 (1-8 PoE+, 9-16 PoE++, 17-24 2.5G) + 2 SFP+.
	// 1-5 cameras and the door hub, 7 the lounge, 12 the printer, 13 the
	// desk switch, 17 the access switch, 18 and 20 the U7 APs, 25 sw-agg-01,
	// 26 the gateway.
	coreUp := map[int]bool{1: true, 2: true, 3: true, 4: true, 5: true, 7: true, 12: true, 13: !st.deskDown, 17: true, 18: true,
		20: true, 25: true, 26: true}
	poe := map[int]float64{1: 4.1, 2: 4.3, 3: 4.0, 4: 3.2, 5: 4.4, 13: 2.4, 18: 11.6, 20: 10.9}
	for p := 1; p <= 26; p++ {
		k, speed := model.IfRJ45, 1000
		if p >= 17 && p <= 24 {
			speed = 2500
		}
		if p >= 25 {
			k, speed = model.IfSFPPlus, 10000
		}
		i := model.Interface{DeviceKey: "core", Name: "Port " + strconv.Itoa(p), PortIndex: p, Kind: k,
			SpeedMbps: speed, MAC: portMAC(nCore, p), OperUp: coreUp[p], NativeVLAN: 1}
		if !i.OperUp {
			i.SpeedMbps = 0
		} else {
			i.PoEWatts = poe[p]
		}
		switch p {
		case 1, 2, 3, 4, 5:
			i.NativeVLAN = 30
		case 17:
			i.SpeedMbps = 1000 // the Lite 16 has gigabit ports
			i.TaggedVLANs = []int{20, 30}
		case 25, 26:
			i.TaggedVLANs = []int{20, 30}
		}
		s.Interfaces = append(s.Interfaces, i)
	}
	label(s, "core", "Port 7", "lounge")
	addr(s, "core", "10.10.0.2")

	// Access switch: 16 RJ45 (1-8 PoE+), port 16 the uplink.
	accessUp := map[int]bool{2: true, 5: true, 6: true, 16: true}
	for p := 1; p <= 16; p++ {
		i := model.Interface{DeviceKey: "access", Name: "Port " + strconv.Itoa(p), PortIndex: p, Kind: model.IfRJ45,
			MAC: portMAC(nAccess, p), OperUp: accessUp[p], NativeVLAN: 1}
		if i.OperUp {
			i.SpeedMbps = 1000
		}
		switch p {
		case 2:
			i.PoEWatts = 13.2 // the U6-Enterprise
		case 16:
			i.TaggedVLANs = []int{20, 30}
		}
		s.Interfaces = append(s.Interfaces, i)
	}
	label(s, "access", "Port 16", "uplink core")
	addr(s, "access", "10.10.0.6")

	// APs: one uplink port each, powered by the switch they hang off.
	for _, a := range []struct {
		key   string
		n     int
		speed int
		ip    string
	}{{"ap", nAP, 2500, "10.10.0.4"}, {"ap2", nAP2, 2500, "10.10.0.8"}, {"ap3", nAP3, 1000, "10.10.0.7"}} {
		s.Interfaces = append(s.Interfaces,
			model.Interface{DeviceKey: a.key, Name: "Port 1", PortIndex: 1, Kind: model.IfRJ45, SpeedMbps: a.speed,
				MAC: portMAC(a.n, 1), OperUp: true},
			model.Interface{DeviceKey: a.key, Name: "wifi0", Kind: model.IfWireless, MAC: portMAC(a.n, 0x10), OperUp: true})
		addr(s, a.key, a.ip)
	}

	// Desk switch: 5 ports, port 1 is the PoE-powered uplink.
	for p := 1; p <= 5; p++ {
		s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: "desk", Name: "Port " + strconv.Itoa(p),
			PortIndex: p, Kind: model.IfRJ45, SpeedMbps: 1000, MAC: portMAC(nDesk, p),
			OperUp: !st.deskDown && (p == 1 || p == 3)})
	}
	addr(s, "desk", "10.10.0.5")

	// LLDP as UniFi reports it: every UniFi device's neighbours. sw-agg-01
	// sends LLDP too, so the core sees it on Port 25.
	lldp(s, "gw", "Port 11", devMAC(nCore), "Port 26", "sw-core-01")
	lldp(s, "core", "Port 26", devMAC(nGateway), "Port 11", "gw-01")
	lldp(s, "core", "Port 25", devMAC(nAgg), "sfp-sfpplus16", "sw-agg-01")
	lldp(s, "core", "Port 17", devMAC(nAccess), "Port 16", "sw-access-01")
	lldp(s, "access", "Port 16", devMAC(nCore), "Port 17", "sw-core-01")
	lldp(s, "core", "Port 18", devMAC(nAP), "Port 1", "ap-hall-01")
	lldp(s, "ap", "Port 1", devMAC(nCore), "Port 18", "sw-core-01")
	lldp(s, "core", "Port 20", devMAC(nAP2), "Port 1", "ap-office-01")
	lldp(s, "ap2", "Port 1", devMAC(nCore), "Port 20", "sw-core-01")
	lldp(s, "access", "Port 2", devMAC(nAP3), "Port 1", "ap-lounge-01")
	lldp(s, "ap3", "Port 1", devMAC(nAccess), "Port 2", "sw-access-01")
	if !st.deskDown {
		lldp(s, "core", "Port 13", devMAC(nDesk), "Port 1", "sw-desk-01")
		lldp(s, "desk", "Port 1", devMAC(nCore), "Port 13", "sw-core-01")
	}

	// Clients, and where the controller says each wired one is plugged in.
	for _, c := range clients {
		if c.sw == "desk" && st.deskDown {
			continue
		}
		key := "client:" + c.name
		ip := c.ip
		if c.n == 4 && st.ipClash {
			ip = clients[0].ip // someone gave the TV the printer's address by hand
		}
		s.Devices = append(s.Devices, model.Device{Key: key, Kind: model.KindClient, Name: c.name, Hostname: c.name,
			NameRank: model.NameLease, Vendor: c.vendor, MgmtIP: ip, Status: up, Observed: true})
		s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: key, MAC: clientMAC(c.n), Kind: model.IfEthernet, OperUp: true})
		addr(s, key, ip)
		if c.sw != "" {
			s.FDB = append(s.FDB, model.FDBEntry{DeviceKey: c.sw, Port: c.port, MAC: clientMAC(c.n), VLAN: c.vlan})
		}
	}
	buildWiFi(s, st)
}

// buildWiFi: the three APs' radios and the wireless clients on them (M23).
// The U7s and the U6-Enterprise also have a 6 GHz radio.
func buildWiFi(s *collector.Snapshot, st state) {
	radios := func(ch24, ch5, ch6 int, n map[string]int) []model.WiFiRadio {
		return []model.WiFiRadio{
			{Band: model.Band24, Name: "ng", Channel: ch24, WidthMHz: 20, TxPowerDBm: model.F(20), AntennaGainDBi: model.F(4), Clients: n[model.Band24], UtilPct: model.F(31)},
			{Band: model.Band5, Name: "na", Channel: ch5, WidthMHz: 80, TxPowerDBm: model.F(23), AntennaGainDBi: model.F(6), Clients: n[model.Band5], UtilPct: model.F(12)},
			{Band: model.Band6, Name: "6e", Channel: ch6, WidthMHz: 160, TxPowerDBm: model.F(23), AntennaGainDBi: model.F(6), Clients: n[model.Band6], UtilPct: model.F(4)},
		}
	}
	aps := map[string]*model.WiFiAP{
		"ap":  {DeviceKey: "ap", Source: s.Collector},
		"ap2": {DeviceKey: "ap2", Source: s.Collector},
		"ap3": {DeviceKey: "ap3", Source: s.Collector},
	}
	count := map[string]map[string]int{"ap": {}, "ap2": {}, "ap3": {}}
	for _, c := range wifiClients {
		if st.phoneRoamed && c.name == "phone-01" {
			c.ap, c.band, c.channel = "ap2", model.Band5, 100 // walked into the office
		}
		key := "client:" + c.name
		s.Devices = append(s.Devices, model.Device{Key: key, Kind: model.KindClient, Name: c.name, Hostname: c.name,
			NameRank: model.NameLease, Vendor: c.vendor, MgmtIP: c.ip, Status: model.StatusUp, Observed: true})
		s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: key, MAC: clientMAC(c.n), Kind: model.IfWireless, OperUp: true})
		addr(s, key, c.ip)
		noise := -95
		sat := 100
		if c.dBm < -60 {
			sat = 82
		}
		tx, rx := 864.0, 720.0
		if c.band == model.Band6 {
			tx, rx = 2402, 2041
		}
		aps[c.ap].Clients = append(aps[c.ap].Clients, model.WiFiClient{DeviceKey: key, MAC: clientMAC(c.n), Band: c.band,
			Channel: c.channel, SignalDBm: c.dBm + wobble(c.n, st.at), NoiseDBm: &noise, TxMbps: tx, RxMbps: rx, Satisfaction: &sat})
		count[c.ap][c.band]++
	}
	aps["ap"].Radios = radios(6, 36, 5, count["ap"])
	aps["ap2"].Radios = radios(1, 100, 69, count["ap2"])
	aps["ap3"].Radios = radios(11, 149, 37, count["ap3"])
	s.WiFi = append(s.WiFi, *aps["ap"], *aps["ap2"], *aps["ap3"])
}

// --- aggregation switch (RouterOS-like) --------------------------------------

// The 10G switch: sfp-sfpplus11/12 the NAS bond, 13/14 the Proxmox bond, 15
// the workstation, 16 the uplink to the core switch.
func buildMikroTik(s *collector.Snapshot, st state, _ bool) {
	addAggConfig(s, st)
	s.Devices = append(s.Devices, model.Device{Key: "agg", Kind: model.KindSwitch, Name: "sw-agg-01",
		Vendor: "MikroTik", Model: "CRS317-1G-16S+", Serial: "DEMO00000003", OS: "RouterOS", OSVersion: "7.19.4",
		MgmtIP: "10.10.0.3", ChassisID: devMAC(nAgg), MACs: []string{devMAC(nAgg)}, Status: model.StatusUp})
	s.Updates = append(s.Updates,
		model.UpdateInfo{DeviceKey: "agg", Source: s.Collector, Product: "RouterOS", Current: "7.19.4", Latest: "7.20.6", Notes: "stable channel"},
		model.UpdateInfo{DeviceKey: "agg", Source: s.Collector, Product: "RouterBOOT", Current: "7.19.4"})
	up := map[int]bool{11: true, 12: true, 13: true, 14: true, 15: true, 16: true}
	for p := 1; p <= 16; p++ {
		i := model.Interface{DeviceKey: "agg", Name: "sfp-sfpplus" + strconv.Itoa(p), PortIndex: p,
			Kind: model.IfSFPPlus, MAC: portMAC(nAgg, p), OperUp: up[p]}
		if i.OperUp {
			i.SpeedMbps = 10000
		}
		switch p {
		case 11, 12:
			i.BondParent, i.LACPPartner = "bond-nas", portMAC(nNAS, 1)
		case 13, 14:
			i.BondParent, i.LACPPartner = "bond-pve", portMAC(nPVE, 1)
		}
		if i.OperUp {
			tx, rx, t := -2.1-float64(p%3)/10, -2.6-float64(p%4)/10, 38.0+float64(p%5)
			typ := "10GBASE-SR"
			if p == 15 {
				typ = "10GBASE-T" // a copper module for the workstation's RJ45 NIC: it runs hot
				t = 67
			}
			i.DOM = &model.DOM{TxDBm: &tx, RxDBm: &rx, TempC: &t, Type: typ}
		}
		s.Interfaces = append(s.Interfaces, i)
	}
	s.Interfaces = append(s.Interfaces,
		model.Interface{DeviceKey: "agg", Name: "ether1", PortIndex: 17, Kind: model.IfRJ45, MAC: portMAC(nAgg, 17)},
		model.Interface{DeviceKey: "agg", Name: "bond-pve", Kind: model.IfBond, OperUp: true, SpeedMbps: 20000},
		model.Interface{DeviceKey: "agg", Name: "bond-nas", Kind: model.IfBond, OperUp: true, SpeedMbps: 20000})
	label(s, "agg", "sfp-sfpplus16", "uplink core")
	label(s, "agg", "sfp-sfpplus15", "ws-01")
	addr(s, "agg", "10.10.0.3")
	lldp(s, "agg", "sfp-sfpplus16", devMAC(nCore), "Port 25", "sw-core-01")
	lldp(s, "agg", "sfp-sfpplus13", portMAC(nPVE, 2), "eno6", "pve-01")
	lldp(s, "agg", "sfp-sfpplus14", portMAC(nPVE, 1), "eno5", "pve-01")
	// The workstation runs no LLDP: only the MAC table knows where it is.
	s.FDB = append(s.FDB, model.FDBEntry{DeviceKey: "agg", Port: "sfp-sfpplus15", MAC: clientMAC(32), VLAN: 1})
}

// --- the Proxmox host ----------------------------------------------------------

type guest struct {
	vmid  int
	kind  model.GuestKind
	name  string
	ip    string
	ports []port // what listens on it
	hint  int    // a port its notes name (a collector hint)
	os    string // "" = Debian 13
}

type port struct {
	n     int
	https bool
	tcp   bool // plain TCP (SSH, DNS)
	quiet bool // found only when a source or the user names it (Services → Check a port)
}

var ssh = port{n: 22, tcp: true}

// guests are a typical self-hosted stack: DNS, a reverse proxy, a media
// server with its download and request apps, monitoring, photos, budgeting,
// a router VM and a few VMs of the owner's own projects.
var guests = []guest{
	{100, model.GuestLXC, "homepage", "10.10.1.30", []port{{n: 3000}}, 3000, ""},
	{101, model.GuestLXC, "dns-01", "10.10.1.11", []port{ssh, {n: 53, tcp: true}, {n: 80}}, 0, ""},
	{102, model.GuestLXC, "proxy-01", "10.10.1.12", []port{ssh, {n: 80}, {n: 443, https: true}}, 0, ""},
	{103, model.GuestLXC, "media-01", "10.10.1.13", []port{ssh, {n: 32400}, {n: 8181}}, 32400, ""},
	{104, model.GuestLXC, "wiki-01", "10.10.1.14", []port{ssh, {n: 8000}}, 8000, ""},
	{105, model.GuestLXC, "monitor-01", "10.10.1.15", []port{ssh, {n: 3000}, {n: 3001}, {n: 9090}, {n: 8123, quiet: true}}, 0, ""}, // Docker: demo-docker
	{106, model.GuestLXC, "seerr", "10.10.1.36", []port{{n: 5055}}, 5055, ""},
	{107, model.GuestLXC, "prowlarr", "10.10.1.37", []port{{n: 9696}}, 9696, ""},
	{108, model.GuestLXC, "flaresolverr", "10.10.1.38", []port{{n: 8191}}, 0, ""},
	{109, model.GuestLXC, "qbittorrent", "10.10.1.39", []port{{n: 8080}}, 8080, ""},
	{110, model.GuestLXC, "radarr", "10.10.1.40", []port{{n: 7878}}, 7878, ""},
	{111, model.GuestLXC, "sonarr", "10.10.1.41", []port{{n: 8989}}, 8989, ""},
	{112, model.GuestLXC, "recyclarr", "10.10.1.42", nil, 0, ""},
	{113, model.GuestLXC, "immich", "10.10.1.43", []port{{n: 2283}}, 2283, ""},
	{114, model.GuestLXC, "actualbudget", "10.10.1.44", []port{{n: 5006}}, 5006, ""},
	{201, model.GuestVM, "homeauto-01", "10.10.1.21", []port{ssh, {n: 8123}}, 8123, "Home Assistant OS"},
	{202, model.GuestVM, "build-01", "10.10.1.22", []port{ssh}, 0, ""},
	{203, model.GuestVM, "win-test", "", nil, 0, "Windows 11"},
	{204, model.GuestVM, "openwrt-01", "10.10.1.54", []port{ssh, {n: 80}}, 0, "OpenWrt 24.10"},
	{205, model.GuestVM, "fileflows", "10.10.1.55", []port{{n: 19200}}, 19200, "Ubuntu 24.04"},
	{206, model.GuestVM, "web-01", "10.10.1.56", []port{ssh, {n: 80}}, 0, "Ubuntu 24.04"},
	{207, model.GuestVM, "bot-01", "10.10.1.57", []port{ssh}, 0, "Ubuntu 24.04"},
	{208, model.GuestVM, "bot-02", "10.10.1.58", []port{ssh}, 0, "Ubuntu 24.04"},
}

// nasIP is the demo NAS's address; its apps answer there.
const nasIP = "10.10.0.20"

// nasApps are the apps installed on the demo NAS, as TrueNAS lists them.
var nasApps = []struct {
	name, title, version, latest string
	port                         int
	stopped                      bool
}{
	{name: "jellyfin", title: "Jellyfin", version: "1.1.4", latest: "1.1.6", port: 30013},
	{name: "nextcloud", title: "Nextcloud", version: "2.0.9", port: 30027},
	{name: "syncthing", title: "Syncthing", version: "1.0.31", port: 30040, stopped: true},
}

// running reports whether a guest runs at this moment.
func (g guest) running(st state) bool {
	switch g.name {
	case "build-01":
		return st.vmRunning
	case "win-test":
		return false
	}
	return true
}

func buildProxmox(s *collector.Snapshot, st state, health bool) {
	s.Devices = append(s.Devices, model.Device{Key: "pve", Kind: model.KindServer, Name: "pve-01", Hostname: "pve-01",
		Vendor: "HPE", Model: "ProLiant DL360 Gen10", Serial: "DEMO00000006", OS: "Proxmox VE", OSVersion: "9.1",
		MgmtIP: "10.10.0.10", ChassisID: portMAC(nPVE, 1), MACs: []string{portMAC(nPVE, 1)}, Status: model.StatusUp})
	// Four onboard gigabit ports (unused) and a two-port 10G card: eno5 + eno6 bonded.
	for i := 1; i <= 4; i++ {
		s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: "pve", Name: "eno" + strconv.Itoa(i), Kind: model.IfEthernet,
			MAC: portMAC(nPVE, 2+i)})
	}
	s.Interfaces = append(s.Interfaces,
		model.Interface{DeviceKey: "pve", Name: "eno5", Kind: model.IfEthernet, MAC: portMAC(nPVE, 1), OperUp: true,
			SpeedMbps: 10000, BondParent: "bond0"},
		model.Interface{DeviceKey: "pve", Name: "eno6", Kind: model.IfEthernet, MAC: portMAC(nPVE, 2), OperUp: true,
			SpeedMbps: 10000, BondParent: "bond0"},
		model.Interface{DeviceKey: "pve", Name: "bond0", Kind: model.IfBond, OperUp: true, SpeedMbps: 20000, Bridge: "vmbr0"},
		model.Interface{DeviceKey: "pve", Name: "vmbr0", Kind: model.IfBridge, OperUp: true})
	s.Addresses = append(s.Addresses, model.Address{DeviceKey: "pve", Interface: "vmbr0", IP: "10.10.0.10", PrefixLen: 16})
	s.Usage = append(s.Usage, usage(st, "pve", 17, 32, 71, 128, 43))
	// lldpd on the host sees the aggregation switch on both bond members.
	lldp(s, "pve", "eno5", devMAC(nAgg), "sfp-sfpplus14", "sw-agg-01")
	lldp(s, "pve", "eno6", devMAC(nAgg), "sfp-sfpplus13", "sw-agg-01")

	for _, g := range guests {
		key := "guest:" + strconv.Itoa(g.vmid)
		status := model.StatusDown
		if g.running(st) {
			status = model.StatusUp
		}
		os := g.os
		if os == "" {
			os = "Debian 13"
		}
		s.Guests = append(s.Guests, model.Device{Key: key, Kind: model.KindServer, Name: g.name, Hostname: g.name,
			GuestKind: g.kind, GuestID: strconv.Itoa(g.vmid), ParentKey: "pve", OS: os, Status: status})
		guestConfig(s, key, g.vmid, g.name, g.kind == model.GuestLXC)
		nic := "eth0"
		if g.kind == model.GuestVM {
			nic = "net0"
		}
		s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: key, Name: nic, Kind: model.IfVirtual,
			MAC: guestMAC(g.vmid), Bridge: "vmbr0", OperUp: status == model.StatusUp})
		if status == model.StatusUp && g.ip != "" {
			s.Addresses = append(s.Addresses, model.Address{DeviceKey: key, Interface: nic, IP: g.ip, PrefixLen: 16})
		}
		s.Usage = append(s.Usage, guestUsage(st, key, g))
		if g.hint > 0 {
			s.Services = append(s.Services, model.Service{DeviceKey: key, Port: g.hint, Protocol: "http"})
		}
	}

	if !health {
		return
	}
	s.HealthRead = append(s.HealthRead, "pve")
	s.Updates = append(s.Updates, model.UpdateInfo{DeviceKey: "pve", Source: s.Collector, Product: "Proxmox VE",
		Current: "9.1", Latest: "9.1.7", Packages: 23})
	at := st.at.UTC()
	scrub := at.Add(-6 * 24 * time.Hour).Truncate(time.Hour)
	oldScrub := at.Add(-41 * 24 * time.Hour).Truncate(time.Hour) // past health.scrub_max_age: a standing warning
	backup := at.Add(-9 * time.Hour).Truncate(time.Hour)
	s.Health = append(s.Health,
		disk("pve", "sda", "HPE MK000480GWXFF 480GB", "ssd", 480, 93, 31),
		disk("pve", "sdb", "HPE MK000480GWXFF 480GB", "ssd", 480, 94, 31),
		disk("pve", "nvme0n1", "Samsung SSD 990 PRO 2TB", "ssd", 2000, 88, 46),
		disk("pve", "nvme1n1", "Samsung SSD 990 PRO 2TB", "ssd", 2000, 89, 45),
		disk("pve", "sdc", "HPE EG001200JWJNQ 1.2TB", "hdd", 1200, 0, 33),
		disk("pve", "sdd", "HPE EG001200JWJNQ 1.2TB", "hdd", 1200, 0, 34),
		model.Health{DeviceKey: "pve", Kind: model.HealthPool, Name: "rpool", Status: model.HealthOK,
			UsedPct: pct(22), LastScrub: &scrub, Detail: map[string]any{"layout": "mirror", "state": "ONLINE", "size": "480 GB"}},
		model.Health{DeviceKey: "pve", Kind: model.HealthPool, Name: "fast", Status: model.HealthOK,
			UsedPct: pct(61), LastScrub: &scrub, Detail: map[string]any{"layout": "mirror", "state": "ONLINE", "size": "2 TB"}},
		model.Health{DeviceKey: "pve", Kind: model.HealthPool, Name: "data", Status: model.HealthOK,
			UsedPct: pct(52), LastScrub: &oldScrub, Detail: map[string]any{"layout": "mirror", "state": "ONLINE", "size": "1.2 TB"}},
		model.Health{DeviceKey: "pve", Kind: model.HealthStorage, Name: "local", Status: model.HealthOK, UsedPct: pct(31),
			Detail: map[string]any{"type": "dir", "content": "iso,vztmpl,backup"}},
		model.Health{DeviceKey: "pve", Kind: model.HealthStorage, Name: "local-zfs", Status: model.HealthOK, UsedPct: pct(38),
			Detail: map[string]any{"type": "zfspool", "content": "images,rootdir"}},
		model.Health{DeviceKey: "pve", Kind: model.HealthStorage, Name: "nas-backups", Status: model.HealthOK, UsedPct: pct(64),
			Detail: map[string]any{"type": "nfs", "content": "backup"}},
		model.Health{DeviceKey: "pve", Kind: model.HealthBackup, Name: "backup-nightly", Status: model.HealthOK,
			LastSuccess: &backup, Detail: map[string]any{"schedule": "02:00", "storage": "nas-backups", "guests": backedUp()}},
	)
	storageHistory(s, "pve", model.HealthStorage, "nas-backups", 64, 1.5, at) // full in about 3 weeks: a standing warning
	storageHistory(s, "pve", model.HealthStorage, "local", 31, 0, at)
	for _, g := range guests {
		if g.kind == model.GuestLXC {
			guestDisk(s, g)
		}
	}
	s.Backups = append(s.Backups, pveBackups(s.Collector, st, backup))
}

// guestDisk is how full a container's own disk is (decision 0091). The media server's is a standing warning.
func guestDisk(s *collector.Snapshot, g guest) {
	const gib = int64(1) << 30
	key, total, used := "guest:"+strconv.Itoa(g.vmid), 8*gib, float64(18+g.vmid*7%45)
	if g.name == "media-01" {
		total, used = 32*gib, 88
	}
	bytes := int64(float64(total) * used / 100)
	s.HealthRead = append(s.HealthRead, key)
	s.Health = append(s.Health, model.Health{DeviceKey: key, Kind: model.HealthFilesystem, Name: "/", Status: model.HealthOK,
		UsedPct: pct(used), Detail: map[string]any{"guest": "lxc", "vmid": g.vmid, "node": "pve-01", "total": total, "used": bytes,
			"avail": total - bytes, "volume": "rootfs", "store": "local-zfs", "store_avail": 900 * gib}})
}

// backedUp is how many guests the nightly job covers (all but win-test).
func backedUp() int { return len(guests) - 1 }

// pveBackups: the nightly vzdump job covers every guest but win-test, which
// has no backup at all (a standing "no backup"). In BackupFail a run fails
// for media-01; the retry at its end works.
func pveBackups(source string, st state, nightly time.Time) model.BackupInfo {
	next := nightly.Add(24 * time.Hour)
	job := model.BackupJob{ID: "backup-nightly", Name: "backup-nightly", Type: model.JobBackup, Schedule: "02:00", Enabled: true,
		Dest: "nas-backups", All: true, Exclude: []string{"203"}, LastRun: &nightly, LastStatus: model.BackupOK, LastSuccess: &nightly,
		NextRun: &next}
	info := model.BackupInfo{DeviceKey: "pve", Kind: "proxmox", Source: source, Name: "pve-01", Jobs: []model.BackupJob{job}}
	last := nightly
	if !st.backupRun.IsZero() {
		last = st.backupRun.UTC()
		info.Jobs[0].LastRun = &last
		if st.backupFailed {
			info.Jobs[0].LastStatus, info.Jobs[0].LastError, info.Jobs[0].Failed = model.BackupFailed, fmt.Sprintf("1 of %d guests failed", backedUp()),
				[]string{"media-01 (ct/103)"}
		} else {
			info.Jobs[0].LastSuccess = &last
		}
	}
	for _, g := range guests {
		typ := "ct/"
		if g.kind == model.GuestVM {
			typ = "vm/"
		}
		t := model.BackupTarget{Target: typ + strconv.Itoa(g.vmid), Name: g.name, DeviceKey: "guest:" + strconv.Itoa(g.vmid),
			Covered: g.name != "win-test", JobRun: &nightly}
		info.Protect = append(info.Protect, t)
		if !t.Covered {
			continue
		}
		c := model.BackupCopy{Target: t.Target, Name: g.name, DeviceKey: t.DeviceKey, Dest: "nas-backups", LastRun: &nightly,
			LastStatus: model.BackupOK, LastSuccess: &nightly, Size: int64(2+g.vmid%7) << 30}
		if !st.backupRun.IsZero() {
			c.LastRun = &last
			if st.backupFailed && g.name == "media-01" {
				c.LastStatus, c.LastError = model.BackupFailed, "unable to create temporary directory: no space left on device"
			} else {
				c.LastSuccess = &last
			}
		}
		info.Copies = append(info.Copies, c)
	}
	return info
}

// --- the NAS (TrueNAS-like) ----------------------------------------------------

func buildTrueNAS(s *collector.Snapshot, st state, health bool) {
	s.Devices = append(s.Devices, model.Device{Key: "nas", Kind: model.KindNAS, Name: "nas-01", Hostname: "nas-01",
		Vendor: "Dell", Model: "PowerEdge R740xd2", Serial: "DEMO00000007", OS: "TrueNAS", OSVersion: "25.10.1",
		MgmtIP: "10.10.0.20", MACs: []string{portMAC(nNAS, 1)}, Status: model.StatusUp})
	s.Interfaces = append(s.Interfaces,
		model.Interface{DeviceKey: "nas", Name: "eno1", Kind: model.IfEthernet, MAC: portMAC(nNAS, 3)},
		model.Interface{DeviceKey: "nas", Name: "eno2", Kind: model.IfEthernet, MAC: portMAC(nNAS, 4)},
		model.Interface{DeviceKey: "nas", Name: "ens2f0", Kind: model.IfEthernet, MAC: portMAC(nNAS, 1), OperUp: true,
			SpeedMbps: 10000, BondParent: "bond0"},
		model.Interface{DeviceKey: "nas", Name: "ens2f1", Kind: model.IfEthernet, MAC: portMAC(nNAS, 2), OperUp: true,
			SpeedMbps: 10000, BondParent: "bond0"},
		model.Interface{DeviceKey: "nas", Name: "bond0", Kind: model.IfBond, OperUp: true, SpeedMbps: 20000})
	s.Addresses = append(s.Addresses, model.Address{DeviceKey: "nas", Interface: "bond0", IP: nasIP, PrefixLen: 16})
	for _, a := range nasApps {
		key, status := "app:"+a.name, model.StatusUp
		if a.stopped {
			status = model.StatusDown
		}
		s.Guests = append(s.Guests, model.Device{Key: key, Kind: model.KindOther, Name: a.name, ParentKey: "nas",
			GuestKind: model.GuestApp, GuestID: a.name, OS: a.title, OSVersion: a.version, Status: status})
		s.Services = append(s.Services, model.Service{DeviceKey: key, Port: a.port, Protocol: "http", Source: s.Collector})
		s.HealthRead = append(s.HealthRead, key)
		if !a.stopped {
			s.Health = append(s.Health, model.Health{DeviceKey: key, Kind: model.HealthContainer, Name: a.name, Status: model.HealthOK})
		}
	}

	s.Usage = append(s.Usage, model.Usage{DeviceKey: "nas", CPUs: 16, Load1: model.F(0.9), MemTotal: 64 << 30,
		UptimeS: 26*86400 + float64(st.at.Unix()%int64(Period/time.Second))})
	if !health {
		return
	}
	s.HealthRead = append(s.HealthRead, "nas")
	s.Updates = append(s.Updates, model.UpdateInfo{DeviceKey: "nas", Source: s.Collector, Product: "TrueNAS",
		Current: "25.10.1", Latest: "25.10.2", Notes: "A maintenance release with fixes for SMB, apps and the kernel."})
	for _, a := range nasApps {
		s.Updates = append(s.Updates, model.UpdateInfo{DeviceKey: "app:" + a.name, Source: s.Collector, Product: a.title,
			Current: a.version, Latest: a.latest})
	}
	at := st.at.UTC()
	scrub := at.Add(-11 * 24 * time.Hour).Truncate(time.Hour)
	const tib = int64(1) << 40
	// tank: two six-disk RAID-Z2 vdevs of 16 TB disks (sda–sdl); sdc drops out in the script.
	tank := model.Health{DeviceKey: "nas", Kind: model.HealthPool, Name: "tank", Status: model.HealthOK, UsedPct: pct(58.6),
		LastScrub: &scrub, Detail: map[string]any{"layout": "2 × raidz2", "state": "ONLINE", "size": "128 TB", "disks": 12,
			"usable": 116 * tib, "used": 68 * tib, "available": 48 * tib}}
	switch {
	case st.diskOffline:
		tank.Status, tank.Reasons = model.HealthDegraded, []string{"DEGRADED: sdc is OFFLINE"}
		tank.Detail["state"] = "DEGRADED"
	case st.resilver:
		tank.Status, tank.Reasons = model.HealthWarning, []string{"resilvering (62% done)"}
	}
	in := func(pool string, h model.Health) model.Health {
		h.Detail["pool"] = pool
		return h
	}
	s.Health = append(s.Health, tank)
	storageHistory(s, "nas", model.HealthPool, "tank", 58.6, 0.17, at) // full in about 8 months
	for i := range 12 {
		name := "sd" + string(rune('a'+i))
		d := in("tank", disk("nas", name, "Seagate Exos X16 16TB", "hdd", 16000, 0, float64(34+i%5)))
		if name == "sdc" && st.diskOffline {
			d.Status, d.Reasons = model.HealthDegraded, []string{"OFFLINE in tank"}
			d.TempC = nil
		}
		s.Health = append(s.Health, d)
	}
	s.Health = append(s.Health,
		model.Health{DeviceKey: "nas", Kind: model.HealthPool, Name: "apps", Status: model.HealthOK, UsedPct: pct(27.8),
			LastScrub: &scrub, Detail: map[string]any{"layout": "mirror", "state": "ONLINE", "size": "2 TB",
				"usable": tib * 18 / 10, "used": tib / 2, "available": tib * 13 / 10}},
		model.Health{DeviceKey: "nas", Kind: model.HealthPool, Name: "boot-pool", Status: model.HealthOK, UsedPct: pct(4),
			LastScrub: &scrub, Detail: map[string]any{"layout": "mirror", "state": "ONLINE", "size": "240 GB"}},
		in("apps", disk("nas", "nvme0n1", "WD Red SN700 2TB", "ssd", 2000, 96, 41)),
		in("apps", disk("nas", "nvme1n1", "WD Red SN700 2TB", "ssd", 2000, 95, 42)),
		in("boot-pool", disk("nas", "sdm", "Dell BOSS-S1 M.2 240GB", "ssd", 240, 99, 33)),
		in("boot-pool", disk("nas", "sdn", "Dell BOSS-S1 M.2 240GB", "ssd", 240, 99, 34)),
	)
	// Dataset sizes (decision 0046): what the Media page's storage picker lists.
	for _, d := range []struct {
		name              string
		used, avail, snap int64
	}{
		{"tank/media", 61 * tib, 48 * tib, tib / 5}, {"tank/media/movies", 34 * tib, 48 * tib, tib / 10},
		{"tank/media/tv", 27 * tib, 48 * tib, tib / 10}, {"tank/downloads", 18 * tib / 10, 48 * tib, 0},
		{"tank/photos", 21 * tib / 10, 48 * tib, tib / 50}, {"tank/backups", 31 * tib / 10, 48 * tib, tib / 4},
		{"apps/config", tib / 10, 13 * tib / 10, tib / 100},
	} {
		s.Storage = append(s.Storage, model.StorageArea{DeviceKey: "nas", Source: s.Collector, Kind: model.AreaDataset,
			Name: d.name, Path: "/mnt/" + d.name, Used: d.used, Available: d.avail, Snapshots: d.snap, Own: d.used - d.snap})
	}
	// Backups (M18): media replicated off the box, photos to a bucket, the
	// apps pool with local snapshots only.
	repl := at.Add(-5 * time.Hour).Truncate(time.Hour)
	sync := at.Add(-3 * time.Hour).Truncate(time.Hour)
	snapAt := at.Truncate(time.Hour)
	s.Backups = append(s.Backups, model.BackupInfo{DeviceKey: "nas", Kind: "truenas", Source: s.Collector, Name: "nas-01",
		Jobs: []model.BackupJob{
			{ID: "replication:1", Name: "media to offsite", Type: model.JobReplication, Schedule: "0 3 * * *", Enabled: true,
				Dest: "backup/media", Recursive: true, Targets: []string{"dataset/tank/media"}, LastRun: &repl, LastStatus: model.BackupOK,
				LastSuccess: &repl},
			{ID: "cloudsync:1", Name: "photos to bucket", Type: model.JobCloudSync, Schedule: "0 5 * * *", Enabled: true,
				Dest: "b2-photos", Targets: []string{"dataset/tank/photos"}, LastRun: &sync, LastStatus: model.BackupOK, LastSuccess: &sync},
			{ID: "snapshot:1", Name: "snapshots of apps", Type: model.JobSnapshot, Schedule: "0 * * * *", Enabled: true,
				Dest: "same pool, kept 2 weeks", Recursive: true, Targets: []string{"dataset/apps"}, LastRun: &snapAt,
				LastStatus: model.BackupOK, LastSuccess: &snapAt},
		},
		Copies: []model.BackupCopy{
			{Target: "dataset/tank/media", Name: "tank/media", Job: "replication:1", Dest: "backup/media", LastRun: &repl,
				LastStatus: model.BackupOK, LastSuccess: &repl},
			{Target: "dataset/tank/photos", Name: "tank/photos", Job: "cloudsync:1", Dest: "b2-photos", LastRun: &sync,
				LastStatus: model.BackupOK, LastSuccess: &sync},
		},
		Protect: []model.BackupTarget{
			{Target: "dataset/apps/config", Name: "apps/config", LocalOnly: true},
			{Target: "dataset/tank/media", Name: "tank/media", Covered: true, JobRun: &repl},
			{Target: "dataset/tank/photos", Name: "tank/photos", Covered: true, JobRun: &sync},
		}})
}

// --- checks and service discovery ----------------------------------------------

// RunCheck answers a service check against the lab (the check loop's
// RunCheck): up when the guest runs and the scripted problem isn't on.
func (l *Lab) RunCheck(ctx context.Context, c checks.Check) checks.Result {
	if err := ctx.Err(); err != nil {
		return checks.Result{Detail: err.Error()}
	}
	st := l.state()
	host, p, ok := hostPort(c)
	if !ok {
		return checks.Result{Detail: "unknown target"}
	}
	for _, a := range nasApps {
		if host != nasIP || p != a.port {
			continue
		}
		if a.stopped {
			return checks.Result{Detail: "connection refused"}
		}
		return checks.Result{OK: true, Latency: latency(c.Target, st.at), Detail: "HTTP 200"}
	}
	g, pt, found := findPort(host, p)
	switch {
	case !found:
		return checks.Result{Detail: "connection refused"}
	case !g.running(st):
		return checks.Result{Detail: fmt.Sprintf("timeout after %s", c.Timeout)}
	}
	lat := latency(c.Target, st.at)
	if c.Kind == checks.KindHTTP && !pt.tcp {
		if g.name == "wiki-01" && pt.n == 8000 && st.appDown {
			return checks.Result{Latency: lat, Detail: "HTTP 502"}
		}
		return checks.Result{OK: true, Latency: lat, Detail: "HTTP 200"}
	}
	return checks.Result{OK: true, Latency: lat, Detail: "connected"}
}

// Probe is service discovery against the lab (the check loop's Discoverer).
func (l *Lab) Probe(ctx context.Context, t checks.Target) []checks.Found {
	if ctx.Err() != nil {
		return nil
	}
	st := l.state()
	var out []checks.Found
	for _, ip := range t.IPs {
		for _, a := range nasApps {
			// Only an app's own probe finds its port: the NAS's skips it.
			if ip != nasIP || a.stopped || slices.Contains(t.Skip, a.port) ||
				!slices.ContainsFunc(t.Hints, func(h checks.Hint) bool { return h.Port == a.port }) {
				continue
			}
			target := "http://" + net.JoinHostPort(ip, strconv.Itoa(a.port)) + "/"
			out = append(out, checks.Found{DeviceID: t.DeviceID, IP: ip, Port: a.port, Hinted: true, Claim: t.Parent,
				Protocol: "http", Kind: checks.KindHTTP, Target: target, Name: "HTTP :" + strconv.Itoa(a.port)})
		}
		for _, g := range guests {
			if g.ip != ip || !g.running(st) {
				continue
			}
			for _, pt := range g.ports {
				hinted := pt.n == g.hint || slices.ContainsFunc(t.Hints, func(h checks.Hint) bool { return h.Port == pt.n })
				// As the real discoverer: a host skips its containers' ports, a
				// container on its host's address probes its own ports only (M14).
				if slices.Contains(t.Skip, pt.n) || ((t.HintsOnly || pt.quiet) && !hinted) {
					continue
				}
				f := checks.Found{DeviceID: t.DeviceID, IP: ip, Port: pt.n, Hinted: hinted, Claim: t.Parent}
				hp := net.JoinHostPort(ip, strconv.Itoa(pt.n))
				switch {
				case pt.tcp:
					f.Protocol, f.Kind, f.Target = "tcp", checks.KindTCP, hp
					f.Name = map[int]string{22: "SSH", 53: "DNS"}[pt.n]
				case pt.https:
					f.Protocol, f.Kind, f.Target, f.Insecure = "https", checks.KindHTTP, "https://"+hp+"/", true
					f.Name = "HTTPS :" + strconv.Itoa(pt.n)
				default:
					f.Protocol, f.Kind, f.Target = "http", checks.KindHTTP, "http://"+hp+"/"
					f.Name = "HTTP :" + strconv.Itoa(pt.n)
				}
				out = append(out, f)
			}
		}
	}
	return out
}

func hostPort(c checks.Check) (string, int, bool) {
	hp := c.Target
	if c.Kind == checks.KindHTTP {
		u, err := url.Parse(c.Target)
		if err != nil {
			return "", 0, false
		}
		hp = u.Host
		if u.Port() == "" {
			def := "80"
			if u.Scheme == "https" {
				def = "443"
			}
			hp = net.JoinHostPort(u.Hostname(), def)
		}
	}
	h, ps, err := net.SplitHostPort(hp)
	if err != nil {
		return "", 0, false
	}
	p, err := strconv.Atoi(ps)
	return h, p, err == nil
}

func findPort(ip string, n int) (guest, port, bool) {
	for _, g := range guests {
		if g.ip != ip {
			continue
		}
		for _, pt := range g.ports {
			if pt.n == n {
				return g, pt, true
			}
		}
	}
	return guest{}, port{}, false
}

// latency is a steady, slightly varying response time for a target.
func latency(target string, at time.Time) time.Duration {
	h := fnv.New32a()
	_, _ = h.Write([]byte(target))
	sum := int64(h.Sum32())
	base := 2 + sum%18                               // 2–19 ms per target
	jitter := (sum>>8 + at.Unix()/20) % (base/2 + 1) // changes every 20 s
	return time.Duration(base+jitter) * time.Millisecond
}

// --- small builders ------------------------------------------------------------

func lldp(s *collector.Snapshot, dev, local, chassis, portID, sysName string) {
	s.Neighbors = append(s.Neighbors, model.Neighbor{DeviceKey: dev, LocalPort: local, Protocol: "lldp",
		ChassisID: chassis, PortID: portID, SysName: sysName})
}

func addr(s *collector.Snapshot, dev, ip string) {
	s.Addresses = append(s.Addresses, model.Address{DeviceKey: dev, IP: ip, PrefixLen: 16})
}

func label(s *collector.Snapshot, dev, name, l string) {
	for i := range s.Interfaces {
		if s.Interfaces[i].DeviceKey == dev && s.Interfaces[i].Name == name {
			s.Interfaces[i].Label = l
		}
	}
}

func pct(v float64) *float64 { return &v }

func disk(dev, name, mdl, typ string, sizeGB int, lifeLeft, temp float64) model.Health {
	h := model.Health{DeviceKey: dev, Kind: model.HealthDisk, Name: name, Status: model.HealthOK, TempC: &temp,
		Detail: map[string]any{"model": mdl, "type": typ, "size": fmt.Sprintf("%d GB", sizeGB), "smart": "PASSED"}}
	if lifeLeft > 0 {
		h.LifeLeftPct = &lifeLeft
	}
	return h
}
