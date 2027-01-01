package model

import (
	"net/netip"
	"time"
)

// Blocker is a program that decides which addresses are kept out: CrowdSec
// (decision 0211). It only decides; something else, a bouncer in a firewall or
// a proxy, does the blocking.
type Blocker struct {
	DeviceKey string    `json:"device_key,omitempty"` // where it runs, in the snapshot
	DeviceID  string    `json:"device_id,omitempty"`  // set by correlate, then diff
	Kind      string    `json:"kind"`                 // crowdsec
	Source    string    `json:"source"`
	Read      time.Time `json:"read_at"`
	// Total counts what it blocks by its own decision or the user's; Blocked
	// holds the newest MaxBlocked of them, private addresses first.
	Total   int          `json:"total"`
	Blocked []Blocked    `json:"blocked"`
	Causes  []BlockCount `json:"causes"`
	// Lists counts what comes from blocklists it subscribes to. They hold tens of
	// thousands of addresses, so they are read less often: nil = not read this time.
	Lists *BlockLists `json:"lists,omitempty"`
}

// MaxBlocked is how many blocked addresses are kept of each source.
const MaxBlocked = 200

// Blocked is one address, range, country or provider that is kept out.
type Blocked struct {
	ID       int64     `json:"id"` // higher = newer
	Scope    string    `json:"scope"`
	Value    string    `json:"value"`
	Type     string    `json:"type"`               // ban | captcha
	Scenario string    `json:"scenario,omitempty"` // "" when blocked by hand
	ByHand   bool      `json:"by_hand,omitempty"`
	Until    time.Time `json:"until"`
	// Own: it is the user's: a known device's, one of a private network, or that
	// of their internet connection. Set by diff, and kept while the block lasts.
	Own bool `json:"own,omitempty"`
}

// Blocked.Scope.
const (
	BlockIP      = "ip"
	BlockRange   = "range"
	BlockCountry = "country"
	BlockAS      = "as"
)

// BlockCount is how many addresses a scenario, or a list, blocks.
type BlockCount struct {
	Scenario string `json:"scenario"`
	Count    int    `json:"count"`
}

// BlockLists is what blocklists hold.
type BlockLists struct {
	Read  time.Time    `json:"read_at"`
	Total int          `json:"total"`
	From  []BlockCount `json:"lists"`
}

// Prefix is the addresses it covers; false for a country or a provider.
func (b *Blocked) Prefix() (netip.Prefix, bool) {
	switch b.Scope {
	case BlockIP:
		if a, err := netip.ParseAddr(b.Value); err == nil {
			a = a.Unmap()
			return netip.PrefixFrom(a, a.BitLen()), true
		}
	case BlockRange:
		if p, err := netip.ParsePrefix(b.Value); err == nil {
			return p.Masked(), true
		}
	}
	return netip.Prefix{}, false
}

// Private reports whether it covers addresses of a home network, not of the internet.
func (b *Blocked) Private() bool {
	p, ok := b.Prefix()
	a := p.Addr()
	return ok && (a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast())
}
