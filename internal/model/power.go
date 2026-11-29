package model

// Power (M21, decision 0036): what UPSes, PDUs, smart plugs and servers'
// management controllers report about power. One PowerInfo per thing that
// delivers or measures power. Collectors report what the device says; the
// watts behind a load percentage, what feeds what, totals and cost are
// worked out in internal/power.

// Power kinds.
const (
	PowerUPS    = "ups"    // a UPS: battery, runtime, load, output watts
	PowerPDU    = "pdu"    // a power distribution unit: total and outlet watts
	PowerPlug   = "plug"   // a smart plug: one outlet with a meter
	PowerServer = "server" // a server's own reading (Redfish): what it draws
)

// UPS output states (PowerInfo.State).
const (
	UPSOnline    = "online"     // on mains (also boost / trim)
	UPSOnBattery = "on_battery" // mains lost, running on its battery
	UPSBypass    = "bypass"     // mains straight through, no protection
	UPSOff       = "off"        // output off
	UPSUnknown   = "unknown"
)

// PowerInfo is one power reading.
type PowerInfo struct {
	DeviceKey string `json:"device_key,omitempty"`
	DeviceID  string `json:"device_id,omitempty"` // set by correlate
	Source    string `json:"source"`
	Kind      string `json:"kind"` // ups | pdu | plug | server
	// Name is unique per device and kind: a NUT UPS name, "ups", "pdu",
	// "plug", a Redfish chassis ID.
	Name   string `json:"name"`
	Model  string `json:"model,omitempty"`
	Vendor string `json:"vendor,omitempty"`
	// Via says how it was read, for people: "SNMP (APC PowerNet)", "NUT on
	// 10.0.0.5", "Redfish", "Shelly Gen2".
	Via string `json:"via,omitempty"`

	// Watts is what it delivers (UPS, PDU) or draws through it (plug) or
	// draws itself (server) now, when the device measures it. A UPS that only
	// reports its load percentage leaves it nil: internal/power multiplies
	// LoadPct by the rated power.
	Watts  *float64 `json:"watts,omitempty"`
	RatedW *float64 `json:"rated_w,omitempty"` // nominal real power (UPS, PSU capacity)
	// EnergyKWh is the device's own energy counter, when it keeps one.
	EnergyKWh *float64 `json:"energy_kwh,omitempty"`
	VoltsIn   *float64 `json:"volts_in,omitempty"`
	VoltsOut  *float64 `json:"volts_out,omitempty"`
	Amps      *float64 `json:"amps,omitempty"`
	// On: a plug's or PDU's relay (nil = not reported).
	On *bool `json:"on,omitempty"`

	// UPS only.
	State       string   `json:"state,omitempty"`       // online | on_battery | bypass | off | unknown
	Flags       []string `json:"flags,omitempty"`       // the device's own words: "OL", "CHRG", "On Line", "AVR Boost"
	LowBattery  bool     `json:"low_battery,omitempty"` // the UPS says its battery is low (it will shut down soon)
	Replace     bool     `json:"replace_battery,omitempty"`
	Overload    bool     `json:"overload,omitempty"`
	ChargePct   *float64 `json:"charge_pct,omitempty"`
	LoadPct     *float64 `json:"load_pct,omitempty"`
	RuntimeS    *float64 `json:"runtime_s,omitempty"`     // estimated runtime left at the current load
	LowRuntimeS *float64 `json:"low_runtime_s,omitempty"` // runtime left when it signals low battery
	OnBatteryS  *float64 `json:"on_battery_s,omitempty"`  // time on battery so far
	TempC       *float64 `json:"temp_c,omitempty"`
	TestResult  string   `json:"test_result,omitempty"` // last self-test: "passed", "failed", …
	TestDate    string   `json:"test_date,omitempty"`   // as the device says it
	// Clients are the addresses of machines that monitor this UPS to shut
	// down on low battery (NUT's upsmon clients).
	Clients []string `json:"clients,omitempty"`

	// Outlets: a PDU's outlets, a UPS's switched outlet groups.
	Outlets []Outlet `json:"outlets,omitempty"`
}

// Outlet is one outlet (or outlet group) of a PDU or UPS.
type Outlet struct {
	ID    string   `json:"id"`             // "1", "group 2"
	Name  string   `json:"name,omitempty"` // as labelled on the device
	On    *bool    `json:"on,omitempty"`
	Watts *float64 `json:"watts,omitempty"`
}

// Key identifies a reading across cycles.
func (p *PowerInfo) Key() string {
	who := p.DeviceID
	if who == "" {
		who = p.DeviceKey
	}
	return p.Kind + ":" + who + "/" + p.Name
}

// F is a float pointer (collectors' optional numbers).
func F(v float64) *float64 { return &v }
