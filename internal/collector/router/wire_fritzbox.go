package router

// FritzBoxWireType returns the type a FRITZ!Box raw file is decoded into
// (Fetch writes them, the fixture scrubber re-encodes through them), or nil.
func FritzBoxWireType(file string) any {
	switch file {
	case FritzDevice:
		return &fritzDevice{}
	case FritzUpdate:
		return &fritzUpdate{}
	case FritzHosts:
		return &[]fritzHost{}
	case FritzWAN:
		return &fritzWAN{}
	}
	return nil
}

// fritzDevice is what tr64desc.xml says about the box.
type fritzDevice struct {
	Model   string `json:"model"`                        // modelName: "FRITZ!Box 7590"
	Name    string `json:"name,omitempty" scrub:"label"` // friendlyName
	MAC     string `json:"mac,omitempty"`                // from the UDN
	Version string `json:"version,omitempty"`            // systemVersion/Display: "154.07.57"
}

// fritzUpdate is UserInterface:1 GetInfo (+ X_AVM-DE_GetInfo's current version).
type fritzUpdate struct {
	Available bool   `json:"available"`         // NewUpgradeAvailable
	Latest    string `json:"latest,omitempty"`  // NewX_AVM-DE_Version: the version on offer
	Current   string `json:"current,omitempty"` // NewX_AVM-DE_CurrentFwVersion
	State     string `json:"state,omitempty"`   // NewX_AVM-DE_UpdateState
}

// fritzHost is one Hosts:1 GetGenericHostEntry answer.
type fritzHost struct {
	MAC       string `json:"mac"`
	IP        string `json:"ip,omitempty"`
	Source    string `json:"source,omitempty"`     // NewAddressSource: DHCP, Static
	LeaseLeft int    `json:"lease_left,omitempty"` // seconds
	Interface string `json:"interface,omitempty"`  // Ethernet, 802.11, HomePlug, ""
	Active    bool   `json:"active"`
	Hostname  string `json:"hostname,omitempty" scrub:"name"`
}

// fritzWAN is the IGD's WANIPConnection status.
type fritzWAN struct {
	Status     string `json:"status"` // NewConnectionStatus: Connected, Connecting, Disconnected…
	Uptime     int    `json:"uptime,omitempty"`
	ExternalIP string `json:"external_ip,omitempty"`
}
