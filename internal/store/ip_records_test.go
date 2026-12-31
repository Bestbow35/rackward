package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestIPRecords(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

	for _, bad := range []IPRecordInput{
		{Name: "x"},
		{IP: "10.0.0", Name: "x"},
		{IP: "10.0.0.0/24", Name: "x"},
		{IP: "fe80::1%eth0", Name: "x"},
		{IP: "127.0.0.1", Name: "x"},
		{IP: "224.0.0.251", Name: "x"},
		{IP: "255.255.255.255", Name: "x"},
		{IP: "10.0.0.5"},
		{IP: "10.0.0.5", Contact: "somebody"},
		{IP: "10.0.0.5", Name: "x", Status: "retired"},
		{IP: "10.0.0.5", Name: "x", MAC: "02:00"},
		{IP: "10.0.0.5", Name: "x", Interface: "eth0"},
		{IP: "10.0.0.5", Name: "x", DeviceID: "dev_nope"},
		{IP: "10.0.0.5", Name: "a\nb"},
		{IP: "10.0.0.5", Name: strings.Repeat("x", MaxIPRecordText+1)},
		{IP: "10.0.0.5", Name: "x", Description: strings.Repeat("x", MaxIPRecordDescription+1)},
	} {
		if _, err := s.AddIPRecord(ctx, bad, "", now); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	id, err := s.AddIPRecord(ctx, IPRecordInput{IP: " 10.0.0.5 ", Name: " hvac-01 ", Description: "Two\nlines", Contact: "Facilities",
		MAC: "0200.0000.00AA"}, "admin", now)
	if err != nil {
		t.Fatal(err)
	}
	// The same address in another spelling is the same record.
	if _, err := s.AddIPRecord(ctx, IPRecordInput{IP: "::ffff:10.0.0.5", Name: "again"}, "admin", now); !errors.Is(err, ErrConflict) ||
		!strings.Contains(err.Error(), "hvac-01") {
		t.Errorf("second record for an address: %v", err)
	}
	six, err := s.AddIPRecord(ctx, IPRecordInput{IP: "2001:DB8:0:0::20", Name: "v6", Status: IPPlanned}, "admin", now)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.IPRecords(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("records %v %v", list, err)
	}
	if r := list[0]; r.ID != id || r.IP != "10.0.0.5" || r.Name != "hvac-01" || r.Status != IPInUse || r.MAC != "02:00:00:00:00:aa" ||
		r.Description != "Two\nlines" || r.Contact != "Facilities" || r.DeviceID != "" || r.UpdatedBy != "admin" || !r.CreatedAt.Equal(now) {
		t.Errorf("record %+v", r)
	}
	if r := list[1]; r.ID != six || r.IP != "2001:db8::20" || r.Status != IPPlanned {
		t.Errorf("IPv6 record %+v", r)
	}

	later := now.Add(time.Hour)
	if err := s.UpdateIPRecord(ctx, six, IPRecordInput{IP: "10.0.0.5", Name: "v6"}, "admin", later); !errors.Is(err, ErrConflict) {
		t.Errorf("moved onto a recorded address: %v", err)
	}
	if err := s.UpdateIPRecord(ctx, six, IPRecordInput{IP: "2001:db8::21", Name: "v6"}, "eve", later); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.IPRecords(ctx); list[1].IP != "2001:db8::21" || list[1].Status != IPInUse || list[1].UpdatedBy != "eve" ||
		!list[1].CreatedAt.Equal(now) || !list[1].UpdatedAt.Equal(later) {
		t.Errorf("changed %+v", list[1])
	}
	for _, err := range []error{s.UpdateIPRecord(ctx, 99, IPRecordInput{IP: "10.0.0.9", Name: "x"}, "", now), s.DeleteIPRecord(ctx, 99)} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("a record that isn't there: %v", err)
		}
	}
	if err := s.DeleteIPRecord(ctx, id); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.IPRecords(ctx); len(list) != 1 {
		t.Errorf("after removing one: %+v", list)
	}
}

// A record outlives its device, with the last known name, and can still be
// changed; several addresses of one device each have their own.
func TestIPRecordOutlivesItsDevice(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	save := func(names ...string) {
		t.Helper()
		st := &diff.State{}
		for _, n := range names {
			st.Devices = append(st.Devices, diff.Device{Device: model.Device{ID: "dev_a", Kind: model.KindServer, Name: n, Source: "proxmox"},
				Present: true, FirstSeen: now, LastSeen: now})
		}
		if _, err := s.SaveCycle(ctx, st, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	save("srv-01")
	in := IPRecordInput{IP: "10.0.0.5", Description: "Front door", DeviceID: "dev_a", Interface: "eth0"}
	id, err := s.AddIPRecord(ctx, in, "admin", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddIPRecord(ctx, IPRecordInput{IP: "10.0.20.5", Description: "Storage", DeviceID: "dev_a", Interface: "eth0.20"}, "admin", now); err != nil {
		t.Fatal(err)
	}
	before, _ := s.IPRecords(ctx)
	if len(before) != 2 || before[0].DeviceName != "srv-01" || before[1].DeviceName != "srv-01" {
		t.Fatalf("records %+v", before)
	}

	save("srv-renamed") // a scan changes nothing here
	if got, _ := s.IPRecords(ctx); len(got) != 2 || got[0] != before[0] || got[1] != before[1] {
		t.Errorf("a scan changed a record: %+v", got)
	}
	save() // deleted
	if got, _ := s.IPRecords(ctx); len(got) != 2 || got[0] != before[0] || got[1] != before[1] {
		t.Errorf("the device took its records with it: %+v", got)
	}
	in.Description = "Front door, 2nd floor"
	if err := s.UpdateIPRecord(ctx, id, in, "admin", now); err != nil {
		t.Fatalf("changing the record of a deleted device: %v", err)
	}
	if got, _ := s.IPRecords(ctx); got[0].DeviceName != "srv-01" || got[0].Description != in.Description {
		t.Errorf("record %+v", got[0])
	}
	save("srv-02") // back, with the ID it had
	if err := s.UpdateIPRecord(ctx, id, in, "admin", now); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.IPRecords(ctx); got[0].DeviceName != "srv-02" {
		t.Errorf("record %+v", got[0])
	}
}

// The log says when a record's device left its address: not before the record
// was made, not another address, not another device.
func TestIPRecordLeftAt(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	st := &diff.State{}
	for _, id := range []string{"dev_a", "dev_b"} {
		st.Devices = append(st.Devices, diff.Device{Device: model.Device{ID: id, Kind: model.KindServer, Name: id, Source: "proxmox"},
			Present: true, FirstSeen: now, LastSeen: now})
	}
	move := func(id, from, to string, at time.Time) {
		t.Helper()
		if _, err := s.SaveCycle(ctx, st, []model.Event{{TS: at, Kind: model.EventIPChanged, DeviceID: id, Summary: "moved",
			Before: map[string]any{"mgmt_ip": from}, After: map[string]any{"mgmt_ip": to}}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	move("dev_a", "10.0.0.5", "10.0.0.4", now.Add(-time.Hour)) // before anything was written down
	for _, in := range []IPRecordInput{{IP: "10.0.0.5", DeviceID: "dev_a"}, {IP: "10.0.0.6", DeviceID: "dev_a"}, {IP: "10.0.0.7", Name: "no device"}} {
		if _, err := s.AddIPRecord(ctx, in, "admin", now); err != nil {
			t.Fatal(err)
		}
	}
	want := func(what string, at ...time.Time) {
		t.Helper()
		list, err := s.IPRecords(ctx)
		if err != nil || len(list) != len(at) {
			t.Fatalf("%s: %+v %v", what, list, err)
		}
		for i, r := range list {
			if !r.LeftAt.Equal(at[i]) {
				t.Errorf("%s: %s left at %v, want %v", what, r.IP, r.LeftAt, at[i])
			}
		}
	}
	var never time.Time
	want("moved before the record was made", never, never, never)
	move("dev_b", "10.0.0.5", "10.0.0.9", now.Add(time.Hour))
	move("dev_b", "10.0.0.7", "10.0.0.9", now.Add(time.Hour))
	want("another device", never, never, never)
	move("dev_a", "10.0.0.5", "10.0.0.8", now.Add(2*time.Hour))
	want("it left", now.Add(2*time.Hour), never, never)
	move("dev_a", "10.0.0.5", "10.0.0.8", now.Add(4*time.Hour)) // it had come back in between
	want("it left again", now.Add(4*time.Hour), never, never)
}
