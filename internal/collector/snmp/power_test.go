package snmp

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func health(s *collector.Snapshot, kind model.HealthKind) model.Health {
	for _, h := range s.Health {
		if h.Kind == kind {
			return h
		}
	}
	return model.Health{}
}

// Smart-UPS X 3000 with an AP9630 card (APC PowerNet MIB, no UPS-MIB),
// scrubbed recording 2026-11-26: on mains, full battery.
func TestParseAPCUPS(t *testing.T) {
	s := load(t, "apc-smx3000")
	if len(s.Power) != 1 {
		t.Fatalf("power: %+v", s.Power)
	}
	p := s.Power[0]
	if p.Kind != model.PowerUPS || p.Model != "Smart-UPS X 3000" || p.State != model.UPSOnline || p.LowBattery || p.Replace {
		t.Errorf("ups: %+v", p)
	}
	if *p.ChargePct != 100 || *p.RuntimeS != 14617 || *p.LoadPct != 22.4 || *p.LowRuntimeS != 120 || *p.TempC != 24.8 ||
		*p.VoltsIn != 121.3 || p.Watts != nil || p.TestResult != "passed" || len(p.Outlets) != 3 || !*p.Outlets[0].On {
		t.Errorf("ups figures: %+v", p)
	}
	d := s.Devices[0]
	if d.Model != "Smart-UPS X 3000" || d.Vendor != "APC" || d.Name != "Smart-UPS X 3000" || len(d.MACs)+len(s.Interfaces) == 0 {
		t.Errorf("device: %+v", d)
	}
	if o, b := health(s, model.HealthUPS), health(s, model.HealthBattery); o.Status != model.HealthOK || b.Status != model.HealthOK ||
		o.Detail["state"] != model.UPSOnline || len(s.HealthRead) != 1 {
		t.Errorf("health: %+v %+v %v", o, b, s.HealthRead)
	}
}

// The same card with the mains pulled (synthetic: output status 3, flag 2).
func TestParseAPCOnBattery(t *testing.T) {
	s := load(t, "synthetic-apc-onbattery")
	p := s.Power[0]
	if p.State != model.UPSOnBattery || p.OnBatteryS == nil || *p.OnBatteryS != 95 {
		t.Fatalf("ups: %+v", p)
	}
	o := health(s, model.HealthUPS)
	if o.Status != model.HealthDegraded || o.Detail["state"] != model.UPSOnBattery || len(o.Reasons) != 1 ||
		o.Reasons[0] != "on battery, 4 h 03 min left" {
		t.Errorf("output: %+v", o)
	}
}

// UPS-MIB (RFC 1628), synthetic: on battery, low, battery bad.
func TestParseUPSMIB(t *testing.T) {
	s := load(t, "synthetic-upsmib")
	p := s.Power[0]
	if p.Via != "SNMP (UPS-MIB)" || p.Vendor != "EATON" || p.State != model.UPSOnBattery || !p.LowBattery || !p.Replace ||
		*p.Watts != 412 || *p.RatedW != 1350 || *p.RuntimeS != 180 || *p.ChargePct != 18 || *p.LowRuntimeS != 180 {
		t.Fatalf("ups: %+v", p)
	}
	if b := health(s, model.HealthBattery); b.Status != model.HealthDegraded || b.Reasons[0] != "low (18%, 3 min left)" {
		t.Errorf("battery: %+v", b)
	}
}

// APC rack PDU (rPDU2), synthetic: total watts, energy, outlets.
func TestParseAPCPDU(t *testing.T) {
	s := load(t, "synthetic-apc-pdu")
	if len(s.Power) != 1 || len(s.Health) != 0 {
		t.Fatalf("power %+v health %+v", s.Power, s.Health)
	}
	p := s.Power[0]
	if p.Kind != model.PowerPDU || p.Model != "AP8853" || *p.Watts != 380 || *p.EnergyKWh != 4123.7 || len(p.Outlets) != 3 {
		t.Fatalf("pdu: %+v", p)
	}
	if o := p.Outlets[1]; o.ID != "2" || o.Name != "nas-01" || !*o.On || *o.Watts != 166 {
		t.Errorf("outlet: %+v", o)
	}
	if o := p.Outlets[2]; *o.On {
		t.Errorf("outlet 3 is off: %+v", o)
	}
}
