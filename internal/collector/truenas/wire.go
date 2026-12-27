package truenas

import (
	"encoding/json"
	"strings"
)

// Wire types: the JSON-RPC result payloads, only the fields the parser reads
// (the fixture scrubber re-encodes captures through these). Verified against
// TrueNAS 25.10.3 (API v25.10.2).

// Versions is GET /api/versions (anonymous): the JSON-RPC API versions served.
type Versions []string

// SystemInfo is system.info.
type SystemInfo struct {
	Version      string `json:"version"`
	Hostname     string `json:"hostname" scrub:"host"`
	Manufacturer string `json:"system_manufacturer,omitempty"`
	Product      string `json:"system_product,omitempty"`
	Serial       string `json:"system_serial,omitempty" scrub:"serial"`
	// What it has and how long it runs (decision 0156). How much memory is in use isn't in this answer.
	PhysMem int64     `json:"physmem,omitempty"`
	Cores   int       `json:"cores,omitempty"`
	Load    []float64 `json:"loadavg,omitempty"`
	Uptime  float64   `json:"uptime_seconds,omitempty"`
}

// Interfaces is interface.query.
type Interfaces []wireIface

type wireIface struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"` // PHYSICAL | LINK_AGGREGATION | VLAN | BRIDGE
	LagPorts []string `json:"lag_ports,omitempty"`
	LagProto string   `json:"lag_protocol,omitempty"`
	VLANTag  int      `json:"vlan_tag,omitempty"`
	VLANOf   string   `json:"vlan_parent_interface,omitempty"`
	Bridge   []string `json:"bridge_members,omitempty"`
	State    struct {
		LinkState string      `json:"link_state"`
		MediaSub  string      `json:"active_media_subtype,omitempty"` // "10000Mb/s Direct Attach Copper"
		LinkAddr  string      `json:"link_address,omitempty"`
		PermAddr  string      `json:"permanent_link_address,omitempty"`
		Aliases   []wireAlias `json:"aliases,omitempty"` // the addresses in use now
		MTU       int         `json:"mtu,omitempty"`
	} `json:"state"`
}

type wireAlias struct {
	Type    string `json:"type"` // INET | INET6
	Address string `json:"address"`
	Netmask int    `json:"netmask"`
}

// Pools is pool.query; BootPool is boot.get_state (the same shape).
type Pools []wirePool

// BootPool is boot.get_state.
type BootPool = wirePool

type wirePool struct {
	Name         string    `json:"name"`
	Status       string    `json:"status"` // ONLINE | DEGRADED | FAULTED …
	Healthy      bool      `json:"healthy"`
	Warning      bool      `json:"warning"`
	StatusDetail *string   `json:"status_detail"`
	Size         int64     `json:"size"`
	Allocated    int64     `json:"allocated"`
	Free         int64     `json:"free"`
	Scan         *wireScan `json:"scan"`
	Topology     struct {
		Data    []wireVdev `json:"data"`
		Log     []wireVdev `json:"log,omitempty"`
		Cache   []wireVdev `json:"cache,omitempty"`
		Spare   []wireVdev `json:"spare,omitempty"`
		Special []wireVdev `json:"special,omitempty"`
		Dedup   []wireVdev `json:"dedup,omitempty"`
	} `json:"topology"`
}

type wireScan struct {
	Function string   `json:"function"` // SCRUB | RESILVER
	State    string   `json:"state"`    // SCANNING | FINISHED | CANCELED
	Start    *msDate  `json:"start_time"`
	End      *msDate  `json:"end_time"`
	Percent  *float64 `json:"percentage"`
	Errors   int      `json:"errors"`
}

// msDate is {"$date": <ms since epoch>}.
type msDate struct {
	Ms int64 `json:"$date"`
}

type wireVdev struct {
	Type   string `json:"type"` // DISK | MIRROR | RAIDZ1 | RAIDZ2 …
	Status string `json:"status"`
	Disk   string `json:"disk,omitempty"` // sdX for a DISK leaf; null when the disk is gone
	Stats  *struct {
		Read     int `json:"read_errors"`
		Write    int `json:"write_errors"`
		Checksum int `json:"checksum_errors"`
	} `json:"stats,omitempty"`
	Children []wireVdev `json:"children,omitempty"`
}

// Disks is disk.query.
type Disks []struct {
	Name   string `json:"name"`
	Serial string `json:"serial,omitempty" scrub:"serial"`
	Model  string `json:"model,omitempty"`
	Type   string `json:"type,omitempty"` // HDD | SSD
	Size   int64  `json:"size,omitempty"`
	Pool   string `json:"pool,omitempty"`
}

// Temperatures is disk.temperatures: disk name → °C (null when unknown).
type Temperatures map[string]*float64

// Alerts is alert.list, reduced to the disk-related alerts the parser reads
// (SMART*, DiskTemperatureTooHot). Others carry free text (addresses,
// update notes) and are dropped on decoding.
type Alerts []wireAlert

type wireAlert struct {
	Klass     string `json:"klass"`
	Level     string `json:"level"` // INFO | NOTICE | WARNING | ERROR | CRITICAL | ALERT | EMERGENCY
	Formatted string `json:"formatted"`
	Dismissed bool   `json:"dismissed"`
}

// diskAlert: an alert class about one disk.
func diskAlert(klass string) bool {
	return strings.HasPrefix(klass, "SMART") || strings.HasPrefix(klass, "DiskTemperature")
}

// UnmarshalJSON keeps only disk alerts.
func (a *Alerts) UnmarshalJSON(b []byte) error {
	var all []wireAlert
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	*a = (*a)[:0]
	for _, x := range all {
		if diskAlert(x.Klass) {
			*a = append(*a, x)
		}
	}
	if *a == nil {
		*a = Alerts{}
	}
	return nil
}

// WireType returns a pointer to the wire type for a raw file, or nil if the
// parser doesn't read it. Used by the fixture scrubber.
func WireType(file string) any {
	switch file {
	case FileVersions:
		return &Versions{}
	case FileSystemInfo:
		return &SystemInfo{}
	case FileInterfaces:
		return &Interfaces{}
	case FilePools:
		return &Pools{}
	case FileBootPool:
		return &BootPool{}
	case FileDisks:
		return &Disks{}
	case FileTemps:
		return &Temperatures{}
	case FileAlerts:
		return &Alerts{}
	case FileReplication:
		return &Replications{}
	case FileCloudSync:
		return &CloudSyncs{}
	case FileRsync:
		return &Rsyncs{}
	case FileSnapTasks:
		return &SnapTasks{}
	case FileDatasets:
		return &Datasets{}
	case FileUpdate:
		return &UpdateStatus{}
	case FileApps:
		return &Apps{}
	}
	return nil
}
