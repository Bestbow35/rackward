package snmp

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// netSNMP is the agent of Linux and the BSDs: a server, a NAS, or a VM.
const netSNMP = "net-snmp"

// enterprises maps IANA private enterprise numbers (sysObjectID
// 1.3.6.1.4.1.<n>…) to a vendor name. Only used when ENTITY-MIB names none.
var enterprises = map[int]string{
	9:     "Cisco",
	11:    "HPE",
	171:   "D-Link",
	2011:  "Huawei",
	2636:  "Juniper",
	4413:  "Broadcom", // FASTPATH-based switches of several brands
	4526:  "Netgear",
	8072:  netSNMP,
	11863: "TP-Link",
	12356: "Fortinet",
	14179: "Cisco", // Airespace, whose controllers Cisco sells
	14823: "Aruba",
	14988: "MikroTik",
	25506: "H3C",
	27975: "Centec",
	41112: "Ubiquiti",
}

func vendorOf(oid string) string {
	rest, ok := strings.CutPrefix(oid, ".1.3.6.1.4.1.")
	if !ok {
		return ""
	}
	n, err := strconv.Atoi(strings.SplitN(rest, ".", 2)[0])
	if err != nil {
		return ""
	}
	return enterprises[n]
}

// quirks are vendor facts the standard MIBs don't carry. Each one is keyed by
// what the agent itself says (sysObjectID / sysDescr), never by a device's
// name or address.
type quirks struct {
	vendor string
	// labelNames: ifName/ifDescr are user labels, not port names. Ports are
	// then named Port<ifIndex>, like that vendor's other collector, and the
	// text goes to Label (display only, never evidence).
	labelNames bool
	sfp        map[int]bool // ifIndex of SFP cages (vendor optical table)
	swos       bool
	routeros   bool
	esxi       bool    // VMware ESXi (esxi.go)
	cisco      bool    // cisco.go, ciscowifi.go
	edgeos     bool    // Ubiquiti EdgeRouter (edgeosKind)
	linux      bool    // net-snmp, the agent of Linux and the BSDs (linuxKind)
	forti      bool    // FortiSwitch (fortinet.go)
	centec     *centec // a Centec switch (centec.go); nil = not one
}

func quirksFor(w Walk) quirks {
	q := quirks{sfp: map[int]bool{}}
	oid, descr := w[sysObjectID].Str, w.Text(sysDescr)
	if oid == mikrotikEnterprise || strings.HasPrefix(oid, mikrotikEnterprise+".") {
		q.vendor = "MikroTik"
		// SwitchOS: sysObjectID …14988.2, sysDescr "<board> SwOS v<ver>"; its
		// IF-MIB names are the port labels typed in the web UI (decision 0017).
		q.swos = oid == mikrotikEnterprise+".2" || strings.Contains(descr, " SwOS")
		q.routeros = !q.swos && strings.HasPrefix(descr, "RouterOS")
		q.labelNames = q.swos
		for k := range w.Column(mtxrOpticalName) {
			if n := atoi(k); n > 0 {
				q.sfp[n] = true
			}
		}
	}
	// ESXi: keyed on sysObjectID …6876.4.1 (vmwESX), as MikroTik is on its
	// enterprise; sysDescr ("VMware ESXi <ver> build-<n> …") only fills the
	// version when VMWARE-SYSTEM-MIB is missing.
	q.esxi = oid == esxiObjectID
	q.cisco = isCisco(oid)
	q.edgeos = strings.HasPrefix(descr, "EdgeOS ")
	q.linux = vendorOf(oid) == netSNMP && !q.edgeos
	q.forti = strings.HasPrefix(oid+".", fortiSwitch+".")
	q.centec = centecSwitch(w)
	return q
}

// edgeosKind: EdgeOS calls everything Ethernet in IF-MIB, its switch, VLANs and
// internal interfaces (itf0) too. Only eth<n> is a port.
func edgeosKind(name string) model.InterfaceKind {
	switch {
	case strings.Contains(name, "."):
		return model.IfVLAN
	case strings.HasPrefix(name, "eth"):
		return model.IfEthernet
	case strings.HasPrefix(name, "switch"), strings.HasPrefix(name, "br"):
		return model.IfBridge
	case strings.HasPrefix(name, "bond"):
		return model.IfBond
	}
	return model.IfVirtual
}

var (
	linuxBridge  = regexp.MustCompile(`^(?:br|bridge|vmbr|virbr|docker|switch)\d+$|^br-`)
	linuxBond    = regexp.MustCompile(`^(?:bond|lagg)\d+$`)
	linuxVirtual = regexp.MustCompile(`^(?:dummy|ifb|tap|tun|wg)\d+$|^veth`)
)

// linuxKind: net-snmp calls a bridge, a VLAN and a dummy interface Ethernet too
// (a UniFi gateway: 13 "ports" for 7 sockets). The operating system's own names
// say which they are; a name that says nothing stays a port.
func linuxKind(name string, exists func(string) bool) model.InterfaceKind {
	if i := strings.LastIndexByte(name, '.'); i > 0 && digits(name[i+1:]) && exists(name[:i]) {
		return model.IfVLAN
	}
	switch {
	case linuxBridge.MatchString(name):
		return model.IfBridge
	case linuxBond.MatchString(name):
		return model.IfBond
	case linuxVirtual.MatchString(name):
		return model.IfVirtual
	}
	return model.IfEthernet
}

// device applies vendor facts to the device record.
func (q quirks) device(w Walk, d *model.Device, descr string) {
	if q.esxi {
		esxiDevice(w, d, descr)
		return
	}
	if q.cisco {
		ciscoDevice(w, d, descr)
		return
	}
	if q.centec != nil {
		q.centec.device(d)
		return
	}
	if q.edgeos { // "EdgeOS v3.0.1.<build>.<date>.<time>"; its ENTITY-MIB has another version
		d.OS, d.OSVersion = "EdgeOS", ""
		if p := strings.Split(strings.TrimPrefix(firstLine(descr), "EdgeOS v"), "."); len(p) > 3 {
			d.OSVersion = strings.Join(p[:len(p)-3], ".")
		}
		return
	}
	if q.vendor == "" {
		if d.Model == "" && d.OS == "" {
			d.OS = firstLine(descr)
		}
		return
	}
	if d.Vendor == "" || q.vendor == "MikroTik" {
		d.Vendor = q.vendor
	}
	if s := strings.TrimSpace(w.Text(mtxrSerialNumber)); s != "" && d.Serial == "" {
		d.Serial = s
	}
	switch {
	case q.swos:
		d.OS = "SwOS"
		board, ver, _ := strings.Cut(descr, " SwOS")
		if d.Model == "" {
			d.Model = strings.TrimSpace(board)
		}
		if s := strings.TrimSpace(w.Text(mtxrFirmwareVer)); s != "" {
			d.OSVersion = s
		} else if v := strings.TrimPrefix(strings.TrimSpace(ver), "v"); v != "" {
			d.OSVersion = v
		}
	case q.routeros:
		d.OS = "RouterOS"
		if s := strings.TrimSpace(w.Text(mtxrBoardName)); s != "" && d.Model == "" {
			d.Model = s
		} else if d.Model == "" {
			d.Model = strings.TrimSpace(strings.TrimPrefix(descr, "RouterOS"))
		}
	}
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) > 120 {
		s = s[:120]
	}
	return strings.TrimSpace(s)
}
