package ipam

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func rec(ip, status, device, mac string) store.IPRecord {
	return store.IPRecord{ID: 1, IP: ip, Name: "n", Status: status, DeviceID: device, MAC: mac, DeviceName: "last known", UpdatedAt: now}
}

// row finds an address in the report, and its subnet (nil = outside).
func row(t *testing.T, r *Report, ip string) (IP, *Subnet) {
	t.Helper()
	for i := range r.Subnets {
		for _, x := range r.Subnets[i].IPs {
			if x.IP == ip {
				return x, &r.Subnets[i]
			}
		}
	}
	for _, x := range r.Outside {
		if x.IP == ip {
			return x, nil
		}
	}
	t.Fatalf("%s isn't listed", ip)
	return IP{}, nil
}

// Addresses nobody discovers: listed, never offered as free, and counted only
// when they are in use.
func TestRecordedAddresses(t *testing.T) {
	plain := Build(state(), nil, now)
	_, was := row(t, plain, "10.0.1.1")
	r := Build(state(), []store.IPRecord{rec("10.0.1.2", store.IPInUse, "", ""), rec("10.0.1.3", store.IPPlanned, "", ""),
		rec("10.0.1.110", store.IPInUse, "", ""), rec("198.51.100.7", store.IPPlanned, "", ""), rec("198.51.100.8", store.IPInUse, "", ""),
		rec("10.0.1.170", store.IPPlanned, "", "")}, now)
	for ip, use := range map[string]string{"10.0.1.2": UseStatic, "10.0.1.3": UsePlanned, "10.0.1.110": UsePool, "198.51.100.7": UsePlanned,
		"198.51.100.8": UseStatic, "10.0.1.170": UsePlanned} {
		if x, _ := row(t, r, ip); x.Use != use || x.Active || x.Record == nil || x.Record.Seen || x.Record.Match != "" {
			t.Errorf("%s: use %q, want %q: %+v %+v", ip, x.Use, use, x, x.Record)
		}
	}
	_, lan := row(t, r, "10.0.1.2")
	if lan.NextFree != "10.0.1.4" || was.NextFree != "10.0.1.2" {
		t.Errorf("next free %q, was %q", lan.NextFree, was.NextFree)
	}
	if lan.Used != was.Used+2 || lan.Planned != 2 || lan.FreeAll != was.FreeAll-4 {
		t.Errorf("used %d (was %d), planned %d, free %d (was %d)", lan.Used, was.Used, lan.Planned, lan.FreeAll, was.FreeAll)
	}
	if lan.Counts.Static != was.Counts.Static+1 || lan.Counts.Pool != was.Counts.Pool+1 {
		t.Errorf("counts %+v, were %+v", lan.Counts, was.Counts)
	}
	if len(r.Conflicts) != len(plain.Conflicts) || len(r.VLANs) != len(plain.VLANs) {
		t.Error("records changed the conflicts or VLANs")
	}
}

// What is on a recorded address, next to what was written down.
func TestRecordMatch(t *testing.T) {
	const pi, nas = "02:00:00:00:00:03", "02:00:00:00:00:02"
	for _, c := range []struct {
		name  string
		rec   store.IPRecord
		seen  bool
		match string
	}{
		{"the device", rec("10.0.1.7", store.IPInUse, "dock", ""), true, MatchExpected},
		{"another device", rec("10.0.1.7", store.IPInUse, "nas", ""), true, MatchDifferent},
		{"a device that was deleted", rec("10.0.1.7", store.IPInUse, "dev_deleted", ""), true, MatchDifferent},
		{"no device: a failover address", rec("10.0.1.7", store.IPInUse, "", ""), true, ""},
		{"one of its other addresses", rec("10.0.30.5", store.IPInUse, "nas", ""), true, MatchExpected},
		{"the MAC", rec("10.0.30.5", store.IPInUse, "", nas), true, MatchExpected},
		{"another MAC", rec("10.0.30.5", store.IPInUse, "", pi), true, MatchDifferent},
		{"a MAC, and a device whose MACs nobody knows", rec("10.0.1.7", store.IPInUse, "", nas), true, ""},
		{"a new device with the old network card", rec("10.0.30.5", store.IPInUse, "dev_deleted", nas), true, MatchExpected},
		{"one of the two in a conflict", rec("10.0.1.5", store.IPInUse, "pi", ""), true, MatchExpected},
		{"a lease", rec("10.0.1.150", store.IPPlanned, "", pi), true, MatchExpected},
		{"a reservation nobody uses", rec("10.0.1.160", store.IPPlanned, "nas", ""), false, ""},
		{"a device that is gone", rec("10.0.1.120", store.IPInUse, "nas", ""), false, ""},
	} {
		x, _ := row(t, Build(state(), []store.IPRecord{c.rec}, now), c.rec.IP)
		if x.Record == nil || x.Record.Seen != c.seen || x.Record.Match != c.match {
			t.Errorf("%s: %+v, want seen %v, match %q", c.name, x.Record, c.seen, c.match)
		}
		if x.Record.Status != c.rec.Status {
			t.Errorf("%s: a scan changed the status to %q", c.name, x.Record.Status)
		}
	}
	// A planned address that is in use counts once, as what the network says it is.
	was, _ := row(t, Build(state(), nil, now), "10.0.1.7")
	x, lan := row(t, Build(state(), []store.IPRecord{rec("10.0.1.7", store.IPPlanned, "", "")}, now), "10.0.1.7")
	if x.Use != was.Use || !x.Active || lan.Used != 5 || lan.Planned != 0 {
		t.Errorf("planned, seen now: %+v, used %d, planned %d", x, lan.Used, lan.Planned)
	}
	// A device that doesn't answer isn't seen.
	st := state()
	st.Devices[4].Status = model.StatusDown
	if x, _ := row(t, Build(st, []store.IPRecord{rec("10.0.1.7", store.IPInUse, "nas", "")}, now), "10.0.1.7"); x.Record.Seen || x.Record.Match != "" {
		t.Errorf("a device that is down: %+v", x.Record)
	}
}

func TestRecordedDevice(t *testing.T) {
	r := Build(state(), []store.IPRecord{rec("10.0.1.7", store.IPInUse, "dock", ""), rec("10.0.1.8", store.IPInUse, "dev_deleted", ""),
		rec("10.0.1.9", store.IPInUse, "", "")}, now)
	for ip, want := range map[string]struct {
		name string
		gone bool
	}{"10.0.1.7": {"docker-01", false}, "10.0.1.8": {"last known", true}, "10.0.1.9": {"last known", false}} {
		if x, _ := row(t, r, ip); x.Record.DeviceName != want.name || x.Record.DeviceGone != want.gone {
			t.Errorf("%s: %+v", ip, x.Record)
		}
	}
	if _, lan := row(t, r, "10.0.1.8"); lan.NextFree != "10.0.1.2" {
		t.Errorf("next free %q", lan.NextFree)
	}
}

func TestTrim(t *testing.T) {
	full := store.IPRecord{ID: 77, Name: "hvac-01", Status: store.IPInUse, Description: "SECRET-description", Contact: "SECRET-contact",
		DeviceID: "SECRET-id", DeviceName: "SECRET-device", Interface: "SECRET-if", MAC: "02:00:00:00:00:77", UpdatedAt: now.Add(time.Minute),
		UpdatedBy: "SECRET-user"}
	in, out := full, full
	in.IP, out.IP = "10.0.1.9", "198.51.100.7"
	r := Build(state(), []store.IPRecord{in, out}, now)
	r.Trim()
	for _, ip := range []string{in.IP, out.IP} {
		x, _ := row(t, r, ip)
		if b, _ := json.Marshal(x.Record); string(b) != `{"name":"hvac-01","status":"in_use"}` {
			t.Errorf("%s: %s", ip, b)
		}
	}
	if b, _ := json.Marshal(r); strings.Contains(string(b), "SECRET") || strings.Contains(string(b), full.MAC) {
		t.Error("something else still has it")
	}
}
