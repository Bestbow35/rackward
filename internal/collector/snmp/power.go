package snmp

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/gosnmp/gosnmp"

	"github.com/Bestbow35/rackward/internal/collector/powerx"
	"github.com/Bestbow35/rackward/internal/model"
)

// UPSes and PDUs over SNMP (M21, decision 0036): APC's PowerNet MIB (Smart-UPS
// and rack PDUs with a Network Management Card) and the standard UPS-MIB
// (RFC 1628: Eaton, CyberPower RMCARD, Tripp Lite, Vertiv…). Read with GETs
// and walks like the rest; an agent that answers none of them is no UPS.

const (
	apcEnterprise = ".1.3.6.1.4.1.318"

	// PowerNet-MIB upsBasic / upsAdv / upsHighPrec (scalars).
	apcUPS                   = ".1.3.6.1.4.1.318.1.1.1"
	apcModel                 = apcUPS + ".1.1.1.0"
	apcName                  = apcUPS + ".1.1.2.0"
	apcFirmware              = apcUPS + ".1.2.1.0"
	apcSerial                = apcUPS + ".1.2.3.0"
	apcBatteryStatus         = apcUPS + ".2.1.1.0" // 1 unknown, 2 normal, 3 low, 4 in fault condition
	apcTimeOnBattery         = apcUPS + ".2.1.2.0" // ticks
	apcBatteryReplaced       = apcUPS + ".2.1.3.0"
	apcBatteryCapacity       = apcUPS + ".2.2.1.0" // %
	apcBatteryTemp           = apcUPS + ".2.2.2.0" // °C
	apcRuntime               = apcUPS + ".2.2.3.0" // ticks
	apcReplaceIndicator      = apcUPS + ".2.2.4.0" // 1 no, 2 needs replacing
	apcHPBatteryCapacity     = apcUPS + ".2.3.1.0" // tenths of %
	apcHPBatteryTemp         = apcUPS + ".2.3.2.0" // tenths of °C
	apcInputVoltage          = apcUPS + ".3.2.1.0"
	apcLastTransferCause     = apcUPS + ".3.2.5.0"
	apcHPInputVoltage        = apcUPS + ".3.3.1.0" // tenths of V
	apcOutputStatus          = apcUPS + ".4.1.1.0"
	apcOutputVoltage         = apcUPS + ".4.2.1.0"
	apcOutputLoad            = apcUPS + ".4.2.3.0" // %
	apcOutputCurrent         = apcUPS + ".4.2.4.0" // A
	apcOutputActivePower     = apcUPS + ".4.2.8.0" // W (newer firmware)
	apcHPOutputVoltage       = apcUPS + ".4.3.1.0" // tenths of V
	apcHPOutputLoad          = apcUPS + ".4.3.3.0" // tenths of %
	apcHPOutputCurrent       = apcUPS + ".4.3.4.0" // tenths of A
	apcLowBatteryRuntime     = apcUPS + ".5.2.8.0" // ticks
	apcTestResult            = apcUPS + ".7.2.3.0" // 1 ok, 2 failed, 3 invalid, 4 in progress
	apcTestDate              = apcUPS + ".7.2.4.0"
	apcStateFlags            = apcUPS + ".11.1.1.0" // 64 '0'/'1' flags
	apcOutletGroupName       = apcUPS + ".12.1.2.1.2"
	apcOutletGroupState      = apcUPS + ".12.1.2.1.3" // 1 on, 2 off
	apcPDU                   = ".1.3.6.1.4.1.318.1.1.26"
	rPDU2IdentName           = apcPDU + ".2.1.3"
	rPDU2IdentModel          = apcPDU + ".2.1.8"
	rPDU2IdentSerial         = apcPDU + ".2.1.9"
	rPDU2DevicePower         = apcPDU + ".4.3.1.5" // hundredths of kW
	rPDU2DeviceEnergy        = apcPDU + ".4.3.1.9" // tenths of kWh
	rPDU2OutletSwitchedName  = apcPDU + ".9.2.3.1.3"
	rPDU2OutletSwitchedState = apcPDU + ".9.2.3.1.5" // 1 off, 2 on
	rPDU2OutletMeteredName   = apcPDU + ".9.4.3.1.3"
	rPDU2OutletMeteredPower  = apcPDU + ".9.4.3.1.7" // W

	// UPS-MIB (RFC 1628).
	upsMIB                = ".1.3.6.1.2.1.33.1"
	upsIdentManufacturer  = upsMIB + ".1.1.0"
	upsIdentModel         = upsMIB + ".1.2.0"
	upsIdentSoftware      = upsMIB + ".1.3.0"
	upsIdentName          = upsMIB + ".1.5.0"
	upsBatteryStatus      = upsMIB + ".2.1.0" // 1 unknown, 2 normal, 3 low, 4 depleted
	upsSecondsOnBattery   = upsMIB + ".2.2.0"
	upsMinutesRemaining   = upsMIB + ".2.3.0"
	upsChargeRemaining    = upsMIB + ".2.4.0" // %
	upsBatteryTemperature = upsMIB + ".2.7.0"
	upsInputVoltage       = upsMIB + ".3.3.1.3" // index = input line
	upsOutputSource       = upsMIB + ".4.1.0"   // 1 other, 2 none, 3 normal, 4 bypass, 5 battery, 6 booster, 7 reducer
	upsOutputVoltage      = upsMIB + ".4.4.1.2" // index = output line
	upsOutputPower        = upsMIB + ".4.4.1.4" // W
	upsOutputLoad         = upsMIB + ".4.4.1.5" // %
	upsAlarmDescr         = upsMIB + ".6.2.1.2" // value = the alarm's OID
	upsTestSummary        = upsMIB + ".7.3.0"   // 1 pass, 2 warning, 3 error, 4 aborted, 5 in progress, 6 none
	upsConfigOutputPower  = upsMIB + ".9.6.0"   // W
	upsConfigLowBattTime  = upsMIB + ".9.7.0"   // minutes
	upsWellKnownAlarms    = upsMIB + ".6.3"
)

var (
	apcScalars = []string{apcModel, apcName, apcFirmware, apcSerial, apcBatteryStatus, apcTimeOnBattery,
		apcBatteryReplaced, apcBatteryCapacity, apcBatteryTemp, apcRuntime, apcReplaceIndicator, apcHPBatteryCapacity,
		apcHPBatteryTemp, apcInputVoltage, apcLastTransferCause, apcHPInputVoltage, apcOutputStatus, apcOutputVoltage,
		apcOutputLoad, apcOutputCurrent, apcOutputActivePower, apcHPOutputVoltage, apcHPOutputLoad, apcHPOutputCurrent,
		apcLowBatteryRuntime, apcTestResult, apcTestDate, apcStateFlags}
	apcColumns = []string{apcOutletGroupName, apcOutletGroupState}
	pduColumns = []string{rPDU2IdentName, rPDU2IdentModel, rPDU2IdentSerial, rPDU2DevicePower, rPDU2DeviceEnergy,
		rPDU2OutletSwitchedName, rPDU2OutletSwitchedState, rPDU2OutletMeteredName, rPDU2OutletMeteredPower}
	upsScalars = []string{upsIdentManufacturer, upsIdentModel, upsIdentSoftware, upsIdentName, upsBatteryStatus,
		upsSecondsOnBattery, upsMinutesRemaining, upsChargeRemaining, upsBatteryTemperature, upsOutputSource,
		upsTestSummary, upsConfigOutputPower, upsConfigLowBattTime}
	upsColumns = []string{upsInputVoltage, upsOutputVoltage, upsOutputPower, upsOutputLoad, upsAlarmDescr}

	// powerRoots is everything above, for the scrubber's allow-list.
	powerRoots = func() []string {
		var out []string
		for _, l := range [][]string{apcScalars, apcColumns, pduColumns, upsScalars, upsColumns} {
			out = append(out, l...)
		}
		return out
	}()
)

// Watch implements collector.PowerWatcher: one GET of the UPS's output
// and battery state. "" for an agent that isn't a UPS.
func (c *Collector) WatchPower(ctx context.Context) (string, error) {
	g, err := params(c.cfg)
	if err != nil {
		return "", err
	}
	g.Target, g.Port, g.Context = c.host, c.port, ctx
	if err := g.Connect(); err != nil {
		return "", err
	}
	defer func() { _ = g.Conn.Close() }()
	w := Walk{}
	if err := get(g, w, WatchOIDs); err != nil {
		return "", err
	}
	var b strings.Builder
	for _, o := range WatchOIDs {
		if n, ok := w[o].Number(); ok {
			fmt.Fprintf(&b, "%s=%d ", o, n)
		}
	}
	return b.String(), nil
}

// WatchOIDs are what the UPS watch asks every few seconds (decision 0036):
// on battery? battery low? Agents that aren't UPSes answer none of them.
var WatchOIDs = []string{apcOutputStatus, apcBatteryStatus, upsOutputSource, upsBatteryStatus}

// get asks for scalars in batches; missing ones are left out. An agent that
// refuses the whole request (SNMPv1's noSuchName) gives nothing.
func get(g *gosnmp.GoSNMP, w Walk, oids []string) error {
	for i := 0; i < len(oids); i += 20 {
		r, err := g.Get(oids[i:min(i+20, len(oids))])
		if err != nil {
			return err
		}
		if r.Error != gosnmp.NoError {
			if g.Version == gosnmp.Version1 {
				// v1 fails the whole PDU for one missing OID: ask one by one.
				for _, o := range oids[i:min(i+20, len(oids))] {
					if r1, err := g.Get([]string{o}); err == nil && r1.Error == gosnmp.NoError {
						for _, p := range r1.Variables {
							if v, ok := fromPDU(p); ok {
								w[p.Name] = v
							}
						}
					}
				}
				continue
			}
			return fmt.Errorf("%s", r.Error)
		}
		for _, p := range r.Variables {
			if v, ok := fromPDU(p); ok {
				w[p.Name] = v
			}
		}
	}
	return nil
}

// fetchPower reads the UPS / PDU MIBs the agent answers. It asks one GET
// first; only an agent that answers it is read further.
func fetchPower(ctx context.Context, g *gosnmp.GoSNMP, w Walk, walk func(string) error) []string {
	var problems []string
	probe := []string{upsIdentModel}
	apc := w[sysObjectID].Str == apcEnterprise || strings.HasPrefix(w[sysObjectID].Str, apcEnterprise+".")
	if apc {
		probe = append(probe, apcModel, rPDU2IdentModel+".1")
	}
	if err := get(g, w, probe); err != nil {
		return nil // no UPS / PDU answer: not one
	}
	read := func(scalars, columns []string) {
		if err := get(g, w, scalars); err != nil && ctx.Err() == nil {
			problems = append(problems, fmt.Sprintf("power: %v", err))
		}
		for _, c := range columns {
			if err := walk(c); err != nil && ctx.Err() == nil {
				problems = append(problems, fmt.Sprintf("%s: %v", c, err))
			}
		}
	}
	if _, ok := w[apcModel]; ok {
		read(apcScalars, apcColumns)
	}
	if _, ok := w[rPDU2IdentModel+".1"]; ok {
		read(nil, pduColumns)
	}
	if _, ok := w[upsIdentModel]; ok {
		if _, apcUPS := w[apcModel]; !apcUPS {
			read(upsScalars, upsColumns)
		}
	}
	return problems
}

// --- parsing ---

func (w Walk) num(oid string) (float64, bool) {
	n, ok := w[oid].Number()
	return float64(n), ok
}

func (w Walk) ptr(oid string, scale float64) *float64 {
	if n, ok := w.num(oid); ok {
		return model.F(math.Round(n*scale*100) / 100)
	}
	return nil
}

// ticks: TimeTicks are hundredths of a second.
func (w Walk) seconds(oid string) *float64 { return w.ptr(oid, 0.01) }

// first returns the first value present.
func first(vs ...*float64) *float64 {
	for _, v := range vs {
		if v != nil {
			return v
		}
	}
	return nil
}

// power adds the UPS or PDU the agent describes to the snapshot: a power
// reading and, for a UPS, its output and battery health items (they raise
// ups_on_battery / ups_low_battery). The device stays the agent's device.
func (s *powerParse) parse(w Walk) {
	switch {
	case w.Text(apcModel) != "" || has(w, apcOutputStatus):
		s.apcUPS(w)
	case has(w, upsOutputSource) || w.Text(upsIdentModel) != "":
		s.mibUPS(w)
	}
	if len(w.Column(rPDU2IdentModel)) > 0 {
		s.apcPDU(w)
	}
}

type powerParse struct {
	dev    *model.Device
	power  []model.PowerInfo
	health []model.Health
}

func has(w Walk, oid string) bool { _, ok := w[oid]; return ok }

func (s *powerParse) apcUPS(w Walk) {
	p := model.PowerInfo{DeviceKey: s.dev.Key, Kind: model.PowerUPS, Name: "ups", Vendor: "APC",
		Model: strings.TrimSpace(w.Text(apcModel)), Via: "SNMP (APC PowerNet)"}
	p.ChargePct = first(w.ptr(apcHPBatteryCapacity, 0.1), w.ptr(apcBatteryCapacity, 1))
	p.TempC = first(w.ptr(apcHPBatteryTemp, 0.1), w.ptr(apcBatteryTemp, 1))
	p.RuntimeS = w.seconds(apcRuntime)
	p.LowRuntimeS = w.seconds(apcLowBatteryRuntime)
	p.LoadPct = first(w.ptr(apcHPOutputLoad, 0.1), w.ptr(apcOutputLoad, 1))
	p.VoltsIn = first(w.ptr(apcHPInputVoltage, 0.1), w.ptr(apcInputVoltage, 1))
	p.VoltsOut = first(w.ptr(apcHPOutputVoltage, 0.1), w.ptr(apcOutputVoltage, 1))
	p.Amps = first(w.ptr(apcHPOutputCurrent, 0.1), w.ptr(apcOutputCurrent, 1))
	if v, ok := w.num(apcOutputActivePower); ok && v > 0 {
		p.Watts = model.F(v)
	}
	status, _ := w.num(apcOutputStatus)
	flags := w.Text(apcStateFlags)
	flag := func(n int) bool { return len(flags) >= n && flags[n-1] == '1' }
	p.State = apcState(int(status))
	if p.State == model.UPSUnknown && flag(2) {
		p.State = model.UPSOnBattery
	}
	if p.State == model.UPSOnBattery {
		p.OnBatteryS = w.seconds(apcTimeOnBattery)
	}
	if name := apcStatusNames[int(status)]; name != "" {
		p.Flags = append(p.Flags, name)
	}
	for i, name := range apcFlagNames {
		if name != "" && flag(i+1) && !strings.EqualFold(name, apcStatusNames[int(status)]) {
			p.Flags = append(p.Flags, name)
		}
	}
	bs, _ := w.num(apcBatteryStatus)
	p.LowBattery = bs == 3 || flag(3)
	ri, _ := w.num(apcReplaceIndicator)
	p.Replace = ri == 2 || flag(5)
	p.Overload = flag(9)
	switch n, _ := w.num(apcTestResult); n {
	case 1:
		p.TestResult = "passed"
	case 2:
		p.TestResult = "failed"
	case 3:
		p.TestResult = "invalid"
	case 4:
		p.TestResult = "in progress"
	}
	p.TestDate = strings.TrimSpace(w.Text(apcTestDate))
	names := w.Column(apcOutletGroupName)
	for idx, st := range w.Column(apcOutletGroupState) {
		n, _ := st.Number()
		o := model.Outlet{ID: idx, Name: strings.TrimSpace(names[idx].Text())}
		if n == 1 || n == 2 {
			on := n == 1
			o.On = &on
		}
		p.Outlets = append(p.Outlets, o)
	}
	sortOutlets(p.Outlets)
	if s.dev.Model == "" || strings.Contains(s.dev.Model, "Management Card") {
		s.dev.Model = p.Model
	}
	if s.dev.Vendor == "" {
		s.dev.Vendor = "APC"
	}
	if ser := strings.TrimSpace(w.Text(apcSerial)); s.dev.Serial == "" && ser != "" {
		s.dev.Serial = ser // the UPS's own serial: the same UPS read over NUT merges with it
	}
	if s.dev.Name == "Unknown" { // the card's default system name: the UPS's own name, else its model
		s.dev.Name = strings.TrimSpace(w.Text(apcName))
		if s.dev.Name == "" {
			s.dev.Name = p.Model
		}
	}
	if s.dev.OSVersion == "" {
		s.dev.OSVersion = strings.TrimSpace(w.Text(apcFirmware))
	}
	battery := map[string]any{"battery_status": apcBatteryStatusName(int(bs))}
	if d := strings.TrimSpace(w.Text(apcBatteryReplaced)); d != "" {
		battery["replaced"] = d
	}
	s.add(p, battery)
}

// apcState maps upsBasicOutputStatus to an output state.
func apcState(n int) string {
	switch n {
	case 2, 4, 12, 13, 14, 18, 20, 23: // on line, smart boost / trim, eco, hot standby, power saving, eConversion, active load
		return model.UPSOnline
	case 3, 15: // on battery, on battery test
		return model.UPSOnBattery
	case 6, 9, 10, 16, 17: // software / switched / hardware failure / emergency / standby bypass
		return model.UPSBypass
	case 5, 7, 11: // timed sleeping, off, sleeping until power returns
		return model.UPSOff
	}
	return model.UPSUnknown
}

var apcStatusNames = map[int]string{2: "On Line", 3: "On Battery", 4: "Smart Boost", 5: "Timed Sleeping",
	6: "Software Bypass", 7: "Off", 8: "Rebooting", 9: "Switched Bypass", 10: "Hardware Failure Bypass",
	11: "Sleeping Until Power Returns", 12: "Smart Trim", 13: "Eco Mode", 14: "Hot Standby", 15: "On Battery Test",
	16: "Emergency Static Bypass", 17: "Static Bypass Standby", 18: "Power Saving Mode", 20: "eConversion",
	28: "Self Test"}

// apcFlagNames: upsBasicStateOutputState's flags worth showing (1-based).
var apcFlagNames = []string{1: "Abnormal Condition", 2: "On Battery", 3: "Low Battery", 4: "On Line",
	5: "Replace Battery", 7: "AVR Boost", 8: "AVR Trim", 9: "Overload", 10: "Runtime Calibration",
	11: "Batteries Discharged", 21: "Battery Communication Lost", 22: "Graceful Shutdown"}[1:]

func apcBatteryStatusName(n int) string {
	switch n {
	case 2:
		return "normal"
	case 3:
		return "low"
	case 4:
		return "fault"
	}
	return "unknown"
}

func (s *powerParse) mibUPS(w Walk) {
	p := model.PowerInfo{DeviceKey: s.dev.Key, Kind: model.PowerUPS, Name: "ups",
		Vendor: strings.TrimSpace(w.Text(upsIdentManufacturer)), Model: strings.TrimSpace(w.Text(upsIdentModel)),
		Via: "SNMP (UPS-MIB)"}
	p.ChargePct = w.ptr(upsChargeRemaining, 1)
	p.TempC = w.ptr(upsBatteryTemperature, 1)
	p.RuntimeS = w.ptr(upsMinutesRemaining, 60)
	p.LowRuntimeS = w.ptr(upsConfigLowBattTime, 60)
	p.RatedW = w.ptr(upsConfigOutputPower, 1)
	lineSum := func(col string) (*float64, int) {
		var sum float64
		n := 0
		for _, v := range w.Column(col) {
			if x, ok := v.Number(); ok {
				sum += float64(x)
				n++
			}
		}
		if n == 0 {
			return nil, 0
		}
		return model.F(sum), n
	}
	if v, n := lineSum(upsInputVoltage); v != nil {
		p.VoltsIn = model.F(*v / float64(n))
	}
	if v, n := lineSum(upsOutputVoltage); v != nil {
		p.VoltsOut = model.F(*v / float64(n))
	}
	if v, _ := lineSum(upsOutputPower); v != nil && *v > 0 {
		p.Watts = v
	}
	if v, n := lineSum(upsOutputLoad); v != nil {
		p.LoadPct = model.F(*v / float64(n))
	}
	src, _ := w.num(upsOutputSource)
	switch src {
	case 3, 6, 7:
		p.State = model.UPSOnline
	case 5:
		p.State = model.UPSOnBattery
		p.OnBatteryS = w.ptr(upsSecondsOnBattery, 1)
	case 4:
		p.State = model.UPSBypass
	case 2:
		p.State = model.UPSOff
	default:
		p.State = model.UPSUnknown
	}
	if name := map[float64]string{3: "normal", 4: "bypass", 5: "battery", 6: "booster", 7: "reducer", 2: "none"}[src]; name != "" {
		p.Flags = append(p.Flags, "output: "+name)
	}
	bs, _ := w.num(upsBatteryStatus)
	p.LowBattery = bs == 3 || bs == 4
	for _, v := range w.Column(upsAlarmDescr) {
		switch strings.TrimPrefix(v.Str, upsWellKnownAlarms+".") {
		case "1":
			p.Replace = true
			p.Flags = append(p.Flags, "battery bad")
		case "8":
			p.Overload = true
			p.Flags = append(p.Flags, "output overload")
		}
	}
	switch n, _ := w.num(upsTestSummary); n {
	case 1:
		p.TestResult = "passed"
	case 2:
		p.TestResult = "warning"
	case 3:
		p.TestResult = "failed"
	case 4:
		p.TestResult = "aborted"
	case 5:
		p.TestResult = "in progress"
	}
	if s.dev.Model == "" {
		s.dev.Model = p.Model
	}
	if s.dev.Vendor == "" {
		s.dev.Vendor = p.Vendor
	}
	battery := map[string]any{"battery_status": map[float64]string{2: "normal", 3: "low", 4: "depleted"}[bs]}
	s.add(p, battery)
}

func (s *powerParse) apcPDU(w Walk) {
	models := w.Column(rPDU2IdentModel)
	for idx, mv := range models {
		p := model.PowerInfo{DeviceKey: s.dev.Key, Kind: model.PowerPDU, Name: "pdu", Vendor: "APC",
			Model: strings.TrimSpace(mv.Text()), Via: "SNMP (APC rPDU2)"}
		if len(models) > 1 {
			p.Name = "pdu " + idx
		}
		if v, ok := w.num(rPDU2DevicePower + "." + idx); ok {
			p.Watts = model.F(v * 10) // hundredths of kW
		}
		if v, ok := w.num(rPDU2DeviceEnergy + "." + idx); ok {
			p.EnergyKWh = model.F(v / 10)
		}
		outlets := map[string]*model.Outlet{}
		get := func(i string) *model.Outlet {
			if outlets[i] == nil {
				outlets[i] = &model.Outlet{ID: i}
			}
			return outlets[i]
		}
		for i, v := range w.Column(rPDU2OutletSwitchedName) {
			get(i).Name = strings.TrimSpace(v.Text())
		}
		for i, v := range w.Column(rPDU2OutletSwitchedState) {
			n, _ := v.Number()
			on := n == 2
			get(i).On = &on
		}
		for i, v := range w.Column(rPDU2OutletMeteredName) {
			if o := get(i); o.Name == "" {
				o.Name = strings.TrimSpace(v.Text())
			}
		}
		for i, v := range w.Column(rPDU2OutletMeteredPower) {
			n, _ := v.Number()
			get(i).Watts = model.F(float64(n))
		}
		for _, o := range outlets {
			p.Outlets = append(p.Outlets, *o)
		}
		sortOutlets(p.Outlets)
		if s.dev.Model == "" || strings.Contains(s.dev.Model, "Management Card") {
			s.dev.Model = p.Model
		}
		if s.dev.Vendor == "" {
			s.dev.Vendor = "APC"
		}
		s.power = append(s.power, p)
	}
}

func sortOutlets(os []model.Outlet) {
	key := func(o model.Outlet) int { n, _ := strconv.Atoi(o.ID); return n }
	for i := 1; i < len(os); i++ {
		for j := i; j > 0 && key(os[j]) < key(os[j-1]); j-- {
			os[j], os[j-1] = os[j-1], os[j]
		}
	}
}

// add records a UPS reading and its two health items.
func (s *powerParse) add(p model.PowerInfo, battery map[string]any) {
	s.power = append(s.power, p)
	for _, h := range powerx.UPSHealth(p, battery) {
		h.Source = Kind
		s.health = append(s.health, h)
	}
}
