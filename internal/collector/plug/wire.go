package plug

import "encoding/json"

// Wire types: only the fields Parse reads (the fixture scrubber re-encodes
// recordings through them).

// ShellyIdent is GET /shelly (both generations).
type ShellyIdent struct {
	Type string `json:"type,omitempty"` // Gen1 model code, "SHPLG-S"
	MAC  string `json:"mac,omitempty"`
	FW   string `json:"fw,omitempty"`
	Name string `json:"name,omitempty" scrub:"name"`
	Gen  int    `json:"gen,omitempty"`
	ID   string `json:"id,omitempty" scrub:"name"`
	App  string `json:"app,omitempty"`
}

// Shelly1Status is Gen1 GET /status.
type Shelly1Status struct {
	Name   string `json:"name,omitempty" scrub:"name"`
	MAC    string `json:"mac,omitempty"`
	Relays []struct {
		IsOn bool `json:"ison"`
	} `json:"relays,omitempty"`
	Meters []struct {
		Power   float64 `json:"power"`
		IsValid *bool   `json:"is_valid,omitempty"`
		Total   float64 `json:"total"`
	} `json:"meters,omitempty"`
	EMeters []struct {
		Power float64 `json:"power"`
		Total float64 `json:"total"`
	} `json:"emeters,omitempty"`
	Temperature *float64 `json:"temperature,omitempty"`
}

// Shelly2Info is Gen2+ Shelly.GetDeviceInfo.
type Shelly2Info struct {
	ID    string `json:"id,omitempty" scrub:"name"`
	Name  string `json:"name,omitempty" scrub:"name"`
	MAC   string `json:"mac,omitempty"`
	Model string `json:"model,omitempty"`
	Gen   int    `json:"gen,omitempty"`
	Ver   string `json:"ver,omitempty"`
	App   string `json:"app,omitempty"`
}

// Shelly2Switch is one "switch:N" (or "pm1:N") in Shelly.GetStatus.
type Shelly2Switch struct {
	Name    string   `json:"name,omitempty" scrub:"label"`
	Output  *bool    `json:"output,omitempty"`
	APower  *float64 `json:"apower,omitempty"`
	Voltage *float64 `json:"voltage,omitempty"`
	Current *float64 `json:"current,omitempty"`
	AEnergy *struct {
		Total float64 `json:"total"`
	} `json:"aenergy,omitempty"`
	Temperature *struct {
		TC *float64 `json:"tC,omitempty"`
	} `json:"temperature,omitempty"`
}

// TasmotaStatus is Tasmota's "Status 0".
type TasmotaStatus struct {
	Status struct {
		DeviceName   string   `json:"DeviceName,omitempty" scrub:"name"`
		FriendlyName []string `json:"FriendlyName,omitempty" scrub:"name"`
	} `json:"Status"`
	StatusFWR struct {
		Version  string `json:"Version,omitempty"`
		Hardware string `json:"Hardware,omitempty"`
	} `json:"StatusFWR"`
	StatusNET struct {
		Hostname  string `json:"Hostname,omitempty" scrub:"host"`
		IPAddress string `json:"IPAddress,omitempty"`
		Mac       string `json:"Mac,omitempty"`
	} `json:"StatusNET"`
	StatusSTS struct {
		Power  string `json:"POWER,omitempty"`
		Power1 string `json:"POWER1,omitempty"`
	} `json:"StatusSTS"`
	StatusSNS struct {
		Energy *struct {
			Total   *float64        `json:"Total,omitempty"`
			Power   json.RawMessage `json:"Power,omitempty"`
			Voltage json.RawMessage `json:"Voltage,omitempty"`
			Current json.RawMessage `json:"Current,omitempty"`
		} `json:"ENERGY,omitempty"`
	} `json:"StatusSNS"`
}

// WireType returns the type a raw file is re-encoded through.
func WireType(file string) any {
	switch file {
	case FileShelly:
		return &ShellyIdent{}
	case FileStatus1:
		return &Shelly1Status{}
	case FileDeviceInfo:
		return &Shelly2Info{}
	case FileTasmota:
		return &TasmotaStatus{}
	}
	return nil
}
