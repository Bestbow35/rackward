package snmp

import (
	"encoding/hex"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// Mapper replaces real identifiers with fakes (internal/scrub.Map). Used
// only by the fixture scrubber (tools/scrub), never by the app.
type Mapper interface {
	MAC(real string) string
	IP(real string) string
	Name(real string) string
	Label(real string) string
	Serial(real string) string
	FreeText(s string) string
}

// Scrub returns a copy of w with only the OIDs the parser reads, every
// identifier in values and table indices (MACs, IPs) replaced through m.
func Scrub(w Walk, m Mapper) Walk {
	out := Walk{}
	sub := func(col, idx string) int64 {
		if idx != "" { // a scalar's OID already ends in its ".0"
			col += "." + idx
		}
		n, _ := w[col].Number()
		return n
	}
	var free []string
	for oid, v := range w {
		if !allowed(oid) {
			continue
		}
		col, idx := splitColumn(oid)
		switch col {
		case sysName, sysContact, sysLocation, lldpLocSysName, lldpRemSysName, apcName, upsIdentName, rPDU2IdentName,
			vmwVmDisplayName, cdpCacheDeviceID, bsnAPName, dot11ClientName:
			v = text(v, m.Name)
		case ifName, ifDescr, ifAlias, lldpLocPortDesc, lldpRemPortDesc, mtxrOpticalName,
			apcOutletGroupName, rPDU2OutletSwitchedName, rPDU2OutletMeteredName,
			vmwVmNetName, vmwVmNetNetwork, hrStorageDescr:
			v = text(v, m.Label)
		case entPhysicalSerialNum, mtxrSerialNumber, apcSerial, rPDU2IdentSerial, bsnAPSerial:
			v = text(v, m.Serial)
		case ifPhysAddress, ipNetToMediaPhysAddress, dot1dBaseBridgeAddress, dot1dTpFdbAddress, dot3adAggPortPartnerOperSystemID, vmwVmMAC, bsnAPEthernet, bsnStationAP, cldcClientAP:
			v = macValue(v, m)
		case cdpCacheAddress, dot11ClientAddress:
			v = ipBytes(v, m)
		case fswTrunks:
			v = text(v, func(s string) string { return scrubFortiTrunks(s, m.Label) })
		case cdpCacheDevicePort:
			v = text(v, m.FreeText)
		case vmwVmGuestOS, cdpCacheVersion, cdpCachePlatform, entPhysicalDescr:
			free = append(free, oid)
		case lldpLocChassisID:
			v = chassisValue(v, sub(lldpLocChassisIDSubtype, idx), m)
		case lldpRemChassisID:
			v = chassisValue(v, sub(lldpRemChassisIDSubtype, idx), m)
		case lldpLocPortID:
			v = portValue(v, sub(lldpLocPortIDSubtype, idx), m)
		case lldpRemPortID:
			v = portValue(v, sub(lldpRemPortIDSubtype, idx), m)
		case sysDescr:
			free = append(free, oid)
		}
		if v.Type == 'a' && col != ipAdEntNetMask {
			v.Str = m.IP(v.Str)
		}
		out[scrubIndex(col, idx, oid, m)] = v
	}
	// Free text last: by now every MAC, IP and name in the walk is known.
	for _, oid := range free {
		v := out[oid]
		out[oid] = Value{Type: 's', Bytes: []byte(m.FreeText(v.Text()))}
	}
	return out
}

// splitColumn returns the walked root an OID belongs to and its index.
func splitColumn(oid string) (string, string) {
	best := ""
	for _, r := range allRoots() {
		if oid == r {
			return r, ""
		}
		if base := walkRoot(r); strings.HasPrefix(oid, base+".") && len(base) > len(best) {
			best = r
		}
	}
	if best == "" {
		return oid, ""
	}
	if walkRoot(best) != best { // a scalar (".0")
		return best, ""
	}
	return best, oid[len(best)+1:]
}

func allRoots() []string {
	out := append([]string(nil), walkRoots...)
	for _, m := range []map[string][]string{vendorRoots, vendorHealthRoots} {
		for _, rs := range m {
			out = append(out, rs...)
		}
	}
	return slices.Concat(out, arpRoots, powerRoots, ciscoRoots, []string{bsnAPName}, controllerRoots, dot11Roots)
}

// scrubIndex rewrites MACs / IPs carried in a table index.
func scrubIndex(col, idx, oid string, m Mapper) string {
	a := arcs(idx)
	switch col {
	case dot1dTpFdbPort, dot1dTpFdbStatus:
		if mac := macFromArcs(a); mac != "" {
			return col + "." + macArcs(m.MAC(mac))
		}
	case dot1qTpFdbPort, dot1qTpFdbStatus:
		if len(a) == 7 {
			if mac := macFromArcs(a[1:]); mac != "" {
				return fmt.Sprintf("%s.%d.%s", col, a[0], macArcs(m.MAC(mac)))
			}
		}
	case bsnAPName, bsnAPOperStatus, bsnAPVersion, bsnAPModel, bsnAPSerial, bsnAPAddress, bsnAPEthernet, bsnAPIfType, bsnAPIfChannel,
		bsnAPIfOper, bsnAPIfUsers, bsnAPIfUtil, bsnStationAddress, bsnStationAP, bsnStationSlot, bsnStationStatus, bsnStationRSSI,
		cldcClientStatus, cldcClientAP: // the MAC, and a radio's slot behind it
		if len(a) >= 6 {
			if mac := macFromArcs(a[:6]); mac != "" {
				return col + "." + macArcs(m.MAC(mac)) + strings.TrimPrefix(idx, joinArcs(a[:6]))
			}
		}
	case dot11ClientName, dot11ClientState, dot11ClientAddress, dot11ClientSignal: // ifIndex, the network's name, the MAC
		if before, mac := indexMAC(idx); mac != "" && len(before) > 0 {
			return fmt.Sprintf("%s.%d.4.119.105.102.105.%s", col, before[0], macArcs(m.MAC(mac))) // "wifi"
		}
	case ipAdEntIfIndex, ipAdEntNetMask:
		if ip, err := netip.ParseAddr(idx); err == nil && ip.Is4() {
			return col + "." + m.IP(idx)
		}
	case ipNetToMediaPhysAddress, ipNetToMediaType:
		if n, addr, ok := strings.Cut(idx, "."); ok {
			if ip, err := netip.ParseAddr(addr); err == nil && ip.Is4() {
				return col + "." + n + "." + m.IP(addr)
			}
		}
	case lldpRemManAddrIfSubtype:
		if ip, at := remManAddr(a); ip.IsValid() {
			if fake, err := netip.ParseAddr(m.IP(ip.String())); err == nil {
				for i, b := range fake.AsSlice() {
					a[at+i] = int(b)
				}
				return col + "." + joinArcs(a)
			}
		}
	}
	return oid
}

func macArcs(mac string) string {
	b, err := hex.DecodeString(strings.ReplaceAll(mac, ":", ""))
	if err != nil || len(b) != 6 {
		return "0.0.0.0.0.0"
	}
	return fmt.Sprintf("%d.%d.%d.%d.%d.%d", b[0], b[1], b[2], b[3], b[4], b[5])
}

func joinArcs(a []int) string {
	s := make([]string, len(a))
	for i, n := range a {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ".")
}

// ipBytes is an IPv4 address given as its four bytes.
func ipBytes(v Value, m Mapper) Value {
	if len(v.Bytes) != 4 {
		return v
	}
	ip, err := netip.ParseAddr(m.IP(netip.AddrFrom4([4]byte(v.Bytes)).String()))
	if err != nil || !ip.Is4() {
		return Value{Type: 'x', Bytes: []byte{0, 0, 0, 0}}
	}
	b := ip.As4()
	return Value{Type: 'x', Bytes: b[:]}
}

func text(v Value, f func(string) string) Value {
	if s := v.Text(); s != "" {
		return Value{Type: 's', Bytes: []byte(f(s))}
	}
	return v
}

func macValue(v Value, m Mapper) Value {
	if mac := macBytes(v.Bytes); mac != "" && model.UsableMAC(mac) {
		b, _ := hex.DecodeString(strings.ReplaceAll(m.MAC(mac), ":", ""))
		return Value{Type: 'x', Bytes: b}
	}
	if mac := model.MustMAC(v.Text()); mac != "" { // spelled out
		return Value{Type: 's', Bytes: []byte(m.MAC(mac))}
	}
	return v
}

func chassisValue(v Value, subtype int64, m Mapper) Value {
	switch subtype {
	case 4:
		return macValue(v, m)
	case 5:
		if len(v.Bytes) == 5 && v.Bytes[0] == 1 {
			ip := netip.AddrFrom4([4]byte(v.Bytes[1:])).String()
			f, err := netip.ParseAddr(m.IP(ip))
			if err == nil && f.Is4() {
				b := f.As4()
				return Value{Type: 'x', Bytes: append([]byte{1}, b[:]...)}
			}
		}
		return v
	}
	return text(v, m.Name)
}

func portValue(v Value, subtype int64, m Mapper) Value {
	if subtype == 3 {
		return macValue(v, m)
	}
	return text(v, m.FreeText)
}
