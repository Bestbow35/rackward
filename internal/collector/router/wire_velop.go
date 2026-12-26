package router

// VelopWireType returns the type a Velop raw file is decoded into (Fetch
// re-encodes the answers through them, so what isn't named here, like the
// parental controls, is never kept), or nil.
func VelopWireType(file string) any {
	switch file {
	case VelopInfo:
		return &velopInfo{}
	case VelopDevices:
		return &velopDevices{}
	case VelopBackhaul:
		return &velopBackhaul{}
	case VelopWiFi:
		return &velopWiFi{}
	case VelopWAN:
		return &velopWAN{}
	case VelopLAN:
		return &velopLAN{}
	case VelopLeases:
		return &velopLeases{}
	case VelopFirmware:
		return &velopFirmware{}
	}
	return nil
}

// velopInfo is core/GetDeviceInfo: the node that answered, and which
// services (with their versions) its firmware offers. No login.
type velopInfo struct {
	Manufacturer string   `json:"manufacturer,omitempty"`
	ModelNumber  string   `json:"modelNumber,omitempty"`
	Firmware     string   `json:"firmwareVersion,omitempty"`
	Services     []string `json:"services,omitempty"`
}

// velopDevices is devicelist/GetDevices3: the nodes (nodeType set) and
// everything the mesh knows.
type velopDevices struct {
	Devices []velopDevice `json:"devices"`
}

type velopDevice struct {
	ID       string `json:"deviceID" scrub:"guid"`
	NodeType string `json:"nodeType,omitempty"` // Master | Slave; none = not a node
	Name     string `json:"friendlyName,omitempty" scrub:"name"`
	Model    struct {
		Manufacturer string `json:"manufacturer,omitempty"`
		Number       string `json:"modelNumber,omitempty"`
	} `json:"model"`
	Unit struct {
		Serial   string `json:"serialNumber,omitempty" scrub:"serial"`
		Firmware string `json:"firmwareVersion,omitempty"`
	} `json:"unit"`
	Interfaces  []velopIface `json:"knownInterfaces,omitempty"`
	Connections []velopConn  `json:"connections,omitempty"` // none = offline
	Properties  []velopProp  `json:"properties,omitempty"`  // only userDeviceName is kept
}

type velopIface struct {
	MAC  string `json:"macAddress"`
	Type string `json:"interfaceType,omitempty"` // Wired | Wireless | Unknown
	Band string `json:"band,omitempty"`
}

type velopConn struct {
	MAC    string `json:"macAddress"`
	IP     string `json:"ipAddress,omitempty"`
	Parent string `json:"parentDeviceID,omitempty" scrub:"guid"` // the node it's on
	Guest  bool   `json:"isGuest,omitempty"`
}

type velopProp struct {
	Name  string `json:"name"`
	Value string `json:"value" scrub:"label"`
}

// velopBackhaul is nodes/diagnostics/GetBackhaulInfo: how the other nodes
// reach the mesh.
type velopBackhaul struct {
	Devices []struct {
		ID       string `json:"deviceUUID" scrub:"guid"`
		IP       string `json:"ipAddress,omitempty"`
		ParentIP string `json:"parentIPAddress,omitempty"`
		Type     string `json:"connectionType,omitempty"` // Wired | Wireless
		Wireless struct {
			RSSI int `json:"stationRSSI,omitempty"`
		} `json:"wirelessConnectionInfo"`
	} `json:"backhaulDevices"`
}

// velopWiFi is nodes/networkconnections/GetNodesWirelessNetworkConnections:
// each node's last look at its clients' signals.
type velopWiFi struct {
	Nodes []struct {
		ID          string `json:"deviceID" scrub:"guid"`
		Connections []struct {
			MAC       string `json:"macAddress"`
			Timestamp string `json:"timestamp,omitempty"`
			Wireless  struct {
				Band   string `json:"band,omitempty"` // "2.4GHz" | "5GHz" | "6GHz"
				Signal int    `json:"signalDecibels,omitempty"`
			} `json:"wireless"`
		} `json:"connections"`
	} `json:"nodeWirelessConnections"`
}

// velopWAN is router/GetWANStatus. No login.
type velopWAN struct {
	Type       string `json:"detectedWANType,omitempty"` // "Bridge": another router does the routing
	Status     string `json:"wanStatus,omitempty"`       // Connected, Disconnected, Connecting…
	MAC        string `json:"macAddress,omitempty"`
	Connection struct {
		IP      string `json:"ipAddress,omitempty"`
		Gateway string `json:"gateway,omitempty"`
	} `json:"wanConnection"`
}

// velopLAN is router/GetLANSettings.
type velopLAN struct {
	IP     string `json:"ipAddress"`
	Prefix int    `json:"networkPrefixLength"`
	DHCP   bool   `json:"isDHCPEnabled"`
	Pool   struct {
		First        string `json:"firstClientIPAddress,omitempty"`
		Last         string `json:"lastClientIPAddress,omitempty"`
		Reservations []struct {
			MAC  string `json:"macAddress"`
			IP   string `json:"ipAddress"`
			Name string `json:"description,omitempty" scrub:"label"`
		} `json:"reservations,omitempty"`
	} `json:"dhcpSettings"`
}

// velopLeases is router/GetDHCPClientLeases.
type velopLeases struct {
	Leases []struct {
		IP      string `json:"ipAddress"`
		MAC     string `json:"macAddress"`
		Name    string `json:"hostName,omitempty" scrub:"name"`
		Expires string `json:"expiration,omitempty"`
	} `json:"leases"`
}

// velopFirmware is nodes/firmwareupdate/GetFirmwareUpdateStatus: what each
// node found when it last looked (reading starts no check).
type velopFirmware struct {
	Nodes []struct {
		ID        string `json:"deviceUUID" scrub:"guid"`
		Checked   string `json:"lastSuccessfulCheckTime,omitempty"`
		Available *struct {
			Version string `json:"firmwareVersion"`
		} `json:"availableUpdate,omitempty"`
	} `json:"firmwareUpdateStatus"`
}
