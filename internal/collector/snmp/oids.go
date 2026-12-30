package snmp

// OIDs read, by MIB. Only these subtrees are walked (each one column or a
// few scalars), so a read is a few dozen small requests; the scrubber keeps
// nothing else either.
const (
	// SNMPv2-MIB system group.
	sysDescr     = ".1.3.6.1.2.1.1.1.0"
	sysObjectID  = ".1.3.6.1.2.1.1.2.0"
	sysContact   = ".1.3.6.1.2.1.1.4.0"
	sysName      = ".1.3.6.1.2.1.1.5.0"
	sysLocation  = ".1.3.6.1.2.1.1.6.0"
	sysServices  = ".1.3.6.1.2.1.1.7.0"
	systemPrefix = ".1.3.6.1.2.1.1"

	// IF-MIB ifTable / ifXTable columns (index = ifIndex).
	ifDescr       = ".1.3.6.1.2.1.2.2.1.2"
	ifType        = ".1.3.6.1.2.1.2.2.1.3"
	ifSpeed       = ".1.3.6.1.2.1.2.2.1.5"
	ifPhysAddress = ".1.3.6.1.2.1.2.2.1.6"
	ifAdminStatus = ".1.3.6.1.2.1.2.2.1.7"
	ifOperStatus  = ".1.3.6.1.2.1.2.2.1.8"
	ifName        = ".1.3.6.1.2.1.31.1.1.1.1"
	ifHighSpeed   = ".1.3.6.1.2.1.31.1.1.1.15"
	ifHCInOctets  = ".1.3.6.1.2.1.31.1.1.1.6" // bytes; read from a FortiSwitch only (fortinet.go)
	ifHCOutOctets = ".1.3.6.1.2.1.31.1.1.1.10"
	ifAlias       = ".1.3.6.1.2.1.31.1.1.1.18"

	// IF-MIB ifStackTable (index = higher-layer ifIndex . lower-layer ifIndex):
	// which port a logical interface sits on (stack.go).
	ifStackStatus = ".1.3.6.1.2.1.31.1.2.1.3"

	// IP-MIB ipAddrTable (index = the address).
	ipAdEntIfIndex = ".1.3.6.1.2.1.4.20.1.2"
	ipAdEntNetMask = ".1.3.6.1.2.1.4.20.1.3"

	// IP-MIB ipNetToMediaTable, the ARP table (index = ifIndex . address), and
	// the interface of the default route (ipRouteIfIndex.0.0.0.0): decision 0181.
	ipNetToMediaPhysAddress = ".1.3.6.1.2.1.4.22.1.2"
	ipNetToMediaType        = ".1.3.6.1.2.1.4.22.1.4"
	ipRouteDefaultIf        = ".1.3.6.1.2.1.4.21.1.2.0.0.0.0"

	// BRIDGE-MIB.
	dot1dBaseBridgeAddress = ".1.3.6.1.2.1.17.1.1.0"
	dot1dBasePort          = ".1.3.6.1.2.1.17.1.4.1.1" // read from a FortiSwitch only: its index is a row number
	dot1dBasePortIfIndex   = ".1.3.6.1.2.1.17.1.4.1.2" // index = bridge port
	dot1dTpFdbAddress      = ".1.3.6.1.2.1.17.4.3.1.1" // read from a FortiSwitch only: its index is a row number
	dot1dTpFdbPort         = ".1.3.6.1.2.1.17.4.3.1.2" // index = MAC (6 arcs)
	dot1dTpFdbStatus       = ".1.3.6.1.2.1.17.4.3.1.3"

	// Q-BRIDGE-MIB.
	dot1qTpFdbPort               = ".1.3.6.1.2.1.17.7.1.2.2.1.2" // index = fdbId + MAC
	dot1qTpFdbStatus             = ".1.3.6.1.2.1.17.7.1.2.2.1.3"
	dot1qVlanFdbID               = ".1.3.6.1.2.1.17.7.1.4.2.1.3" // index = timeMark + VLAN
	dot1qVlanStaticEgressPorts   = ".1.3.6.1.2.1.17.7.1.4.3.1.2" // index = VLAN; bitmap of bridge ports
	dot1qVlanStaticUntaggedPorts = ".1.3.6.1.2.1.17.7.1.4.3.1.4"
	dot1qPvid                    = ".1.3.6.1.2.1.17.7.1.4.5.1.1" // index = bridge port

	// LLDP-MIB (IEEE 802.1AB-2005).
	lldpLocChassisIDSubtype = ".1.0.8802.1.1.2.1.3.1.0"
	lldpLocChassisID        = ".1.0.8802.1.1.2.1.3.2.0"
	lldpLocSysName          = ".1.0.8802.1.1.2.1.3.3.0"
	lldpLocPortIDSubtype    = ".1.0.8802.1.1.2.1.3.7.1.2" // index = local port number
	lldpLocPortID           = ".1.0.8802.1.1.2.1.3.7.1.3"
	lldpLocPortDesc         = ".1.0.8802.1.1.2.1.3.7.1.4"
	lldpRemChassisIDSubtype = ".1.0.8802.1.1.2.1.4.1.1.4" // index = timeMark.localPort.remIndex
	lldpRemChassisID        = ".1.0.8802.1.1.2.1.4.1.1.5"
	lldpRemPortIDSubtype    = ".1.0.8802.1.1.2.1.4.1.1.6"
	lldpRemPortID           = ".1.0.8802.1.1.2.1.4.1.1.7"
	lldpRemPortDesc         = ".1.0.8802.1.1.2.1.4.1.1.8"
	lldpRemSysName          = ".1.0.8802.1.1.2.1.4.1.1.9"
	lldpRemManAddrIfSubtype = ".1.0.8802.1.1.2.1.4.2.1.3" // index = rem index + addr subtype + length + address (remManAddr)

	// ENTITY-MIB entPhysicalTable.
	entPhysicalContainedIn = ".1.3.6.1.2.1.47.1.1.1.1.4"
	entPhysicalClass       = ".1.3.6.1.2.1.47.1.1.1.1.5"
	entPhysicalSoftwareRev = ".1.3.6.1.2.1.47.1.1.1.1.10"
	entPhysicalSerialNum   = ".1.3.6.1.2.1.47.1.1.1.1.11"
	entPhysicalMfgName     = ".1.3.6.1.2.1.47.1.1.1.1.12"
	entPhysicalModelName   = ".1.3.6.1.2.1.47.1.1.1.1.13"

	// IEEE8023-LAG-MIB dot3adAggPortTable (index = member ifIndex).
	dot3adAggPortPartnerOperSystemID = ".1.2.840.10006.300.43.1.2.1.1.9"
	dot3adAggPortAttachedAggID       = ".1.2.840.10006.300.43.1.2.1.1.13"
	dot3adAggPortPartnerOperPort     = ".1.2.840.10006.300.43.1.2.1.1.17"

	// MIKROTIK-MIB (read only from MikroTik agents).
	mikrotikEnterprise = ".1.3.6.1.4.1.14988"
	mtxrSerialNumber   = ".1.3.6.1.4.1.14988.1.1.7.3.0"
	mtxrFirmwareVer    = ".1.3.6.1.4.1.14988.1.1.7.4.0"
	mtxrBoardName      = ".1.3.6.1.4.1.14988.1.1.7.8.0"
	mtxrOpticalName    = ".1.3.6.1.4.1.14988.1.1.19.1.1.2" // index = ifIndex of an SFP cage

	// VMware ESXi (read only from VMware agents). VMWARE-SYSTEM-MIB scalars.
	vmwareEnterprise = ".1.3.6.1.4.1.6876"
	esxiObjectID     = ".1.3.6.1.4.1.6876.4.1" // sysObjectID of an ESXi host (vmwESX)
	vmwProdName      = ".1.3.6.1.4.1.6876.1.1.0"
	vmwProdVersion   = ".1.3.6.1.4.1.6876.1.2.0"
	vmwProdBuild     = ".1.3.6.1.4.1.6876.1.4.0"
	vmwProdUpdate    = ".1.3.6.1.4.1.6876.1.5.0"
	// VMWARE-VMINFO-MIB vmwVmTable (index = the host's VM ID).
	vmwVmDisplayName = ".1.3.6.1.4.1.6876.2.1.1.2"
	vmwVmGuestOS     = ".1.3.6.1.4.1.6876.2.1.1.4"
	vmwVmState       = ".1.3.6.1.4.1.6876.2.1.1.6"
	// vmwVmNetTable (index = VM ID + NIC index).
	vmwVmNetName      = ".1.3.6.1.4.1.6876.2.4.1.3"
	vmwVmNetNetwork   = ".1.3.6.1.4.1.6876.2.4.1.4" // the port group
	vmwVmNetConnected = ".1.3.6.1.4.1.6876.2.4.1.6"
	vmwVmMAC          = ".1.3.6.1.4.1.6876.2.4.1.7"

	// Fortinet FortiSwitch (read only from FortiSwitches, not from a FortiGate).
	fortiSwitch = ".1.3.6.1.4.1.12356.106"
	fswTrunks   = ".1.3.6.1.4.1.12356.106.3.1.0" // every trunk with its ports, as one text (fortinet.go)

	// Centec (centec.go): only recognised by these. What its own MIB adds, the standard ones say too.
	centecEnterprise = ".1.3.6.1.4.1.27975"
	centecV530       = ".1.3.6.1.4.1.27975.99.5301" // sysObjectID of a V530

	// HOST-RESOURCES-MIB hrStorageTable (index = hrStorageIndex). Read as
	// health, only from VMware agents (their VMFS / NFS volumes).
	hrStorageType            = ".1.3.6.1.2.1.25.2.3.1.2"
	hrStorageDescr           = ".1.3.6.1.2.1.25.2.3.1.3"
	hrStorageAllocationUnits = ".1.3.6.1.2.1.25.2.3.1.4"
	hrStorageSize            = ".1.3.6.1.2.1.25.2.3.1.5"
	hrStorageUsed            = ".1.3.6.1.2.1.25.2.3.1.6"
	hrStorageFixedDisk       = ".1.3.6.1.2.1.25.2.1.4"
	hrStorageNetworkDisk     = ".1.3.6.1.2.1.25.2.1.10"
)

// walkRoots are read in this order. The system group comes first: it proves
// the agent answers (and with which identity) before anything else is asked.
var walkRoots = []string{
	sysDescr, sysObjectID, sysContact, sysName, sysLocation, sysServices,
	ifDescr, ifType, ifSpeed, ifPhysAddress, ifAdminStatus, ifOperStatus,
	ifName, ifHighSpeed, ifAlias, ifStackStatus,
	ipAdEntIfIndex, ipAdEntNetMask,
	dot1dBaseBridgeAddress, dot1dBasePortIfIndex, dot1dTpFdbPort, dot1dTpFdbStatus,
	dot1qTpFdbPort, dot1qTpFdbStatus, dot1qVlanFdbID, dot1qVlanStaticEgressPorts,
	dot1qVlanStaticUntaggedPorts, dot1qPvid,
	lldpLocChassisIDSubtype, lldpLocChassisID, lldpLocSysName,
	lldpLocPortIDSubtype, lldpLocPortID, lldpLocPortDesc,
	lldpRemChassisIDSubtype, lldpRemChassisID, lldpRemPortIDSubtype, lldpRemPortID,
	lldpRemPortDesc, lldpRemSysName, lldpRemManAddrIfSubtype,
	entPhysicalContainedIn, entPhysicalClass, entPhysicalSoftwareRev, entPhysicalSerialNum,
	entPhysicalMfgName, entPhysicalModelName,
	dot3adAggPortPartnerOperSystemID, dot3adAggPortAttachedAggID, dot3adAggPortPartnerOperPort,
}

// arpRoots are read after walkRoots; an agent that chokes on them still gives the rest.
var arpRoots = []string{ipRouteDefaultIf, ipNetToMediaPhysAddress, ipNetToMediaType}

// vendorRoots are read only when sysObjectID is under the vendor's tree.
var vendorRoots = map[string][]string{
	mikrotikEnterprise: {mtxrSerialNumber, mtxrFirmwareVer, mtxrBoardName, mtxrOpticalName},
	vmwareEnterprise: {vmwProdName, vmwProdVersion, vmwProdBuild, vmwProdUpdate,
		vmwVmDisplayName, vmwVmGuestOS, vmwVmState,
		vmwVmNetName, vmwVmNetNetwork, vmwVmNetConnected, vmwVmMAC},
	fortiSwitch: {fswTrunks, ifHCInOctets, ifHCOutOctets, dot1dBasePort, dot1dTpFdbAddress},
}

// vendorHealthRoots are read like vendorRoots, but only when health is due
// (collector.HealthDue), like every collector's disks and storage.
var vendorHealthRoots = map[string][]string{
	vmwareEnterprise: {hrStorageType, hrStorageDescr, hrStorageAllocationUnits, hrStorageSize, hrStorageUsed},
}

// walkRoot is the subtree to walk for a scalar or column: a scalar's ".0"
// instance is dropped so the walk starts just before it.
func walkRoot(oid string) string {
	if len(oid) > 2 && oid[len(oid)-2:] == ".0" {
		return oid[:len(oid)-2]
	}
	return oid
}

// allowed reports whether oid is in a subtree the collector reads (the
// scrubber drops everything else).
func allowed(oid string) bool {
	in := func(root string) bool {
		r := walkRoot(root)
		return oid == root || len(oid) > len(r) && oid[:len(r)] == r && oid[len(r)] == '.'
	}
	for _, r := range walkRoots {
		if in(r) {
			return true
		}
	}
	for _, m := range []map[string][]string{vendorRoots, vendorHealthRoots} {
		for _, rs := range m {
			for _, r := range rs {
				if in(r) {
					return true
				}
			}
		}
	}
	for _, rs := range [][]string{arpRoots, powerRoots, ciscoRoots, {bsnAPName}, controllerRoots, dot11Roots} {
		for _, r := range rs {
			if in(r) {
				return true
			}
		}
	}
	return false
}
