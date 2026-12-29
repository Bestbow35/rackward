package redfish

import "encoding/json"

// Wire types: only the fields Parse reads.

// Status is Redfish's common status.
type Status struct {
	State  string `json:"State,omitempty"`  // Enabled | Absent | Disabled | StandbyOffline…
	Health string `json:"Health,omitempty"` // OK | Warning | Critical
}

// System is a ComputerSystem.
type System struct {
	ID                 string       `json:"Id,omitempty"`
	Manufacturer       string       `json:"Manufacturer,omitempty"`
	Model              string       `json:"Model,omitempty"`
	SerialNumber       systemSerial `json:"SerialNumber,omitempty" scrub:"serial"`
	HostName           string       `json:"HostName,omitempty" scrub:"host"`
	PowerState         string       `json:"PowerState,omitempty"`
	Status             Status       `json:"Status"`
	EthernetInterfaces odata        `json:"EthernetInterfaces"`
}

// A malformed optional serial must not cost us the system or its NICs.
type systemSerial string

func (s *systemSerial) UnmarshalJSON(b []byte) error {
	var v string
	_ = json.Unmarshal(b, &v)
	*s = systemSerial(v)
	return nil
}

// NIC is an EthernetInterface.
type NIC struct {
	ID                  string `json:"Id,omitempty"`
	MACAddress          string `json:"MACAddress,omitempty"`
	PermanentMACAddress string `json:"PermanentMACAddress,omitempty"`
}

// Chassis is a Chassis.
type Chassis struct {
	ID                 string `json:"Id,omitempty"`
	Name               string `json:"Name,omitempty"`
	ChassisType        string `json:"ChassisType,omitempty"`
	Power              odata  `json:"Power"`
	Thermal            odata  `json:"Thermal"`
	EnvironmentMetrics odata  `json:"EnvironmentMetrics"`
	Links              struct {
		ComputerSystems []odata `json:"ComputerSystems,omitempty"`
	} `json:"Links"`
}

// oemBay is where HP says which bay a power supply is in: Hp on iLO 4, Hpe from iLO 5 on.
type oemBay struct {
	Hp  hpBay `json:"Hp"`
	Hpe hpBay `json:"Hpe"`
}

type hpBay struct {
	BayNumber int `json:"BayNumber,omitempty"`
}

// UnmarshalJSON takes what fits: a maker's own part in a shape nobody expected must not cost the rest of the page.
func (o *oemBay) UnmarshalJSON(b []byte) error {
	type plain oemBay
	var p plain
	if json.Unmarshal(b, &p) == nil {
		*o = oemBay(p)
	}
	return nil
}

// Power is a chassis's (deprecated but universal) Power resource.
type Power struct {
	PowerControl []struct {
		PowerConsumedWatts *float64 `json:"PowerConsumedWatts,omitempty"`
		PowerCapacityWatts *float64 `json:"PowerCapacityWatts,omitempty"`
	} `json:"PowerControl,omitempty"`
	PowerSupplies []struct {
		Name                 string   `json:"Name,omitempty"`
		MemberID             string   `json:"MemberId,omitempty"`
		Model                string   `json:"Model,omitempty"`
		Status               Status   `json:"Status"`
		PowerInputWatts      *float64 `json:"PowerInputWatts,omitempty"`
		LastPowerOutputWatts *float64 `json:"LastPowerOutputWatts,omitempty"`
		PowerCapacityWatts   *float64 `json:"PowerCapacityWatts,omitempty"`
		LineInputVoltage     *float64 `json:"LineInputVoltage,omitempty"`
		Oem                  oemBay   `json:"Oem"`
	} `json:"PowerSupplies,omitempty"`
}

// Thermal is a chassis's (deprecated but universal) Thermal resource.
type Thermal struct {
	Temperatures []struct {
		Name                      string   `json:"Name,omitempty"`
		MemberID                  string   `json:"MemberId,omitempty"`
		ReadingCelsius            *float64 `json:"ReadingCelsius,omitempty"`
		UpperThresholdNonCritical *float64 `json:"UpperThresholdNonCritical,omitempty"`
		UpperThresholdCritical    *float64 `json:"UpperThresholdCritical,omitempty"`
		Status                    Status   `json:"Status"`
	} `json:"Temperatures,omitempty"`
	Fans []struct {
		Name         string   `json:"Name,omitempty"`
		FanName      string   `json:"FanName,omitempty"`
		MemberID     string   `json:"MemberId,omitempty"`
		Reading      *float64 `json:"Reading,omitempty"`
		ReadingUnits string   `json:"ReadingUnits,omitempty"`
		Status       Status   `json:"Status"`
	} `json:"Fans,omitempty"`
}

// EnvironmentMetrics is the newer schema's summary (BMCs without Power).
type EnvironmentMetrics struct {
	PowerWatts *struct {
		Reading *float64 `json:"Reading,omitempty"`
	} `json:"PowerWatts,omitempty"`
}

// Collection is any member list.
type Collection struct {
	Members []odata `json:"Members"`
}

// Root is the service root.
type Root struct {
	Systems odata `json:"Systems"`
	Chassis odata `json:"Chassis"`
}

// WireType returns the type a raw file is re-encoded through, by its shape.
func WireType(file string) any {
	switch {
	case file == "redfish/v1.json":
		return &Root{}
	case pathEnds(file, "/Systems.json", "/Chassis.json", "/EthernetInterfaces.json"):
		return &Collection{}
	case pathEnds(file, "/Power.json"):
		return &Power{}
	case pathEnds(file, "/Thermal.json"):
		return &Thermal{}
	case pathEnds(file, "/EnvironmentMetrics.json"):
		return &EnvironmentMetrics{}
	case pathHas(file, "/EthernetInterfaces/"):
		return &NIC{}
	case pathHas(file, "/Systems/"):
		return &System{}
	case pathHas(file, "/Chassis/"):
		return &Chassis{}
	}
	return nil
}
