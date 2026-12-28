package dns

import (
	"encoding/json"
	"strings"
)

// Wire types: only the fields Rackward reads. Fetch re-encodes every answer
// through them, so nothing else (Technitium's TSIG keys and proxy password,
// Kea's lease-database password, Pi-hole's other settings) is ever kept.

// --- Pi-hole v6 (/api) ---

// PiVersion is GET /api/info/version.
type PiVersion struct {
	Version struct {
		Core struct {
			Local struct {
				Version string `json:"version"`
			} `json:"local"`
		} `json:"core"`
		FTL struct {
			Local struct {
				Version string `json:"version"`
			} `json:"local"`
		} `json:"ftl"`
	} `json:"version"`
}

// PiHost is GET /api/info/host.
type PiHost struct {
	Host struct {
		Uname struct {
			Nodename string `json:"nodename" scrub:"name"`
		} `json:"uname"`
	} `json:"host"`
}

// PiDNS is GET /api/config/dns.
type PiDNS struct {
	Config struct {
		DNS struct {
			Upstreams    []string      `json:"upstreams"`
			Hosts        []PiHostsLine `json:"hosts"`        // "10.0.0.20 nas.lan"
			CNAMERecords []PiCNAME     `json:"cnameRecords"` // "alias.lan,target.lan[,ttl]"
		} `json:"dns"`
	} `json:"config"`
}

// Pi-hole keeps records and reservations as lines of text. These types read
// and write the same text, with the names in fields of their own, so the
// fixture scrubber can replace them.

// PiHostsLine is an /etc/hosts style line: an address and its names.
type PiHostsLine struct {
	IP    string
	Names []string `scrub:"name"`
}

// UnmarshalJSON reads "10.0.0.20 nas.lan [more names]".
func (h *PiHostsLine) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	f := strings.Fields(s)
	*h = PiHostsLine{}
	if len(f) > 0 {
		h.IP, h.Names = f[0], f[1:]
	}
	return nil
}

// MarshalJSON writes the line back.
func (h PiHostsLine) MarshalJSON() ([]byte, error) {
	return json.Marshal(strings.Join(append([]string{h.IP}, h.Names...), " "))
}

// PiCNAME is "alias,target[,ttl]".
type PiCNAME struct {
	Alias  string `scrub:"name"`
	Target string `scrub:"name"`
	TTL    string
}

// UnmarshalJSON reads the line.
func (c *PiCNAME) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	f := strings.Split(s, ",")
	*c = PiCNAME{}
	for i, x := range f {
		switch i {
		case 0:
			c.Alias = strings.TrimSpace(x)
		case 1:
			c.Target = strings.TrimSpace(x)
		case 2:
			c.TTL = strings.TrimSpace(x)
		}
	}
	return nil
}

// MarshalJSON writes the line back.
func (c PiCNAME) MarshalJSON() ([]byte, error) {
	s := c.Alias + "," + c.Target
	if c.TTL != "" {
		s += "," + c.TTL
	}
	return json.Marshal(s)
}

// PiDHCPHost is a dnsmasq dhcp-host line. Only the MAC, address and name are
// kept ("id:" client IDs and "set:" tags are dropped: an ID can be a name).
type PiDHCPHost struct {
	MAC, IP string
	Name    string `scrub:"name"`
}

// UnmarshalJSON reads the line (its parts in any order).
func (d *PiDHCPHost) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	l, _ := dnsmasqHost(s)
	*d = PiDHCPHost{MAC: l.MAC, IP: l.IP, Name: l.Hostname}
	return nil
}

// MarshalJSON writes "mac,address,name" (empty parts left out).
func (d PiDHCPHost) MarshalJSON() ([]byte, error) {
	var parts []string
	for _, x := range []string{d.MAC, d.IP, d.Name} {
		if x != "" {
			parts = append(parts, x)
		}
	}
	return json.Marshal(strings.Join(parts, ","))
}

// PiDHCP is GET /api/config/dhcp.
type PiDHCP struct {
	Config struct {
		DHCP struct {
			Active  bool         `json:"active"`
			Start   string       `json:"start"`
			End     string       `json:"end"`
			Router  string       `json:"router"`
			Netmask string       `json:"netmask"`
			Hosts   []PiDHCPHost `json:"hosts"` // dnsmasq dhcp-host: "02:00:..,10.0.0.9,name[,lease time]"
		} `json:"dhcp"`
	} `json:"config"`
}

// PiLeases is GET /api/dhcp/leases.
type PiLeases struct {
	Leases []struct {
		Expires int64  `json:"expires"`           // Unix time; 0 = infinite
		Name    string `json:"name" scrub:"name"` // "*" = none
		HWAddr  string `json:"hwaddr"`
		IP      string `json:"ip"`
	} `json:"leases"`
}

// PiBlocking is GET /api/dns/blocking.
type PiBlocking struct {
	Blocking string   `json:"blocking"` // enabled | disabled | failed | unknown
	Timer    *float64 `json:"timer"`    // seconds until it changes back
}

// --- AdGuard Home (/control) ---

// AGStatus is GET /control/status.
type AGStatus struct {
	Version           string `json:"version"`
	Running           bool   `json:"running"`
	ProtectionEnabled bool   `json:"protection_enabled"`
	// ProtectionDisabledDuration: ms until protection turns back on (0 = until turned on).
	ProtectionDisabledDuration int64 `json:"protection_disabled_duration,omitempty"`
}

// AGDNSInfo is GET /control/dns_info.
type AGDNSInfo struct {
	UpstreamDNS []string `json:"upstream_dns"`
}

// AGRewrite is one entry of GET /control/rewrite/list.
type AGRewrite struct {
	Domain  string `json:"domain" scrub:"name"`
	Answer  string `json:"answer"`
	Enabled *bool  `json:"enabled,omitempty"` // absent before 0.107.6x: on
}

// AGDHCP is GET /control/dhcp/status.
type AGDHCP struct {
	Enabled bool `json:"enabled"`
	V4      *struct {
		GatewayIP  string `json:"gateway_ip"`
		SubnetMask string `json:"subnet_mask"`
		RangeStart string `json:"range_start"`
		RangeEnd   string `json:"range_end"`
	} `json:"v4,omitempty"`
	Leases       []AGLease `json:"leases"`
	StaticLeases []AGLease `json:"static_leases"`
}

// AGLease is a DHCP lease or static lease.
type AGLease struct {
	MAC      string `json:"mac"`
	IP       string `json:"ip"`
	Hostname string `json:"hostname" scrub:"name"`
	Expires  string `json:"expires,omitempty"` // RFC 3339; static: none
}

// AGClients is GET /control/clients.
type AGClients struct {
	Clients []struct {
		Name string   `json:"name" scrub:"name"`
		IDs  []string `json:"ids"` // IPs, CIDRs, MACs, ClientIDs
	} `json:"clients"`
	AutoClients []struct {
		Name   string `json:"name" scrub:"name"`
		IP     string `json:"ip"`
		Source string `json:"source"` // rdns | dhcp | arp | hosts | whois | etc_hosts
	} `json:"auto_clients"`
}

// --- Technitium DNS Server (/api, token) ---

// TResponse wraps every Technitium answer.
type TResponse[T any] struct {
	Status       string `json:"status"` // ok | error | invalid-token
	ErrorMessage string `json:"errorMessage,omitempty"`
	Response     T      `json:"response"`
}

// TSettings is GET /api/settings/get.
type TSettings struct {
	Version                     string   `json:"version"`
	DNSServerDomain             string   `json:"dnsServerDomain" scrub:"name"`
	Forwarders                  []string `json:"forwarders"`
	EnableBlocking              bool     `json:"enableBlocking"`
	TemporaryDisableBlockingTil string   `json:"temporaryDisableBlockingTill,omitempty"`
}

// TZones is GET /api/zones/list.
type TZones struct {
	Zones []struct {
		Name     string `json:"name" scrub:"name"`
		Type     string `json:"type"` // Primary | Secondary | Stub | Forwarder | …
		Internal bool   `json:"internal"`
		Disabled bool   `json:"disabled"`
	} `json:"zones"`
}

// TRecords is GET /api/zones/records/get (a zone listed whole).
type TRecords struct {
	Records []struct {
		Name     string `json:"name" scrub:"name"`
		Type     string `json:"type"`
		Disabled bool   `json:"disabled"`
		RData    struct {
			IPAddress string `json:"ipAddress,omitempty"`
			CNAME     string `json:"cname,omitempty" scrub:"name"`
		} `json:"rData"`
	} `json:"records"`
}

// TScopes is GET /api/dhcp/scopes/list.
type TScopes struct {
	Scopes []struct {
		Name            string `json:"name"`
		Enabled         bool   `json:"enabled"`
		StartingAddress string `json:"startingAddress"`
		EndingAddress   string `json:"endingAddress"`
		SubnetMask      string `json:"subnetMask"`
		NetworkAddress  string `json:"networkAddress"`
	} `json:"scopes"`
}

// TScope is GET /api/dhcp/scopes/get: one scope with its reservations, which leases/list only has while they're in use.
type TScope struct {
	Name           string `json:"name"`
	RouterAddress  string `json:"routerAddress,omitempty"`
	ReservedLeases []struct {
		HostName        string `json:"hostName" scrub:"name"`
		HardwareAddress string `json:"hardwareAddress"`
		Address         string `json:"address"`
	} `json:"reservedLeases"`
}

// TLeases is GET /api/dhcp/leases/list.
type TLeases struct {
	Leases []struct {
		Scope           string `json:"scope"`
		Type            string `json:"type"` // Dynamic | Reserved
		HardwareAddress string `json:"hardwareAddress"`
		Address         string `json:"address"`
		HostName        string `json:"hostName" scrub:"name"`
		LeaseExpires    string `json:"leaseExpires"`
	} `json:"leases"`
}

// --- Kea (Control Agent, POST commands) ---

// KeaAnswer is one command's answer (the agent wraps it in a list).
type KeaAnswer[T any] struct {
	Result    int    `json:"result"` // 0 ok, 1 error, 2 unsupported, 3 empty
	Text      string `json:"text,omitempty"`
	Arguments *T     `json:"arguments,omitempty"`
}

// KeaConfig is config-get's arguments.
type KeaConfig struct {
	Dhcp4 struct {
		Subnet4        []KeaSubnet `json:"subnet4"`
		SharedNetworks []struct {
			Name    string      `json:"name"`
			Subnet4 []KeaSubnet `json:"subnet4"`
		} `json:"shared-networks"`
		Reservations []KeaReservation `json:"reservations"`
	} `json:"Dhcp4"`
}

// KeaSubnet is one subnet4 entry.
type KeaSubnet struct {
	ID     int    `json:"id"`
	Subnet string `json:"subnet"` // "10.0.0.0/24"
	Pools  []struct {
		Pool string `json:"pool"` // "10.0.0.100 - 10.0.0.200" or a CIDR
	} `json:"pools"`
	Reservations []KeaReservation `json:"reservations"`
	OptionData   []struct {
		Name string `json:"name"`
		Data string `json:"data"`
	} `json:"option-data"`
}

// KeaReservation is a host reservation.
type KeaReservation struct {
	HWAddress string `json:"hw-address,omitempty"`
	IPAddress string `json:"ip-address,omitempty"`
	Hostname  string `json:"hostname,omitempty" scrub:"name"`
}

// KeaLeases is lease4-get-all's arguments.
type KeaLeases struct {
	Leases []struct {
		HWAddress string `json:"hw-address"`
		IPAddress string `json:"ip-address"`
		Hostname  string `json:"hostname" scrub:"name"`
		CLTT      int64  `json:"cltt"`      // last transmission, Unix time
		ValidLft  int64  `json:"valid-lft"` // seconds
		State     int    `json:"state"`     // 0 default, 1 declined, 2 expired-reclaimed
		SubnetID  int    `json:"subnet-id"`
	} `json:"leases"`
}
