package unraid

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// Wire types: the GraphQL answers, only the fields the parser reads (the
// fixture scrubber re-encodes captures through these). Shaped after the
// Unraid API's generated schema (api/generated-schema.graphql); not yet checked
// against a real server (decision 0026).

// Response is one GraphQL answer: data plus any errors (a partial answer has both).
type Response[T any] struct {
	Data   *T         `json:"data"`
	Errors []GQLError `json:"errors,omitempty"`
}

// GQLError is one entry of a GraphQL answer's errors.
type GQLError struct {
	Message string   `json:"message"`
	Path    []string `json:"path,omitempty"`
}

// num reads the schema's BigInt / Int / Float: a JSON number, a numeric
// string, null, or "NaN" (a spun-down disk's temperature). Unset is NaN.
type num struct {
	v  float64
	ok bool
}

func (n *num) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		*n = num{}
		return nil
	}
	*n = num{v: f, ok: true}
	return nil
}

func (n num) MarshalJSON() ([]byte, error) {
	if !n.ok {
		return []byte("null"), nil
	}
	return json.Marshal(n.v)
}

// Info is `info { os system versions }`.
type Info struct {
	Info struct {
		OS struct {
			Hostname string `json:"hostname" scrub:"host"`
			Release  string `json:"release,omitempty"`
		} `json:"os"`
		System struct {
			Manufacturer string `json:"manufacturer,omitempty"`
			Model        string `json:"model,omitempty"`
			Serial       string `json:"serial,omitempty" scrub:"serial"`
		} `json:"system"`
		Versions *struct {
			Core struct {
				Unraid string `json:"unraid,omitempty"`
			} `json:"core"`
		} `json:"versions,omitempty"`
	} `json:"info"`
}

// Network is `info { networkInterfaces }`.
type Network struct {
	Info struct {
		NetworkInterfaces []wireIface `json:"networkInterfaces"`
	} `json:"info"`
}

type wireIface struct {
	Name       string `json:"name"`
	MACAddress string `json:"macAddress,omitempty"`
	Operstate  string `json:"operstate,omitempty"` // up | down | unknown
	Speed      num    `json:"speed"`               // Mbps
	Virtual    bool   `json:"virtual,omitempty"`
	IPAddress  string `json:"ipAddress,omitempty"`
	Netmask    string `json:"netmask,omitempty"` // 255.255.255.0
}

// Docker is `docker { containers }`.
type Docker struct {
	Docker *struct {
		Containers []wireContainer `json:"containers"`
	} `json:"docker"`
}

type wireContainer struct {
	ID        string   `json:"id"`
	Names     []string `json:"names"` // "/plex"
	Image     string   `json:"image"`
	State     string   `json:"state"` // RUNNING | PAUSED | EXITED
	Status    string   `json:"status,omitempty"`
	AutoStart bool     `json:"autoStart,omitempty"`
	Ports     []struct {
		IP          string `json:"ip,omitempty"`
		PrivatePort int    `json:"privatePort,omitempty"`
		PublicPort  int    `json:"publicPort,omitempty"`
		Type        string `json:"type"` // TCP | UDP
	} `json:"ports"`
	// NetworkSettings is Docker's own JSON: {"Networks": {"br0": {"IPAddress", "MacAddress"}}}.
	NetworkSettings *struct {
		Networks map[string]struct {
			IPAddress  string `json:"IPAddress,omitempty"`
			MacAddress string `json:"MacAddress,omitempty"`
		} `json:"Networks,omitempty"`
	} `json:"networkSettings,omitempty"`
	HostConfig *struct {
		NetworkMode string `json:"networkMode"`
	} `json:"hostConfig,omitempty"`
	WebUIURL string `json:"webUiUrl,omitempty"`
}

// VMs is `vms { domains }`.
type VMs struct {
	VMs *struct {
		Domains []struct {
			ID    string `json:"id"` // "<server>:<uuid>"
			Name  string `json:"name"`
			State string `json:"state"` // RUNNING | IDLE | PAUSED | SHUTDOWN | SHUTOFF | CRASHED | PMSUSPENDED | NOSTATE
		} `json:"domains"`
	} `json:"vms"`
}

// Array is `array { … }`.
type Array struct {
	Array struct {
		State    string `json:"state"` // STARTED | STOPPED | …
		Capacity struct {
			Kilobytes struct {
				Free  num `json:"free"`
				Used  num `json:"used"`
				Total num `json:"total"`
			} `json:"kilobytes"`
		} `json:"capacity"`
		Boot     *wireArrayDisk  `json:"boot,omitempty"`
		Parities []wireArrayDisk `json:"parities"`
		Disks    []wireArrayDisk `json:"disks"`
		Caches   []wireArrayDisk `json:"caches"`
	} `json:"array"`
}

type wireArrayDisk struct {
	Name      string `json:"name,omitempty"`   // parity, disk1, cache, cache2
	Device    string `json:"device,omitempty"` // sdb, nvme0n1
	Size      num    `json:"size"`             // KB
	Status    string `json:"status,omitempty"` // DISK_OK | DISK_DSBL | …
	Temp      num    `json:"temp"`             // °C, NaN when spun down
	NumErrors num    `json:"numErrors"`
	FSSize    num    `json:"fsSize"` // KB
	FSUsed    num    `json:"fsUsed"` // KB
	FSType    string `json:"fsType,omitempty"`
	Type      string `json:"type"` // DATA | PARITY | BOOT | FLASH | CACHE
	Spinning  *bool  `json:"isSpinning,omitempty"`
}

// Disks is `disks { … }`: every physical disk.
type Disks struct {
	Disks []struct {
		Device      string `json:"device"` // /dev/sdb
		Name        string `json:"name,omitempty"`
		Vendor      string `json:"vendor,omitempty"`
		Size        num    `json:"size"` // bytes
		Serial      string `json:"serialNum,omitempty" scrub:"serial"`
		Interface   string `json:"interfaceType,omitempty"` // SAS | SATA | USB | PCIE
		SmartStatus string `json:"smartStatus,omitempty"`   // OK | UNKNOWN
		Temperature num    `json:"temperature"`
	} `json:"disks"`
}

// Shares is `shares { … }`.
type Shares struct {
	Shares []struct {
		Name  string `json:"name"`
		Free  num    `json:"free"` // KB
		Used  num    `json:"used"`
		Cache *bool  `json:"cache,omitempty"`
	} `json:"shares"`
}

// Parity is `parityHistory { … }`, newest first.
type Parity struct {
	ParityHistory []struct {
		Date     string `json:"date,omitempty"`
		Duration num    `json:"duration"` // seconds
		Status   string `json:"status"`   // NEVER_RUN | RUNNING | PAUSED | COMPLETED | CANCELLED | FAILED
		Errors   num    `json:"errors"`
	} `json:"parityHistory"`
}

// WireType is the type each raw file decodes into (fixture scrubbing).
func WireType(file string) any {
	switch file {
	case FileInfo:
		return &Response[Info]{}
	case FileNetwork:
		return &Response[Network]{}
	case FileDocker:
		return &Response[Docker]{}
	case FileVMs:
		return &Response[VMs]{}
	case FileArray:
		return &Response[Array]{}
	case FileDisks:
		return &Response[Disks]{}
	case FileShares:
		return &Response[Shares]{}
	case FileParity:
		return &Response[Parity]{}
	}
	return nil
}
