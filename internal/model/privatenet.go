package model

import (
	"net/netip"
	"strings"
	"time"
)

// PrivateNet is a private network over the internet with a server that knows
// every machine in it: Headscale (decision 0178). Its machines are never
// devices of their own and never merge with one: diff only notes which known
// device each of them is.
type PrivateNet struct {
	DeviceKey string `json:"device_key,omitempty"` // the server, in the snapshot
	DeviceID  string `json:"device_id,omitempty"`  // set by correlate, then diff
	Kind      string `json:"kind"`                 // headscale
	Source    string `json:"source"`
	Version   string `json:"version,omitempty"` // the server's

	Machines []NetMachine `json:"machines"`
	// Missing lists what the server didn't say, as in RouterInfo.
	Missing []string `json:"missing,omitempty"`
}

// NetMachine is a machine in a private network.
type NetMachine struct {
	ID        string     `json:"id"`                 // the server's
	Name      string     `json:"name"`               // its name in the network, unique there
	Hostname  string     `json:"hostname,omitempty"` // what it calls itself
	Owner     string     `json:"owner,omitempty"`    // whose it is
	Tags      []string   `json:"tags,omitempty"`
	Addresses []string   `json:"addresses"` // in the network
	Online    bool       `json:"online"`
	LastSeen  *time.Time `json:"last_seen,omitempty"`
	// KeyExpires is when it has to sign in again; nil = never.
	KeyExpires *time.Time `json:"key_expires,omitempty"`
	Ephemeral  bool       `json:"ephemeral,omitempty"` // forgotten when it leaves
	// Routes are the networks behind it that the others may use, Waiting those
	// it offers and nobody approved. ExitNode: also the internet through it.
	Routes      []string `json:"routes,omitempty"`
	Waiting     []string `json:"waiting,omitempty"`
	ExitNode    bool     `json:"exit_node,omitempty"`
	ExitWaiting bool     `json:"exit_waiting,omitempty"`

	DeviceID string `json:"device_id,omitempty"` // the known device it is, set by diff
}

// SplitRoutes takes the two default routes, which together are an exit node,
// out of a list of routes.
func SplitRoutes(all []string) (nets []string, exit bool) {
	for _, r := range all {
		p, err := netip.ParsePrefix(r)
		switch {
		case err != nil:
		case p.Bits() == 0:
			exit = true
		default:
			nets = append(nets, p.Masked().String())
		}
	}
	return nets, exit
}

// hostNamesOfMany: what an installer or an image calls a machine. It says nothing about which one it is.
var hostNamesOfMany = map[string]bool{"localhost": true, "debian": true, "ubuntu": true, "raspberrypi": true, "fedora": true,
	"archlinux": true, "alpine": true, "linux": true, "unknown": true}

// MachineName is a host name without its domain, in lower case; "" for one
// that many machines have.
func MachineName(s string) string {
	s, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(s)), ".")
	if hostNamesOfMany[s] {
		return ""
	}
	return s
}
