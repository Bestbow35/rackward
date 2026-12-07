package demo

import (
	"context"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/powerx"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Power (M21): a UPS on USB to pve-01 read over NUT-like data, a metered
// PDU on it, a smart plug under the desk switch and pve-01's own controller
// reading. The mains goes for a minute each period; the battery reads low in
// its last thirty seconds.

// PowerCut and LowBattery are the scripted power cut (ups_on_battery,
// ups_low_battery, then ups_on_mains / ups_battery_ok).
var (
	PowerCut   = Phase{"the mains goes: ups-01 on battery (ups_on_battery)", 2 * time.Minute, 3 * time.Minute}
	LowBattery = Phase{"ups-01 battery low (ups_low_battery)", 2*time.Minute + 30*time.Second, 3 * time.Minute}
)

// PowerFeeds is what the demo's UPS, PDU and plug power, by device name
// (seeded once on a fresh demo database, like a user would set it).
var PowerFeeds = []struct {
	Feed    string // "<kind>:<device name>/<reading name>"
	Targets []struct{ Name, Outlet string }
}{
	{"ups:ups-01/ups-01", []struct{ Name, Outlet string }{{"pdu-01", ""}, {"sw-core-01", ""}, {"sw-agg-01", ""}, {"gw-01", ""}}},
	{"pdu:pdu-01/pdu", []struct{ Name, Outlet string }{{"pve-01", "1"}, {"nas-01", "2"}}},
	{"plug:plug-desk/plug", []struct{ Name, Outlet string }{{"sw-desk-01", ""}}},
}

func (l *Lab) powerState() (cut, low bool, into time.Duration) {
	now := l.now()
	off := now.Sub(l.start) % Period
	if off < 0 {
		off += Period
	}
	cut = off >= PowerCut.From && off < PowerCut.To
	low = off >= LowBattery.From && off < LowBattery.To
	return cut, low, off - PowerCut.From
}

func buildPower(l *Lab) func(s *collector.Snapshot, st state, _ bool) {
	return func(s *collector.Snapshot, st state, _ bool) {
		cut, low, into := l.powerState()
		up := model.StatusUp

		// The UPS (as NUT reports it): rated 1000 W, the load from the PDU and switches.
		s.Devices = append(s.Devices, model.Device{Key: "ups/ups-01", Kind: model.KindOther, Name: "ups-01",
			Vendor: "American Power Conversion", Model: "Smart-UPS 1500", Serial: "DEMO00000030", OSVersion: "UPS 15.5", Status: up})
		u := model.PowerInfo{DeviceKey: "ups/ups-01", Kind: model.PowerUPS, Name: "ups-01", Vendor: "American Power Conversion",
			Model: "Smart-UPS 1500", Via: "NUT on 10.10.0.10:3493", RatedW: model.F(1000), LoadPct: model.F(46),
			ChargePct: model.F(100), RuntimeS: model.F(1260), LowRuntimeS: model.F(120), VoltsIn: model.F(230), VoltsOut: model.F(230),
			TempC: model.F(28), State: model.UPSOnline, Flags: []string{"OL"}, TestResult: "passed",
			Clients: []string{"10.10.0.10", "10.10.0.20"}}
		if cut {
			u.State, u.Flags, u.VoltsIn = model.UPSOnBattery, []string{"OB", "DISCHRG"}, model.F(0)
			u.OnBatteryS = model.F(into.Seconds())
			u.ChargePct = model.F(max(8, 100-into.Seconds()*1.4))
			u.RuntimeS = model.F(max(60, 1260-into.Seconds()*20))
		}
		if low {
			u.LowBattery, u.Flags = true, append(u.Flags, "LB")
			u.RuntimeS = model.F(110)
		}
		s.Power = append(s.Power, u)
		s.Health = append(s.Health, powerx.UPSHealth(u, map[string]any{"replaced": "2024/03/11"})...)
		s.HealthRead = append(s.HealthRead, "ups/ups-01")

		// The PDU (APC rPDU2-like), on the network, on the UPS.
		s.Devices = append(s.Devices, model.Device{Key: "pdu", Kind: model.KindOther, Name: "pdu-01", Vendor: "APC",
			Model: "AP8853", Serial: "DEMO00000031", MgmtIP: "10.10.0.30", MACs: []string{devMAC(31)}, Status: up})
		on, off := true, false
		s.Power = append(s.Power, model.PowerInfo{DeviceKey: "pdu", Kind: model.PowerPDU, Name: "pdu", Vendor: "APC", Model: "AP8853",
			Via: "SNMP (APC rPDU2)", Watts: model.F(400), EnergyKWh: model.F(3521.7), Outlets: []model.Outlet{
				{ID: "1", Name: "pve-01", On: &on, Watts: model.F(214)},
				{ID: "2", Name: "nas-01", On: &on, Watts: model.F(186)},
				{ID: "3", Name: "spare", On: &off, Watts: model.F(0)}}})

		// The plug under the desk switch (Shelly-like): off while the switch has no power.
		plugW, plugOn := 9.5, true
		if st.deskDown {
			plugW, plugOn = 0, false
		}
		s.Devices = append(s.Devices, model.Device{Key: "plug", Kind: model.KindOther, Name: "plug-desk", Vendor: "Shelly",
			Model: "SNPL-00116US", OS: "Shelly", OSVersion: "1.4.4", MgmtIP: "10.10.20.60", MACs: []string{clientMAC(60)}, Status: up})
		s.Power = append(s.Power, model.PowerInfo{DeviceKey: "plug", Kind: model.PowerPlug, Name: "plug", Vendor: "Shelly",
			Model: "SNPL-00116US", Via: "Shelly Gen2", Watts: model.F(plugW), On: &plugOn, EnergyKWh: model.F(61.4)})

		// pve-01's management controller (Redfish-like), merged with pve-01 by serial.
		s.Devices = append(s.Devices, model.Device{Key: "system/1", Kind: model.KindServer, Vendor: "HPE",
			Model: "ProLiant DL360 Gen10", Serial: "DEMO00000006", MACs: []string{portMAC(nPVE, 1)}, Status: up})
		s.Power = append(s.Power, model.PowerInfo{DeviceKey: "system/1", Kind: model.PowerServer, Name: "1", Via: "Redfish",
			Watts: model.F(214), TempC: model.F(24)})
		sensor := func(name string, st model.HealthStatus, t *float64, d map[string]any) model.Health {
			return model.Health{DeviceKey: "system/1", Kind: model.HealthSensor, Name: name, Status: st, TempC: t, Detail: d}
		}
		s.Health = append(s.Health,
			sensor("System Inlet Temp", model.HealthOK, model.F(24), map[string]any{"type": "temperature", "inlet": true}),
			sensor("CPU 1", model.HealthOK, model.F(52), map[string]any{"type": "temperature"}),
			sensor("CPU 2", model.HealthOK, model.F(55), map[string]any{"type": "temperature"}),
			sensor("Fan 1", model.HealthOK, nil, map[string]any{"type": "fan", "reading": 23.0, "unit": "Percent"}),
			sensor("Fan 2", model.HealthOK, nil, map[string]any{"type": "fan", "reading": 23.0, "unit": "Percent"}),
			model.Health{DeviceKey: "system/1", Kind: model.HealthPSU, Name: "PSU1", Status: model.HealthOK,
				Detail: map[string]any{"input_w": 108.0, "capacity_w": 800.0}},
			model.Health{DeviceKey: "system/1", Kind: model.HealthPSU, Name: "PSU2", Status: model.HealthOK,
				Detail: map[string]any{"input_w": 106.0, "capacity_w": 800.0}})
		s.HealthRead = append(s.HealthRead, "system/1")
	}
}

// PowerStore is what SeedPower writes through (the store).
type PowerStore interface {
	LoadState(ctx context.Context) (*diff.State, error)
	PowerFeeds(ctx context.Context) ([]store.PowerFeed, error)
	SetPowerFeeds(ctx context.Context, feed string, targets []store.PowerFeed) error
}

// SeedPower writes PowerFeeds once, on a demo database that has no feeds yet,
// after the first cycle (it needs the devices' IDs).
func SeedPower(ctx context.Context, st PowerStore) error {
	if fs, err := st.PowerFeeds(ctx); err != nil || len(fs) > 0 {
		return err
	}
	state, err := st.LoadState(ctx)
	if err != nil {
		return err
	}
	id := map[string]string{}
	for _, d := range state.Devices {
		id[d.Name] = d.ID
	}
	for _, f := range PowerFeeds {
		kind, rest, _ := strings.Cut(f.Feed, ":")
		dev, name, _ := strings.Cut(rest, "/")
		if id[dev] == "" {
			continue
		}
		var ts []store.PowerFeed
		for _, t := range f.Targets {
			if id[t.Name] != "" {
				ts = append(ts, store.PowerFeed{DeviceID: id[t.Name], Outlet: t.Outlet})
			}
		}
		if err := st.SetPowerFeeds(ctx, kind+":"+id[dev]+"/"+name, ts); err != nil {
			return err
		}
	}
	return nil
}
