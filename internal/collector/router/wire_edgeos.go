package router

import (
	"bytes"
	"encoding/json"
	"strings"
)

// EdgeOSWireType returns the type an EdgeOS raw file is decoded into (Fetch
// and the fixture scrubber re-encode through it), or nil. Only what Rackward
// reads has a field, so users, keys and passwords in the config are dropped
// as they arrive.
func EdgeOSWireType(file string) any {
	switch file {
	case EdInfo:
		return &edInfo{}
	case EdConfig:
		return &edConfig{}
	case EdSys:
		return &edData[edSys]{}
	case EdRoutes:
		return &edData[[]edRoute]{}
	case EdLeases:
		return &edData[edLeases]{}
	case EdLive:
		return &edLive{}
	case EdARP:
		return &[]edARP{}
	}
	return nil
}

// edARP is a host in the ARP table, as read over SNMP.
type edARP struct {
	IP  string `json:"ip"`
	MAC string `json:"mac"`
}

// edInfo is /api/info, which also answers without a login.
type edInfo struct {
	Model         string `json:"model,omitempty"`      // "ER-X"
	ModelName     string `json:"model_name,omitempty"` // "EdgeRouter X"
	Authenticated bool   `json:"authenticated"`
	Level         string `json:"level,omitempty"` // "operator" | "admin"
}

// edData is an /api/edge/data.json answer.
type edData[T any] struct {
	Success edYes `json:"success"` // "1", 1 or true
	Output  T     `json:"output"`
}

// edSys is data=sys_info.
type edSys struct {
	SWVer  string `json:"sw_ver,omitempty"` // "EdgeRouter.ER-e50.v3.0.1.<build>.<date>.<time>"
	Latest *struct {
		State   string `json:"state,omitempty"` // up-to-date | can-upgrade | downloading | upgrading | reboot-needed
		Version string `json:"version,omitempty"`
	} `json:"fw-latest,omitempty"`
}

// edRoute is one destination of data=routes.
type edRoute struct {
	Prefix string `json:"pfx"`
	Next   []struct {
		Type string `json:"t"` // "S>*": how it was learned, ">" selected, "*" in use
		Via  string `json:"via,omitempty"`
		Intf string `json:"intf,omitempty"`
	} `json:"nh"`
}

// edLeases is data=dhcp_leases: per DHCP server, per address.
type edLeases struct {
	Servers edNamed[edMap[edLease]] `json:"dhcp-server-leases"`
}

type edLease struct {
	Expiration string `json:"expiration,omitempty"` // "2026/12/29 08:15:00", UTC
	MAC        string `json:"mac,omitempty"`
	Hostname   string `json:"client-hostname,omitempty" scrub:"name"`
}

// edLive is the "interfaces" message of the UI's statistics stream.
type edLive struct {
	Interfaces edMap[edLiveIface] `json:"interfaces"`
}

type edLiveIface struct {
	Up    edYes   `json:"up"`
	Link  *edYes  `json:"l1up,omitempty"` // the cable; not every kind of interface says
	Speed flexInt `json:"speed,omitempty"`
	MAC   string  `json:"mac,omitempty"`
	Addrs strList `json:"addresses,omitempty"`
}

// edConfig is /api/edge/get.json: the running configuration. An option that
// is only there ("disable") has null as its value.
type edConfig struct {
	Success edYes `json:"success"`
	Get     struct {
		System struct {
			HostName string `json:"host-name,omitempty" scrub:"host"`
			Gateway  string `json:"gateway-address,omitempty"` // the default gateway, when set on the System tab
		} `json:"system"`
		Interfaces edMap[edMap[edIface]] `json:"interfaces"` // kind → name: ethernet → eth0
		Firewall   struct {
			Group struct {
				Address edNamed[edGroup] `json:"address-group"`
				Network edNamed[edGroup] `json:"network-group"`
				Port    edNamed[edGroup] `json:"port-group"`
			} `json:"group"`
		} `json:"firewall"`
		Protocols struct {
			Static struct {
				Route edMap[struct {
					NextHop edMap[struct{}] `json:"next-hop"`
				}] `json:"route"`
			} `json:"static"`
		} `json:"protocols"`
		PortForward struct {
			WAN  string           `json:"wan-interface,omitempty"`
			Rule edMap[edForward] `json:"rule"`
		} `json:"port-forward"`
		Service struct {
			DHCP struct {
				Disabled string            `json:"disabled,omitempty"`
				Shared   edNamed[edShared] `json:"shared-network-name"`
			} `json:"dhcp-server"`
			NAT struct {
				Rule edMap[edNATRule] `json:"rule"`
			} `json:"nat"`
			UPnP  edThere `json:"upnp,omitempty"`
			UPnP2 edThere `json:"upnp2,omitempty"`
		} `json:"service"`
	} `json:"GET"`
}

type edIface struct {
	Address     strList        `json:"address,omitempty"` // "10.0.0.1/24", "dhcp"
	Description string         `json:"description,omitempty" scrub:"label"`
	Disable     edThere        `json:"disable,omitempty"`
	VIF         edMap[edIface] `json:"vif,omitempty"`   // VLANs by number
	PPPoE       edMap[edIface] `json:"pppoe,omitempty"` // "0" → pppoe0
	SwitchPort  struct {
		Interface edMap[struct{}] `json:"interface,omitempty"`
	} `json:"switch-port"`
	BridgeGroup struct {
		Bridge string `json:"bridge,omitempty"`
	} `json:"bridge-group"`
	BondGroup string `json:"bond-group,omitempty"`
}

type edGroup struct {
	Address strList `json:"address,omitempty"`
	Network strList `json:"network,omitempty"`
	Port    strList `json:"port,omitempty"`
}

type edShared struct {
	Disable edThere         `json:"disable,omitempty"`
	Subnet  edMap[edSubnet] `json:"subnet"` // by CIDR
}

type edSubnet struct {
	Start edMap[struct {
		Stop string `json:"stop"`
	}] `json:"start"`
	Static edHosts `json:"static-mapping"`
}

type edNATRule struct {
	Type        string  `json:"type,omitempty"` // destination | source | masquerade
	Description string  `json:"description,omitempty" scrub:"label"`
	Disable     edThere `json:"disable,omitempty"`
	Exclude     edThere `json:"exclude,omitempty"` // "don't translate this"
	In          string  `json:"inbound-interface,omitempty"`
	Out         string  `json:"outbound-interface,omitempty"`
	Protocol    string  `json:"protocol,omitempty"`
	Source      edMatch `json:"source"`
	Destination edMatch `json:"destination"`
	Inside      struct {
		Address string `json:"address,omitempty"`
		Port    string `json:"port,omitempty"`
	} `json:"inside-address"`
}

type edMatch struct {
	Address string `json:"address,omitempty"`
	Port    string `json:"port,omitempty"`
	Group   struct {
		Address string `json:"address-group,omitempty" scrub:"label"`
		Network string `json:"network-group,omitempty" scrub:"label"`
		Port    string `json:"port-group,omitempty" scrub:"label"`
	} `json:"group"`
}

type edForward struct {
	Description string  `json:"description,omitempty" scrub:"label"`
	Disable     edThere `json:"disable,omitempty"`
	Port        string  `json:"original-port,omitempty"`
	Protocol    string  `json:"protocol,omitempty"` // tcp | udp | tcp_udp
	To          struct {
		Address string `json:"address,omitempty"`
		Port    string `json:"port,omitempty"`
	} `json:"forward-to"`
}

// edDecode reads an EdgeOS answer into v. A part with nothing in it can be ""
// where an object is expected: it is read as null, which fits every type here.
func edDecode(b []byte, v any) error {
	var x any
	if err := json.Unmarshal(b, &x); err != nil {
		return err
	}
	b, err := json.Marshal(edNull(x))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func edNull(x any) any {
	switch x := x.(type) {
	case string:
		if x == "" {
			return nil
		}
	case map[string]any:
		for k, v := range x {
			x[k] = edNull(v)
		}
	case []any:
		for i, v := range x {
			x[i] = edNull(v)
		}
	}
	return x
}

func (c *edConfig) UnmarshalJSON(b []byte) error {
	type plain edConfig
	return edDecode(b, (*plain)(c))
}

func (d *edData[T]) UnmarshalJSON(b []byte) error {
	type plain edData[T]
	return edDecode(b, (*plain)(d))
}

func (l *edLive) UnmarshalJSON(b []byte) error {
	type plain edLive
	return edDecode(b, (*plain)(l))
}

// edYes is a yes or no: true, "true", 1 or "1".
type edYes bool

func (y *edYes) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	*y = s == "true" || s == "1"
	return nil
}

// edThere is an option whose presence is its meaning: any value, null too.
type edThere bool

func (t *edThere) UnmarshalJSON(b []byte) error {
	*t = string(b) != "false"
	return nil
}

// isObject: an empty list of things is {}, null or "", depending on the part.
func isObject(b []byte) bool { return bytes.HasPrefix(bytes.TrimSpace(b), []byte("{")) }

// edMap is an object by name; anything else is an empty one.
type edMap[T any] map[string]T

func (m *edMap[T]) UnmarshalJSON(b []byte) error {
	if !isObject(b) {
		*m = nil
		return nil
	}
	return json.Unmarshal(b, (*map[string]T)(m))
}

// edNamed is an object whose keys people chose. It is written as a list, so
// the fixture scrubber reaches the names, and read in both forms.
type edNamed[T any] []edNode[T]

type edNode[T any] struct {
	Name string `json:"name" scrub:"label"`
	Val  T      `json:"val"`
}

func (l *edNamed[T]) UnmarshalJSON(b []byte) error {
	*l = nil
	if bytes.HasPrefix(bytes.TrimSpace(b), []byte("[")) {
		return json.Unmarshal(b, (*[]edNode[T])(l))
	}
	var m edMap[T]
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	for _, k := range sortedKeys(m) {
		*l = append(*l, edNode[T]{Name: k, Val: m[k]})
	}
	return nil
}

// get is the value with that name, or an empty one.
func (l edNamed[T]) get(name string) (v T) {
	for _, n := range l {
		if n.Name == name {
			return n.Val
		}
	}
	return v
}

// edHosts are a subnet's reservations, in the same two forms; their names are
// device names.
type edHosts []edHost

type edHost struct {
	Name string `json:"name" scrub:"name"`
	IP   string `json:"ip-address,omitempty"`
	MAC  string `json:"mac-address,omitempty"`
}

func (l *edHosts) UnmarshalJSON(b []byte) error {
	*l = nil
	if bytes.HasPrefix(bytes.TrimSpace(b), []byte("[")) {
		return json.Unmarshal(b, (*[]edHost)(l))
	}
	var m edMap[edHost]
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	for _, k := range sortedKeys(m) {
		h := m[k]
		h.Name = k
		*l = append(*l, h)
	}
	return nil
}
