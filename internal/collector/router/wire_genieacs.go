package router

import "time"

// GenieACSWireType returns the type a GenieACS raw file is decoded into (Fetch
// writes it with every secret already masked), or nil.
func GenieACSWireType(file string) any {
	if file == GenieDevice {
		return &genieDevice{}
	}
	return nil
}

// genieDevice is one router as GenieACS has it stored, its parameter tree
// flattened to a list sorted by path.
type genieDevice struct {
	ID           string       `json:"id" scrub:"serial"`
	LastInform   *time.Time   `json:"last_inform,omitempty"`
	Manufacturer string       `json:"manufacturer,omitempty"`
	ProductClass string       `json:"product_class,omitempty"`
	Serial       string       `json:"serial,omitempty" scrub:"serial"`
	Root         string       `json:"root"` // InternetGatewayDevice (TR-098) | Device (TR-181)
	Params       []genieParam `json:"params"`
}

// genieParam is one parameter or object. Its path has no root.
type genieParam struct {
	Path     string     `json:"path"`
	Object   bool       `json:"object,omitempty"`
	Writable bool       `json:"writable,omitempty"`
	Value    string     `json:"value,omitempty"`
	Name     string     `json:"name,omitempty" scrub:"name"` // the value, when people chose it (an SSID, a host name)
	Masked   bool       `json:"masked,omitempty"`
	At       *time.Time `json:"at,omitempty"` // when GenieACS last read the value from the router
}
