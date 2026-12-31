package ipam

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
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
	plain := Build(state(), nil, nil, now)
	_, was := row(t, plain, "10.0.1.1")
	r := Build(state(), []store.IPRecord{rec("10.0.1.2", store.IPInUse, "", ""), rec("10.0.1.3", store.IPPlanned, "", ""),
		rec("10.0.1.110", store.IPInUse, "", ""), rec("198.51.100.7", store.IPPlanned, "", ""), rec("198.51.100.8", store.IPInUse, "", ""),
		rec("10.0.1.170", store.IPPlanned, "", "")}, nil, now)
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
		x, _ := row(t, Build(state(), []store.IPRecord{c.rec}, nil, now), c.rec.IP)
		if x.Record == nil || x.Record.Seen != c.seen || x.Record.Match != c.match {
			t.Errorf("%s: %+v, want seen %v, match %q", c.name, x.Record, c.seen, c.match)
		}
		if x.Record.Status != c.rec.Status {
			t.Errorf("%s: a scan changed the status to %q", c.name, x.Record.Status)
		}
	}
	// A planned address that is in use counts once, as what the network says it is.
	was, _ := row(t, Build(state(), nil, nil, now), "10.0.1.7")
	x, lan := row(t, Build(state(), []store.IPRecord{rec("10.0.1.7", store.IPPlanned, "", "")}, nil, now), "10.0.1.7")
	if x.Use != was.Use || !x.Active || lan.Used != 5 || lan.Planned != 0 {
		t.Errorf("planned, seen now: %+v, used %d, planned %d", x, lan.Used, lan.Planned)
	}
	// A device that doesn't answer isn't seen.
	st := state()
	st.Devices[4].Status = model.StatusDown
	if x, _ := row(t, Build(st, []store.IPRecord{rec("10.0.1.7", store.IPInUse, "nas", "")}, nil, now), "10.0.1.7"); x.Record.Seen || x.Record.Match != "" {
		t.Errorf("a device that is down: %+v", x.Record)
	}
}

func TestRecordedDevice(t *testing.T) {
	r := Build(state(), []store.IPRecord{rec("10.0.1.7", store.IPInUse, "dock", ""), rec("10.0.1.8", store.IPInUse, "dev_deleted", ""),
		rec("10.0.1.9", store.IPInUse, "", "")}, nil, now)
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

// Where a record and the network disagree, and what isn't a disagreement (decision 0206).
func TestCheck(t *testing.T) {
	const pi, old = "02:00:00:00:00:03", "02:00:00:00:00:09"
	left := func(r store.IPRecord) store.IPRecord { r.LeftAt = now.Add(-48 * time.Hour); return r }
	virtual := func(r store.IPRecord) store.IPRecord { r.Virtual = true; return r }
	away := func(id string, days int) func(*diff.State) {
		return func(st *diff.State) {
			for i := range st.Devices {
				if d := &st.Devices[i]; d.ID == id {
					d.Present, d.LastSeen = false, now.AddDate(0, 0, -days)
				}
			}
		}
	}
	at := func(id, ip string) func(*diff.State) { // its main address
		return func(st *diff.State) {
			for i := range st.Devices {
				if st.Devices[i].ID == id {
					st.Devices[i].MgmtIP = ip
				}
			}
		}
	}
	byHand := func(ip string) func(*diff.State) { // added by hand 45 days ago, as the store keeps it
		return func(st *diff.State) {
			d := dev("panel", "hvac-panel", model.KindOther)
			d.Source, d.Status, d.MgmtIP, d.LastSeen = model.SourceManual, model.StatusUnknown, ip, now.AddDate(0, 0, -45)
			st.Devices = append(st.Devices, d)
		}
	}
	found := func(id, ip string) func(*diff.State) {
		return func(st *diff.State) {
			st.Addresses = append(st.Addresses, model.Address{DeviceID: id, IP: ip, Source: "t"})
		}
	}
	both := func(fs ...func(*diff.State)) func(*diff.State) {
		return func(st *diff.State) {
			for _, f := range fs {
				f(st)
			}
		}
	}
	for _, c := range []struct {
		name   string
		rec    store.IPRecord
		change func(*diff.State)
		want   Check // Kind "" = nothing to say
	}{
		{"another device", rec("10.0.1.7", store.IPInUse, "nas", ""), nil, Check{Kind: CheckDifferent}},
		{"another MAC", rec("10.0.30.5", store.IPInUse, "", pi), nil, Check{Kind: CheckDifferent}},
		{"planned for one device, another is on it", rec("10.0.1.7", store.IPPlanned, "nas", ""), nil, Check{Kind: CheckDifferent}},
		{"outside every subnet", rec("192.0.2.77", store.IPInUse, "nas", ""), nil, Check{Kind: CheckDifferent}},
		{"the device that was written down", rec("10.0.1.7", store.IPInUse, "dock", ""), nil, Check{}},
		{"whoever is there: a failover address", rec("10.0.1.7", store.IPInUse, "", ""), nil, Check{}},
		{"an IP conflict is said on its own", rec("10.0.1.5", store.IPInUse, "dock", ""), nil, Check{}},
		{"DHCP gave the address to another device", rec("10.0.1.150", store.IPInUse, "nas", ""), nil, Check{}},

		{"planned, and in use", rec("10.0.1.7", store.IPPlanned, "", ""), nil, Check{Kind: CheckPlanned}},
		{"planned for the device that is there now", rec("10.0.1.7", store.IPPlanned, "dock", ""), nil, Check{Kind: CheckPlanned}},
		{"planned, and DHCP gave it to someone", rec("10.0.1.150", store.IPPlanned, "nas", ""), nil, Check{Kind: CheckPlanned}},
		{"planned, with only a reservation", rec("10.0.1.160", store.IPPlanned, "", ""), nil, Check{}},
		{"planned, and nothing is there", rec("10.0.1.3", store.IPPlanned, "nas", ""), nil, Check{}},
		{"planned for a device that was deleted", rec("10.0.1.3", store.IPPlanned, "dev_deleted", ""), nil, Check{}},

		{"it moved", left(rec("10.0.1.8", store.IPInUse, "dock", "")), at("dock", "10.0.1.7"), Check{Kind: CheckMoved, IP: "10.0.1.7"}},
		{"it moved, its reservation stayed", left(rec("10.0.1.160", store.IPInUse, "nas", "")), at("nas", "10.0.30.5"), Check{Kind: CheckMoved, IP: "10.0.30.5"}},
		{"another main address, but it still has this one", left(rec("10.0.30.5", store.IPInUse, "nas", "")), at("nas", "10.0.1.5"), Check{}},
		{"one of several addresses, which its source doesn't report", rec("10.0.1.8", store.IPInUse, "dock", ""), at("dock", "10.0.1.7"), Check{}},
		{"it had an address from DHCP, and got another", left(rec("10.0.1.110", store.IPInUse, "dock", "")), at("dock", "10.0.1.7"), Check{}},
		{"it moved, and another took its place", left(rec("10.0.1.7", store.IPInUse, "nas", "")), at("nas", "10.0.30.5"), Check{Kind: CheckDifferent}},
		{"it moved, and is off now", left(rec("10.0.1.8", store.IPInUse, "dock", "")), both(at("dock", "10.0.1.7"), away("dock", 3)), Check{}},

		{"a virtual IP with another device on it", virtual(rec("10.0.1.7", store.IPInUse, "nas", "")), nil, Check{}},
		{"a virtual IP left its device", virtual(left(rec("10.0.1.8", store.IPInUse, "dock", ""))), at("dock", "10.0.1.7"), Check{}},
		{"a virtual IP whose device was deleted", virtual(rec("10.0.1.8", store.IPInUse, "dev_deleted", "")), nil, Check{}},
		{"a planned virtual IP, in use", virtual(rec("10.0.1.7", store.IPPlanned, "", "")), nil, Check{Kind: CheckPlanned}},

		{"its device was deleted", rec("10.0.1.8", store.IPInUse, "dev_deleted", ""), nil, Check{Kind: CheckDeleted}},
		{"deleted, but the same network card is there", rec("10.0.30.5", store.IPInUse, "dev_deleted", "02:00:00:00:00:02"), nil, Check{}},

		{"off for a while", rec("10.0.1.120", store.IPInUse, "old", ""), nil, Check{}},
		{"off for 29 days", rec("10.0.1.120", store.IPInUse, "old", ""), away("old", 29), Check{}},
		{"not seen for 30 days", rec("10.0.1.120", store.IPInUse, "old", ""), away("old", 30), Check{Kind: CheckUnseen}},
		{"not seen for 45 days, and may be off", rec("10.0.1.120", store.IPInUse, "old", ""),
			both(away("old", 45), func(st *diff.State) { st.FineOff = map[string]bool{"old": true} }), Check{}},
		{"not seen for 45 days, but no device was written down", rec("10.0.1.120", store.IPInUse, "", old), away("old", 45), Check{}},
		{"a source that can't be read: its devices stay as they were", rec("10.0.1.8", store.IPInUse, "dock", ""),
			func(st *diff.State) { st.Devices[4].LastSeen = now.AddDate(0, 0, -45) }, Check{}},

		{"added by hand, read by no source", rec("10.0.1.8", store.IPInUse, "panel", ""), byHand("10.0.1.8"), Check{}},
		{"added by hand without an address", rec("10.0.1.8", store.IPInUse, "panel", ""), byHand(""), Check{}},
		{"added by hand, and marked as away", rec("10.0.1.8", store.IPInUse, "panel", ""), both(byHand("10.0.1.8"), away("panel", 45)), Check{}},
		{"planned for a device added by hand: nobody has seen it there", rec("10.0.1.8", store.IPPlanned, "panel", ""), byHand("10.0.1.8"), Check{}},
		{"written down for one, another added by hand with the address", rec("10.0.1.8", store.IPInUse, "nas", ""), byHand("10.0.1.8"), Check{}},
		// A source that finds the same machine adds a device of its own. The record is about the one it names.
		{"added by hand, and a source reads it too", rec("10.0.1.8", store.IPInUse, "panel", ""), both(byHand("10.0.1.8"), found("old", "10.0.1.8"), at("old", "10.0.1.8"),
			func(st *diff.State) { st.Devices[5].Present = true }), Check{}},
		{"added by hand, and a source did read it once", rec("10.0.1.8", store.IPInUse, "panel", ""), both(byHand("10.0.1.8"), found("old", "10.0.1.8"), away("old", 45)), Check{}},
		{"the same, written down for the one the source found", rec("10.0.1.8", store.IPInUse, "old", ""), both(byHand("10.0.1.8"), found("old", "10.0.1.8"), away("old", 45)),
			Check{Kind: CheckUnseen}},

		{"a VM that is stopped", rec("10.0.1.8", store.IPInUse, "vm", ""), func(st *diff.State) { st.Devices[6].Status = model.StatusDown }, Check{}},

		{"nothing was ever seen there", rec("10.0.1.8", store.IPInUse, "", ""), nil, Check{}},
		{"nothing was ever seen there, and its MAC is known", rec("10.0.1.8", store.IPInUse, "", "02:00:00:00:00:77"), nil, Check{}},
	} {
		st := state()
		if c.change != nil {
			c.change(st)
		}
		x, _ := row(t, Build(st, []store.IPRecord{c.rec}, nil, now), c.rec.IP)
		var got Check
		if x.Record.Check != nil {
			got = *x.Record.Check
		}
		since := got.Since
		got.Since = nil
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
		var want *time.Time
		switch got.Kind {
		case CheckMoved:
			want = &c.rec.LeftAt
		case CheckUnseen:
			for i := range st.Devices {
				if st.Devices[i].ID == c.rec.DeviceID {
					want = &st.Devices[i].LastSeen
				}
			}
		}
		if (want == nil) != (since == nil) || want != nil && !want.Equal(*since) {
			t.Errorf("%s: since %v, want %v", c.name, since, want)
		}
	}
}

// The same with a device as the store really keeps it, long after it was added.
func TestCheckAddedByHand(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "rackward.db"), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	id, err := s.AddManualDevice(ctx, store.ManualDevice{Name: "hvac-panel", Kind: model.KindOther, MgmtIP: "10.0.1.8"})
	if err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"10.0.1.8", "10.0.1.9"} { // its own address, and one it was never given
		if _, err := s.AddIPRecord(ctx, store.IPRecordInput{IP: ip, Status: store.IPInUse, DeviceID: id}, "admin", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	st, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	recs, err := s.IPRecords(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range Build(st, recs, nil, time.Now().AddDate(1, 0, 0)).Outside {
		if x.Record == nil || x.Record.Seen || x.Record.Check != nil {
			t.Errorf("%s: %+v, want a record with nothing seen and nothing to check", x.IP, x.Record)
		}
	}
}

func TestTrim(t *testing.T) {
	full := store.IPRecord{ID: 77, Name: "hvac-01", Status: store.IPInUse, Description: "SECRET-description", Contact: "SECRET-contact",
		DeviceID: "SECRET-id", DeviceName: "SECRET-device", Interface: "SECRET-if", MAC: "02:00:00:00:00:77", UpdatedAt: now.Add(time.Minute),
		UpdatedBy: "SECRET-user"}
	in, out := full, full
	in.IP, out.IP = "10.0.1.9", "198.51.100.7"
	r := Build(state(), []store.IPRecord{in, out}, nil, now)
	if x, _ := row(t, r, in.IP); x.Record.Check == nil {
		t.Error("no disagreement to leave out")
	}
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

// A name given by hand is used instead of the reported one, which stays known.
func TestSubnetNames(t *testing.T) {
	st, none := state(), "10.0.40.0/24" // known from a device's own address only: it has no name
	st.Addresses = append(st.Addresses, model.Address{DeviceID: "nas", Interface: "eth1", IP: "10.0.40.5", PrefixLen: 24, Source: "truenas"})
	plain := Build(st, nil, nil, now)
	_, was := row(t, plain, "10.0.1.7")
	if _, s := row(t, plain, "10.0.40.5"); was.Name != "lan" || was.Named || was.Reported != "" || s.CIDR != none || s.Name != "" {
		t.Fatalf("without a name: %q %v %q, %q", was.Name, was.Named, was.Reported, s.Name)
	}
	r := Build(st, nil, map[string]string{was.CIDR: "Office", none: "Lab", "192.0.2.0/24": "gone"}, now)
	if len(r.Subnets) != len(plain.Subnets) {
		t.Errorf("%d subnets, were %d", len(r.Subnets), len(plain.Subnets))
	}
	for i, s := range r.Subnets {
		old := plain.Subnets[i]
		switch s.CIDR {
		case was.CIDR:
			if s.Name != "Office" || !s.Named || s.Reported != was.Name {
				t.Errorf("renamed: %q %v %q", s.Name, s.Named, s.Reported)
			}
		case none:
			if s.Name != "Lab" || !s.Named || s.Reported != "" {
				t.Errorf("named: %q %v %q", s.Name, s.Named, s.Reported)
			}
		default:
			if s.Name != old.Name || s.Named {
				t.Errorf("%s: %q, was %q", s.CIDR, s.Name, old.Name)
			}
		}
	}
	// A VLAN keeps the name its router gives it.
	for i, v := range r.VLANs {
		if old := plain.VLANs[i]; old.Name != "" && v.Name != old.Name {
			t.Errorf("VLAN %d: %q, was %q", v.ID, v.Name, old.Name)
		}
	}
}
