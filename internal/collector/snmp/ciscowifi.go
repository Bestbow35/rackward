package snmp

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Cisco access points (decision 0174). A wireless controller (Catalyst 9800, the older AireOS ones, Mobility Express and
// Cisco Business access points that carry the controller themselves) lists its access points, their radios and the clients on
// them. An access point without a controller (autonomous IOS) answers for itself.
const (
	airespaceEnterprise = ".1.3.6.1.4.1.14179"

	// AIRESPACE-WIRELESS-MIB bsnAPTable (index = the access point's radio MAC).
	bsnAPOperStatus = ".1.3.6.1.4.1.14179.2.2.1.1.6" // 1 = joined
	bsnAPVersion    = ".1.3.6.1.4.1.14179.2.2.1.1.8"
	bsnAPName       = ".1.3.6.1.4.1.14179.2.2.1.1.3"
	bsnAPModel      = ".1.3.6.1.4.1.14179.2.2.1.1.16"
	bsnAPSerial     = ".1.3.6.1.4.1.14179.2.2.1.1.17"
	bsnAPAddress    = ".1.3.6.1.4.1.14179.2.2.1.1.19"
	bsnAPEthernet   = ".1.3.6.1.4.1.14179.2.2.1.1.33"
	// bsnAPIfTable (index = radio MAC . slot) and its load.
	bsnAPIfType    = ".1.3.6.1.4.1.14179.2.2.2.1.2"
	bsnAPIfChannel = ".1.3.6.1.4.1.14179.2.2.2.1.4"
	bsnAPIfOper    = ".1.3.6.1.4.1.14179.2.2.2.1.12" // 2 = up
	bsnAPIfUsers   = ".1.3.6.1.4.1.14179.2.2.2.1.15"
	bsnAPIfUtil    = ".1.3.6.1.4.1.14179.2.2.13.1.3" // % of airtime
	// bsnMobileStationTable (index = the client's MAC) and its statistics.
	bsnStationAddress = ".1.3.6.1.4.1.14179.2.1.4.1.2"
	bsnStationAP      = ".1.3.6.1.4.1.14179.2.1.4.1.4"
	bsnStationSlot    = ".1.3.6.1.4.1.14179.2.1.4.1.5"
	bsnStationStatus  = ".1.3.6.1.4.1.14179.2.1.4.1.9"
	bsnStationRSSI    = ".1.3.6.1.4.1.14179.2.1.6.1.1"
	// CISCO-LWAPP-DOT11-CLIENT-MIB: the access point (its cable's MAC) of each client. The 9800 leaves clients out of the
	// table above that this one has.
	cldcClientStatus = ".1.3.6.1.4.1.9.9.599.1.3.1.1.2"
	cldcClientAP     = ".1.3.6.1.4.1.9.9.599.1.3.1.1.8"

	// CISCO-DOT11-ASSOCIATION-MIB (index = radio's ifIndex . SSID . the client's MAC) and CISCO-DOT11-IF-MIB.
	dot11ClientName    = ".1.3.6.1.4.1.9.9.273.1.2.1.1.13"
	dot11ClientState   = ".1.3.6.1.4.1.9.9.273.1.2.1.1.14"
	dot11ClientAddress = ".1.3.6.1.4.1.9.9.273.1.2.1.1.16"
	dot11ClientSignal  = ".1.3.6.1.4.1.9.9.273.1.3.1.1.3"
	dot11Channel       = ".1.3.6.1.4.1.9.9.272.1.1.2.5.1.3" // index = the radio's ifIndex
)

var (
	controllerRoots = []string{bsnAPOperStatus, bsnAPVersion, bsnAPModel, bsnAPSerial, bsnAPAddress, bsnAPEthernet,
		bsnAPIfType, bsnAPIfChannel, bsnAPIfOper, bsnAPIfUsers, bsnAPIfUtil,
		bsnStationAddress, bsnStationAP, bsnStationSlot, bsnStationStatus, bsnStationRSSI, cldcClientStatus, cldcClientAP}
	dot11Roots = []string{dot11ClientName, dot11ClientState, dot11ClientAddress, dot11ClientSignal, dot11Channel}
)

// ciscoWiFiRoots are the Wi-Fi tables worth asking for: a controller's once it named an access point, an access point's own
// when it has a radio.
func ciscoWiFiRoots(w Walk) []string {
	if len(w.Column(bsnAPName)) > 0 {
		return controllerRoots
	}
	if hasRadio(w) {
		return dot11Roots
	}
	return nil
}

func hasRadio(w Walk) bool {
	for _, v := range w.Column(ifType) {
		if n, _ := v.Number(); n == 71 {
			return true
		}
	}
	return false
}

// indexMAC splits a table index that ends in a MAC: what comes before it, and the MAC.
func indexMAC(k string) ([]int, string) {
	a := arcs(k)
	if len(a) < 6 {
		return nil, ""
	}
	return a[:len(a)-6], macFromArcs(a[len(a)-6:])
}

// IndexMAC is the MAC in the table index of one of the Wi-Fi tables; false for any other OID.
func IndexMAC(oid string) (string, bool) {
	col, idx := splitColumn(oid)
	a := arcs(idx)
	switch {
	case len(a) >= 6 && (col == bsnAPName || slices.Contains(controllerRoots, col)):
		return macFromArcs(a[:6]), true
	case len(a) > 6 && col != dot11Channel && slices.Contains(dot11Roots, col):
		_, mac := indexMAC(idx)
		return mac, true
	}
	return "", false
}

func ipOf(v Value) string {
	ip, err := netip.ParseAddr(v.Str)
	if v.Type != 'a' {
		if ip, err = netip.ParseAddr(v.Text()); len(v.Bytes) == 4 {
			ip, err = netip.AddrFrom4([4]byte(v.Bytes)), nil
		}
	}
	if err != nil || !ip.Is4() || ip.IsUnspecified() {
		return ""
	}
	return ip.String()
}

// wifiClients collects the clients once: as devices only this source sees, and on their access point.
type wifiClients struct {
	snap *collector.Snapshot
	seen map[string]bool
}

func (c *wifiClients) add(ap *model.WiFiAP, x model.WiFiClient, name, ip string) {
	if ap == nil || !model.UsableMAC(x.MAC) || c.seen[x.MAC] {
		return
	}
	c.seen[x.MAC] = true
	x.DeviceKey = "client:" + x.MAC
	c.snap.Devices = append(c.snap.Devices, model.Device{Key: x.DeviceKey, Kind: model.KindClient, Name: name, MACs: []string{x.MAC}, MgmtIP: ip,
		Status: model.StatusUp, Observed: true, NameRank: model.NameLease, Source: Kind})
	if ip != "" {
		c.snap.Addresses = append(c.snap.Addresses, model.Address{DeviceKey: x.DeviceKey, IP: ip, Source: Kind})
	}
	ap.Clients = append(ap.Clients, x)
}

func sortedAP(ap *model.WiFiAP) model.WiFiAP {
	slices.SortFunc(ap.Clients, func(a, b model.WiFiClient) int { return strings.Compare(a.MAC, b.MAC) })
	return *ap
}

// controller reads a wireless controller's access points. false when it has none.
func controller(snap *collector.Snapshot, w Walk) bool {
	keys := sortedKeys(w.Column(bsnAPName))
	if len(keys) == 0 {
		return false
	}
	aps := map[string]*model.WiFiAP{} // by radio MAC and by the MAC of its cable
	radio := map[string]map[int]int{} // radio MAC → slot → index in Radios
	var order []*model.WiFiAP
	for _, k := range keys {
		_, mac := indexMAC(k)
		if !model.UsableMAC(mac) {
			continue
		}
		text := func(col string) string { return strings.TrimSpace(w.Text(col + "." + k)) }
		d := model.Device{Key: "ap:" + mac, Kind: model.KindAP, Name: text(bsnAPName), Vendor: "Cisco", Model: text(bsnAPModel), Serial: text(bsnAPSerial),
			OSVersion: text(bsnAPVersion), MgmtIP: ipOf(w[bsnAPAddress+"."+k]), MACs: []string{mac}, Status: model.StatusDown, Source: Kind}
		if n, ok := w[bsnAPOperStatus+"."+k].Number(); !ok || n == 1 {
			d.Status = model.StatusUp
		}
		ap := &model.WiFiAP{DeviceKey: d.Key, Source: snap.Collector, Radios: []model.WiFiRadio{}, Clients: []model.WiFiClient{}}
		aps[mac], radio[mac] = ap, map[int]int{}
		if eth := macBytes(w[bsnAPEthernet+"."+k].Bytes); model.UsableMAC(eth) && eth != mac {
			d.MACs = []string{eth, mac}
			aps[eth] = ap
		}
		if d.MgmtIP != "" {
			snap.Addresses = append(snap.Addresses, model.Address{DeviceKey: d.Key, IP: d.MgmtIP, Source: Kind})
		}
		snap.Devices = append(snap.Devices, d)
		order = append(order, ap)
	}
	for _, k := range sortedKeys(w.Column(bsnAPIfType)) {
		a := arcs(k)
		if len(a) != 7 {
			continue
		}
		mac := macFromArcs(a[:6])
		ap := aps[mac]
		num := func(col string) int { n, _ := w[col+"."+k].Number(); return int(n) }
		x := model.WiFiRadio{Channel: num(bsnAPIfChannel), Clients: num(bsnAPIfUsers)}
		if x.Band = model.BandOfChannel(x.Channel); num(bsnAPIfType) == 6 { // 6 GHz has channels with the same numbers
			x.Band = model.Band6
		}
		if up, ok := w[bsnAPIfOper+"."+k].Number(); ap == nil || x.Band == "" || ok && up != 2 {
			continue // a radio that is off, or only listens
		}
		if n, ok := w[bsnAPIfUtil+"."+k].Number(); ok && n >= 0 && n <= 100 {
			x.UtilPct = model.F(float64(n))
		}
		radio[mac][a[6]] = len(ap.Radios)
		ap.Radios = append(ap.Radios, x)
	}
	cl := wifiClients{snap: snap, seen: map[string]bool{}}
	for _, k := range sortedKeys(w.Column(bsnStationAP)) {
		_, mac := indexMAC(k)
		on := macBytes(w[bsnStationAP+"."+k].Bytes)
		if n, ok := w[bsnStationStatus+"."+k].Number(); ok && (n < 1 || n > 4) { // idle, leaving, only looking around
			continue
		}
		x := model.WiFiClient{MAC: mac}
		if slot, ok := w[bsnStationSlot+"."+k].Number(); ok {
			if i, ok := radio[on][int(slot)]; ok {
				x.Band, x.Channel = aps[on].Radios[i].Band, aps[on].Radios[i].Channel
			}
		}
		if n, ok := w[bsnStationRSSI+"."+k].Number(); ok && n < 0 && n > -120 {
			x.SignalDBm = int(n)
		}
		cl.add(aps[on], x, "", ipOf(w[bsnStationAddress+"."+k]))
	}
	for _, k := range sortedKeys(w.Column(cldcClientAP)) {
		if n, ok := w[cldcClientStatus+"."+k].Number(); ok && (n < 3 || n > 5) { // 3 authenticated, 4 associated, 5 asleep
			continue
		}
		_, mac := indexMAC(k)
		cl.add(aps[macBytes(w[cldcClientAP+"."+k].Bytes)], model.WiFiClient{MAC: mac}, "", "")
	}
	for _, ap := range order {
		snap.WiFi = append(snap.WiFi, sortedAP(ap))
	}
	return true
}

// ownRadios reads an access point that has no controller: its radios and the clients on them.
func ownRadios(snap *collector.Snapshot, w Walk, rows []*ifRow, self string) {
	ap := &model.WiFiAP{DeviceKey: self, Source: snap.Collector, Radios: []model.WiFiRadio{}, Clients: []model.WiFiClient{}}
	radio := map[int]int{} // ifIndex → index in Radios
	for _, r := range rows {
		ch, _ := w.number(dot11Channel, r.index)
		if band := model.BandOfChannel(ch); r.Kind == model.IfWireless && band != "" {
			radio[r.index] = len(ap.Radios)
			ap.Radios = append(ap.Radios, model.WiFiRadio{Name: r.Name, Band: band, Channel: ch})
		}
	}
	cl := wifiClients{snap: snap, seen: map[string]bool{}}
	for _, k := range sortedKeys(w.Column(dot11ClientState)) {
		before, mac := indexMAC(k)
		if n, _ := w[dot11ClientState+"."+k].Number(); len(before) == 0 || n != 4 && n != 3 { // associated, authenticated
			continue
		}
		x := model.WiFiClient{MAC: mac}
		if i, ok := radio[before[0]]; ok {
			x.Band, x.Channel = ap.Radios[i].Band, ap.Radios[i].Channel
			ap.Radios[i].Clients++
		}
		if n, ok := w[dot11ClientSignal+"."+k].Number(); ok && n < 0 && n > -120 {
			x.SignalDBm = int(n)
		}
		cl.add(ap, x, strings.TrimSpace(w.Text(dot11ClientName+"."+k)), ipOf(w[dot11ClientAddress+"."+k]))
	}
	if len(ap.Radios)+len(ap.Clients) > 0 {
		snap.WiFi = append(snap.WiFi, sortedAP(ap))
	}
}

// number is one row of an ifIndex table as an int.
func (w Walk) number(col string, idx int) (int, bool) {
	n, ok := w[col+"."+strconv.Itoa(idx)].Number()
	return int(n), ok
}
