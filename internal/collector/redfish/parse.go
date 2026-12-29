package redfish

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func pathEnds(f string, suffixes ...string) bool {
	for _, s := range suffixes {
		if strings.HasSuffix(f, s) {
			return true
		}
	}
	return false
}

func pathHas(f, s string) bool { return strings.Contains(f, s) }

func decode(raw collector.Raw, p string, v any) bool {
	b, ok := raw[File(p)]
	return ok && json.Unmarshal(b, v) == nil
}

// healthOf maps a Redfish status to a health status.
func healthOf(s Status) model.HealthStatus {
	switch strings.ToLower(s.Health) {
	case "ok":
		return model.HealthOK
	case "warning":
		return model.HealthWarning
	case "critical":
		return model.HealthDegraded
	}
	return model.HealthUnknown
}

// absent: a slot with nothing in it (an empty PSU bay, a fan not fitted).
func absent(s Status) bool {
	st := strings.ToLower(s.State)
	return st == "absent" || st == "disabled" || st == "unavailableoffline"
}

// Parse turns the raw answers into one server per system with its power
// reading and its temperature, fan and power-supply health items. Pure.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	var root Root
	if !decode(raw, "/redfish/v1", &root) {
		return nil, errors.New("redfish: service root missing")
	}
	snap := collector.NewSnapshot(name, Kind)
	var systems Collection
	if !decode(raw, root.Systems.ID, &systems) {
		return nil, errors.New("redfish: system list missing")
	}
	keyOf := map[string]string{} // system path → device key
	snap.SerialHints = make(map[string]string)
	for _, m := range systems.Members {
		var sys System
		if !decode(raw, m.ID, &sys) {
			continue
		}
		id := firstNonEmpty(sys.ID, path.Base(m.ID))
		dev := model.Device{Key: "system/" + id, Kind: model.KindServer, Vendor: vendor(sys.Manufacturer),
			Model: strings.TrimSpace(sys.Model), Status: model.StatusUnknown, Source: Kind}
		dev.Name = strings.TrimSpace(sys.HostName)
		// iLO can report the same serial as the OS. An iDRAC may instead
		// report the board's, which mustn't veto a MAC match (decision 0036).
		if sn := strings.TrimSpace(string(sys.SerialNumber)); sn != "" {
			snap.SerialHints[dev.Key] = sn
		}
		switch strings.ToLower(sys.PowerState) {
		case "on", "poweringoff":
			dev.Status = model.StatusUp
		case "off", "poweringon":
			dev.Status = model.StatusDown
		}
		var nics Collection
		if sys.EthernetInterfaces.ID != "" && decode(raw, sys.EthernetInterfaces.ID, &nics) {
			for _, n := range nics.Members {
				var nic NIC
				if !decode(raw, n.ID, &nic) {
					continue
				}
				for _, s := range []string{nic.PermanentMACAddress, nic.MACAddress} {
					if mac, ok := model.NormalizeMAC(s); ok && model.UsableMAC(mac) && !slices.Contains(dev.MACs, mac) {
						dev.MACs = append(dev.MACs, mac)
					}
				}
			}
		}
		sort.Strings(dev.MACs)
		keyOf[path.Clean(m.ID)] = dev.Key
		snap.Devices = append(snap.Devices, dev)
		snap.HealthRead = append(snap.HealthRead, dev.Key)
	}
	if len(snap.Devices) == 0 {
		return nil, errors.New("redfish: no system could be read")
	}
	var chassis Collection
	if root.Chassis.ID != "" && decode(raw, root.Chassis.ID, &chassis) {
		for _, m := range chassis.Members {
			var ch Chassis
			if !decode(raw, m.ID, &ch) {
				continue
			}
			key := snap.Devices[0].Key
			for _, s := range ch.Links.ComputerSystems {
				if k, ok := keyOf[path.Clean(s.ID)]; ok {
					key = k
					break
				}
			}
			chassisReadings(snap, raw, key, firstNonEmpty(ch.ID, path.Base(m.ID)), ch)
		}
	}
	if m, ok := raw[FileMissing]; ok {
		for _, l := range strings.Split(strings.TrimSpace(string(m)), "\n") {
			snap.Warnf("not read: %s", l)
		}
	}
	snap.Sort()
	return snap, nil
}

func chassisReadings(snap *collector.Snapshot, raw collector.Raw, key, id string, ch Chassis) {
	p := model.PowerInfo{DeviceKey: key, Kind: model.PowerServer, Name: id, Via: "Redfish"}
	add := func(h model.Health) {
		h.DeviceKey, h.Source = key, Kind
		snap.Health = append(snap.Health, h)
	}
	var pw Power
	if ch.Power.ID != "" && decode(raw, ch.Power.ID, &pw) {
		for _, c := range pw.PowerControl {
			if c.PowerConsumedWatts != nil && p.Watts == nil {
				p.Watts = c.PowerConsumedWatts
				p.RatedW = c.PowerCapacityWatts
			}
		}
		names, bays := make([]string, len(pw.PowerSupplies)), make([]string, len(pw.PowerSupplies))
		for i, s := range pw.PowerSupplies {
			names[i] = firstNonEmpty(s.Name, s.MemberID, fmt.Sprintf("PSU %d", i+1))
			if n := cmp.Or(s.Oem.Hpe.BayNumber, s.Oem.Hp.BayNumber); n > 0 {
				bays[i] = strconv.Itoa(n)
			}
		}
		names = distinct(names, bays)
		for i, s := range pw.PowerSupplies {
			if absent(s.Status) {
				continue
			}
			h := model.Health{Kind: model.HealthPSU, Name: names[i], Status: healthOf(s.Status), Detail: map[string]any{}}
			if s.PowerInputWatts != nil {
				h.Detail["input_w"] = *s.PowerInputWatts
			}
			if s.LastPowerOutputWatts != nil {
				h.Detail["output_w"] = *s.LastPowerOutputWatts
			}
			if s.PowerCapacityWatts != nil {
				h.Detail["capacity_w"] = *s.PowerCapacityWatts
			}
			if s.LineInputVoltage != nil {
				h.Detail["volts_in"] = *s.LineInputVoltage
				if *s.LineInputVoltage == 0 {
					h.Status = h.Status.Worse(model.HealthWarning)
					h.Reasons = append(h.Reasons, "no input power")
				}
			}
			if s.Model != "" {
				h.Detail["model"] = s.Model
			}
			if h.Status != model.HealthOK && h.Status != model.HealthUnknown && len(h.Reasons) == 0 {
				h.Reasons = []string{"the controller says " + strings.ToLower(s.Status.Health)}
			}
			add(h)
		}
	}
	if p.Watts == nil && ch.EnvironmentMetrics.ID != "" {
		var em EnvironmentMetrics
		if decode(raw, ch.EnvironmentMetrics.ID, &em) && em.PowerWatts != nil {
			p.Watts = em.PowerWatts.Reading
		}
	}
	var th Thermal
	if ch.Thermal.ID != "" && decode(raw, ch.Thermal.ID, &th) {
		for i, t := range th.Temperatures {
			if absent(t.Status) || t.ReadingCelsius == nil {
				continue
			}
			h := model.Health{Kind: model.HealthSensor, Name: firstNonEmpty(t.Name, t.MemberID, fmt.Sprintf("temperature %d", i+1)),
				Status: healthOf(t.Status), TempC: t.ReadingCelsius, Detail: map[string]any{"type": "temperature"}}
			r := *t.ReadingCelsius
			critical, warning := limit(t.UpperThresholdCritical), limit(t.UpperThresholdNonCritical)
			switch {
			case critical != nil && r >= *critical:
				h.Status = h.Status.Worse(model.HealthDegraded)
				h.Reasons = append(h.Reasons, fmt.Sprintf("%.0f °C, critical at %.0f °C", r, *critical))
			case warning != nil && r >= *warning:
				h.Status = h.Status.Worse(model.HealthWarning)
				h.Reasons = append(h.Reasons, fmt.Sprintf("%.0f °C, warning at %.0f °C", r, *warning))
			}
			if critical != nil {
				h.Detail["critical_c"] = *critical
			}
			if h.Status != model.HealthOK && h.Status != model.HealthUnknown && len(h.Reasons) == 0 {
				h.Reasons = []string{"the controller says " + strings.ToLower(t.Status.Health)}
			}
			if strings.Contains(strings.ToLower(h.Name), "inlet") || strings.Contains(strings.ToLower(h.Name), "ambient") {
				h.Detail["inlet"] = true
				if p.TempC == nil {
					p.TempC = t.ReadingCelsius
				}
			}
			add(h)
		}
		for i, f := range th.Fans {
			if absent(f.Status) {
				continue
			}
			h := model.Health{Kind: model.HealthSensor, Name: firstNonEmpty(f.Name, f.FanName, f.MemberID, fmt.Sprintf("fan %d", i+1)),
				Status: healthOf(f.Status), Detail: map[string]any{"type": "fan"}}
			if f.Reading != nil {
				h.Detail["reading"] = *f.Reading
				h.Detail["unit"] = firstNonEmpty(f.ReadingUnits, "RPM")
			}
			if h.Status != model.HealthOK && h.Status != model.HealthUnknown {
				h.Reasons = []string{"the controller says " + strings.ToLower(f.Status.Health)}
			}
			add(h)
		}
	}
	if p.Watts != nil {
		snap.Power = append(snap.Power, p)
	}
}

// limit: an upper limit of 0 °C is how iLO 4 says there is none (issue 41).
func limit(v *float64) *float64 {
	if v == nil || *v <= 0 {
		return nil
	}
	return v
}

// distinct tells things of the same name apart: every supply of an iLO is "HpServerPowerSupply", and two readings of one
// name count as one (issue 41). By their bay if each has its own, else by their place in the list, empty bays counted.
func distinct(names, bays []string) []string {
	out := slices.Clone(names)
	for i, n := range names {
		same, own := 0, bays[i] != ""
		for j, m := range names {
			if m != n {
				continue
			}
			same++
			own = own && bays[j] != "" && (i == j || bays[j] != bays[i])
		}
		switch {
		case same == 1:
		case own:
			out[i] = n + " " + bays[i]
		default:
			out[i] = fmt.Sprintf("%s %d", n, i+1)
		}
	}
	return out
}

func vendor(s string) string {
	s = strings.TrimSpace(s)
	switch l := strings.ToLower(s); {
	case strings.HasPrefix(l, "dell"):
		return "Dell"
	case strings.HasPrefix(l, "hpe"), strings.HasPrefix(l, "hewlett"), l == "hp":
		return "HPE"
	case strings.HasPrefix(l, "lenovo"):
		return "Lenovo"
	case strings.HasPrefix(l, "supermicro"):
		return "Supermicro"
	}
	return s
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return strings.TrimSpace(x)
		}
	}
	return ""
}
