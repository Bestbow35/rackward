package store

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestUpdatesRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	next.Updates = []model.UpdateInfo{{DeviceID: "dev_x", Source: "pve", Product: "Proxmox VE", Current: "9.2.21", Latest: "9.3.1", Packages: 4}}
	next.Versions = []diff.VersionState{{Key: "container:dev_c", DeviceID: "dev_c", Kind: diff.VersionContainer, Name: "nginx",
		Version: "nginx:1.27", Digest: "sha256:aa", Since: now}}
	evs = append(evs, model.Event{TS: now, Kind: model.EventVersionChanged, DeviceID: "dev_c", Subject: "version:container:dev_c", Summary: "x"})
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Updates, next.Updates) || !reflect.DeepEqual(got.Versions, next.Versions) {
		t.Errorf("updates = %+v\nversions = %+v", got.Updates, got.Versions)
	}
	if es, err := s.Events(ctx, EventQuery{Subject: "version:container:dev_c"}); err != nil || len(es) != 1 {
		t.Errorf("events by subject = %+v, %v", es, err)
	}

	if err := s.PutReleaseCache(ctx, []Cached{{Key: "github:a/b", Data: `{"v":"1"}`, FetchedAt: now}, {Key: "old", Data: "{}", FetchedAt: now.Add(-48 * time.Hour)}}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutReleaseCache(ctx, []Cached{{Key: "github:a/b", Data: `{"v":"2"}`, Error: "", FetchedAt: now}}, now.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	c, err := s.ReleaseCache(ctx)
	if err != nil || len(c) != 1 || c["github:a/b"].Data != `{"v":"2"}` || !c["github:a/b"].FetchedAt.Equal(now) {
		t.Errorf("cache = %+v, %v", c, err)
	}

	if _, ok, err := s.Setting(ctx, "x"); ok || err != nil {
		t.Errorf("unset setting: %v %v", ok, err)
	}
	if err := s.SetSetting(ctx, "x", "1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting(ctx, "x", "2"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := s.Setting(ctx, "x"); v != "2" || !ok || err != nil {
		t.Errorf("setting = %q %v %v", v, ok, err)
	}
}

// What a gone device ran isn't listed any more, but the state remembers it.
func TestVersionsLeaveOutGoneDevices(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	here, gone := next.Devices[0].ID, next.Devices[1].ID
	next.Versions = nil
	for _, id := range []string{here, gone} {
		next.Versions = append(next.Versions, diff.VersionState{Key: "os:" + id, DeviceID: id, Kind: diff.VersionOS, Name: "OpenWrt", Version: "24.10.2", Since: now})
	}
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	if vs, err := s.Versions(ctx); err != nil || len(vs) != 2 {
		t.Fatalf("both there: %+v, %v", vs, err)
	}
	next.Devices[1].Present = false
	if _, err := s.SaveCycle(ctx, next, nil, nil); err != nil {
		t.Fatal(err)
	}
	if vs, err := s.Versions(ctx); err != nil || len(vs) != 1 || vs[0].DeviceID != here {
		t.Errorf("versions = %+v, %v", vs, err)
	}
	if st, err := s.LoadState(ctx); err != nil || len(st.Versions) != 2 {
		t.Errorf("stored = %+v, %v", st.Versions, err)
	}
}
