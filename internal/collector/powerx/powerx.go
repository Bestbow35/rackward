// Package powerx holds what every power collector shares (M21, decision
// 0036): a UPS reading's health items and runtimes for people.
package powerx

import (
	"fmt"

	"github.com/Bestbow35/rackward/internal/model"
)

// UPSHealth is a UPS reading's output and battery health items (M21): the
// output is ok on mains, degraded on battery or off, a warning in bypass or
// overloaded; the battery degraded when low, a warning when it needs
// replacing or failed its self-test. Shared by every UPS source.
func UPSHealth(p model.PowerInfo, batteryDetail map[string]any) []model.Health {
	out := model.Health{DeviceKey: p.DeviceKey, Kind: model.HealthUPS, Name: p.Name, Status: model.HealthOK,
		Detail: map[string]any{"state": p.State}}
	left := ""
	if p.RuntimeS != nil {
		left = ", " + Duration(*p.RuntimeS) + " left"
	}
	switch p.State {
	case model.UPSOnBattery:
		out.Status, out.Reasons = model.HealthDegraded, []string{"on battery" + left}
	case model.UPSOff:
		out.Status, out.Reasons = model.HealthDegraded, []string{"output off"}
	case model.UPSBypass:
		out.Status, out.Reasons = model.HealthWarning, []string{"in bypass: no battery protection"}
	case model.UPSUnknown, "":
		out.Status = model.HealthUnknown
	}
	if p.Overload {
		out.Status = out.Status.Worse(model.HealthWarning)
		out.Reasons = append(out.Reasons, "overloaded")
	}
	if p.LoadPct != nil {
		out.Detail["load_pct"] = *p.LoadPct
	}
	bat := model.Health{DeviceKey: p.DeviceKey, Kind: model.HealthBattery, Name: p.Name, Status: model.HealthOK,
		TempC: p.TempC, Detail: batteryDetail}
	if bat.Detail == nil {
		bat.Detail = map[string]any{}
	}
	if p.ChargePct != nil {
		bat.Detail["charge_pct"] = *p.ChargePct
	}
	if p.RuntimeS != nil {
		bat.Detail["runtime_s"] = *p.RuntimeS
	}
	if p.ChargePct == nil && p.RuntimeS == nil && !p.LowBattery {
		bat.Status = model.HealthUnknown
	}
	if p.Replace {
		bat.Status, bat.Reasons = model.HealthWarning, append(bat.Reasons, "needs replacing")
	}
	if p.TestResult == "failed" {
		bat.Status, bat.Reasons = model.HealthWarning, append(bat.Reasons, "self-test failed")
	}
	if p.LowBattery {
		charge := ""
		if p.ChargePct != nil {
			charge = fmt.Sprintf(" (%.0f%%%s)", *p.ChargePct, left)
		}
		bat.Status, bat.Reasons = model.HealthDegraded, append([]string{"low" + charge}, bat.Reasons...)
	}
	return []model.Health{out, bat}
}

// Duration is a runtime for people: "4 h 04 min", "12 min", "40 s".
func Duration(s float64) string {
	d := int(s)
	switch {
	case d >= 3600:
		return fmt.Sprintf("%d h %02d min", d/3600, d%3600/60)
	case d >= 60:
		return fmt.Sprintf("%d min", d/60)
	}
	return fmt.Sprintf("%d s", d)
}
